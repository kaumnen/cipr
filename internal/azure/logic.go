package azure

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/kaumnen/cipr/internal/utils"
	"github.com/spf13/viper"
)

type Prefix struct {
	Address string
	Region  string
	Service string
}

type Config struct {
	Source    string
	IPType    string
	Filter    string
	Filters   Filters
	List      string
	Verbosity string
	Merge     bool
}

type Filters struct {
	Region  []string
	Service []string
}

type rawData struct {
	Cloud        string  `json:"cloud"`
	ChangeNumber int     `json:"changeNumber"`
	Values       []value `json:"values"`
}

type value struct {
	Name       string     `json:"name"`
	ID         string     `json:"id"`
	Properties properties `json:"properties"`
}

type properties struct {
	Region          string   `json:"region"`
	Platform        string   `json:"platform"`
	SystemService   string   `json:"systemService"`
	AddressPrefixes []string `json:"addressPrefixes"`
}

// browserUA is the fallback for Microsoft's anti-bot stub. The page takes
// about 10s with it but under 1s with Go's default User-Agent.
const browserUA = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 " +
	"(KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36"

var jsonURLRegex = regexp.MustCompile(`https://download\.microsoft\.com/[^"' ]+ServiceTags_Public_\d+\.json`)

// antiBotStubThreshold is the body size below which Microsoft's
// download page is almost certainly the lightweight anti-bot stub
// rather than the full ~120 KB rendered page.
const antiBotStubThreshold = 10 * 1024
const maxAzurePageBytes = 4 << 20

const recoveryHint = "Workarounds: download the JSON from the page in a browser " +
	"and pass `--source <path>`, or set `azure_local_file` in cipr.toml. " +
	"You can also pass a direct `--source <json-url>` if you know one."

func scrapeMissError(pageURL string, body []byte) error {
	if len(body) < antiBotStubThreshold {
		return fmt.Errorf("received anti-bot stub from %s (%d bytes); "+
			"the User-Agent likely needs updating. %s",
			pageURL, len(body), recoveryHint)
	}
	return fmt.Errorf("could not locate ServiceTags JSON URL on %s; "+
		"page layout may have changed. %s", pageURL, recoveryHint)
}

func GetIPRanges(ctx context.Context, config Config) error {
	raw, err := fetchRawData(ctx, config.Source)
	if err != nil {
		return err
	}

	filters := config.Filters
	if config.Filter != "" {
		filters = filtersFromComposite(config.Filter)
	}
	prefixes, err := filtrateIPRanges(raw, config.IPType, filters)
	if err != nil {
		utils.DropCache(config.Source)
		return err
	}
	if config.List != "" {
		return printListedValues(prefixes, config.List)
	}
	if config.Merge {
		return utils.PrintMerged(prefixes, func(p Prefix) string { return p.Address })
	}
	return printIPRanges(prefixes, config.Verbosity)
}

func printListedValues(prefixes []Prefix, dim string) error {
	var get func(Prefix) string
	switch dim {
	case "regions":
		get = func(p Prefix) string { return p.Region }
	case "services":
		get = func(p Prefix) string { return p.Service }
	default:
		return fmt.Errorf("unknown list dimension %q (valid: regions, services)", dim)
	}

	values := make([]string, 0, len(prefixes))
	for _, p := range prefixes {
		values = append(values, get(p))
	}
	values = utils.DedupeSorted(values)
	if len(values) == 0 {
		fmt.Fprintln(os.Stderr, "No values to display.")
		return nil
	}
	w := bufio.NewWriter(os.Stdout)
	for _, v := range values {
		_, _ = fmt.Fprintln(w, v)
	}
	return utils.FlushOutput(w)
}

// fetchRawData mirrors utils.GetRawData's source dispatch but adds a
// scrape step when the resolved endpoint is the Microsoft details.aspx page.
// Hosted runs go through utils.GetCached so the resolved JSON gets cached
// under the "azure" key — without that wrapper the scrape+download URL
// path would refetch on every invocation (raw URLs aren't cached).
func fetchRawData(ctx context.Context, source string) (string, error) {
	var endpointURL, cacheKey string
	switch {
	case strings.HasPrefix(source, "https://") || strings.HasPrefix(source, "http://"):
		endpointURL = source
	case utils.IsConfiguredSource(source):
		if lf := viper.GetString(source + "_local_file"); lf != "" {
			return utils.GetRawData(ctx, source)
		}
		endpointURL = viper.GetString(source + "_endpoint")
		if endpointURL == "" {
			endpointURL = utils.DefaultEndpoints[source]
		}
		cacheKey = source
	default:
		return utils.GetRawData(ctx, source)
	}

	if endpointURL == "" {
		return utils.GetRawData(ctx, source)
	}
	if err := utils.ValidateHTTPURL(endpointURL); err != nil {
		return "", fmt.Errorf("invalid endpoint for source %q: %w", source, err)
	}

	return utils.GetCached(ctx, cacheKey, func(ctx context.Context) (string, error) {
		if strings.HasSuffix(strings.ToLower(endpointURL), ".json") {
			return utils.GetRawData(ctx, endpointURL)
		}
		jsonURL, err := scrapeJSONURL(ctx, endpointURL)
		if err != nil {
			return "", err
		}
		return utils.GetRawData(ctx, jsonURL)
	})
}

func scrapeJSONURL(ctx context.Context, pageURL string) (string, error) {
	fmt.Fprintln(os.Stderr, "Resolving Azure ServiceTags JSON URL from:", utils.SanitizeURL(pageURL))

	jsonURL, retry, err := scrapePage(ctx, pageURL, "")
	if retry {
		utils.Debugf("azure: no usable link from %s, retrying with browser User-Agent", utils.SanitizeURL(pageURL))
		jsonURL, _, err = scrapePage(ctx, pageURL, browserUA)
	}
	return jsonURL, err
}

// scrapePage sends Go's default User-Agent when userAgent is empty. retry is
// true when the server answered but gave no usable link.
func scrapePage(ctx context.Context, pageURL, userAgent string) (jsonURL string, retry bool, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pageURL, nil)
	if err != nil {
		return "", false, fmt.Errorf("build request for %s: %w", pageURL, err)
	}
	if userAgent != "" {
		req.Header.Set("User-Agent", userAgent)
	}

	client, err := utils.NewHTTPClient()
	if err != nil {
		return "", false, err
	}
	started := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		utils.Debugf("http: GET %s failed after %s", utils.SanitizeURL(pageURL), time.Since(started).Round(time.Millisecond))
		return "", false, fmt.Errorf("fetch %s: %w", pageURL, err)
	}
	defer resp.Body.Close()
	utils.Debugf("http: GET %s returned %d after %s", utils.SanitizeURL(pageURL), resp.StatusCode, time.Since(started).Round(time.Millisecond))

	if resp.StatusCode >= 400 {
		return "", true, fmt.Errorf("unexpected status %d from %s", resp.StatusCode, pageURL)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxAzurePageBytes+1))
	if err != nil {
		return "", false, fmt.Errorf("read body from %s: %w", pageURL, err)
	}
	if len(body) > maxAzurePageBytes {
		return "", false, fmt.Errorf("page from %s exceeds %d byte limit", pageURL, maxAzurePageBytes)
	}
	utils.Debugf("http: read %d bytes from %s", len(body), utils.SanitizeURL(pageURL))

	match := jsonURLRegex.FindString(string(body))
	if match == "" {
		return "", true, scrapeMissError(pageURL, body)
	}
	return match, false, nil
}

func separateFilters(filterFlagValues string) []string {
	stripped := strings.ReplaceAll(filterFlagValues, " ", "")
	parts := strings.Split(stripped, ",")

	var filterSlice []string
	for _, p := range parts {
		if p == "" {
			filterSlice = append(filterSlice, "*")
		} else {
			filterSlice = append(filterSlice, p)
		}
	}
	for len(filterSlice) < 2 {
		filterSlice = append(filterSlice, "*")
	}
	if len(filterSlice) > 2 {
		filterSlice = filterSlice[:2]
	}
	return filterSlice
}

func filtersFromComposite(filter string) Filters {
	parts := separateFilters(filter)
	return Filters{
		Region:  wildcardToEmpty(parts[0]),
		Service: wildcardToEmpty(parts[1]),
	}
}

func wildcardToEmpty(value string) []string {
	if value == "*" {
		return nil
	}
	return []string{value}
}

func filtrateIPRanges(raw, ipType string, filters Filters) ([]Prefix, error) {
	var data rawData
	if err := json.Unmarshal([]byte(raw), &data); err != nil {
		return nil, fmt.Errorf("parse azure service-tags json: %w", err)
	}

	totalPrefixes := 0
	for _, v := range data.Values {
		for i, addr := range v.Properties.AddressPrefixes {
			totalPrefixes++
			if !utils.IsCIDR(addr) {
				return nil, fmt.Errorf("validate azure service %q prefix %d: %q is not a valid CIDR", v.Name, i+1, addr)
			}
		}
	}
	if totalPrefixes == 0 {
		return nil, fmt.Errorf("validate azure service-tags json: no IP ranges found")
	}

	var result []Prefix
	for _, v := range data.Values {
		if !matchesFilter(v.Properties, filters) {
			continue
		}
		for _, addr := range v.Properties.AddressPrefixes {
			if !ipVersionMatches(addr, ipType) {
				continue
			}
			result = append(result, Prefix{
				Address: addr,
				Region:  v.Properties.Region,
				Service: v.Properties.SystemService,
			})
		}
	}
	return result, nil
}

func matchesFilter(p properties, filters Filters) bool {
	return (len(filters.Region) == 0 || utils.ContainsIgnoreCase(filters.Region, p.Region)) &&
		(len(filters.Service) == 0 || utils.ContainsIgnoreCase(filters.Service, p.SystemService))
}

func ipVersionMatches(addr, ipType string) bool {
	switch ipType {
	case "ipv4":
		return utils.IsIPv4(addr)
	case "ipv6":
		return utils.IsIPv6(addr)
	}
	return true
}

func printIPRanges(prefixes []Prefix, verbosity string) error {
	if len(prefixes) == 0 {
		fmt.Fprintln(os.Stderr, "No IP ranges to display.")
		return nil
	}

	w := bufio.NewWriter(os.Stdout)
	var printFunc func(Prefix)
	switch verbosity {
	case "mini":
		printFunc = func(p Prefix) {
			_, _ = fmt.Fprintf(w, "%s,%s,%s\n", p.Address, p.Region, p.Service)
		}
	case "full":
		printFunc = func(p Prefix) {
			_, _ = fmt.Fprintf(w, "IP Prefix: %s, Region: %s, Service: %s\n", p.Address, p.Region, p.Service)
		}
	default:
		// Prefixes repeat across service tags.
		seen := make(map[string]struct{}, len(prefixes))
		printFunc = func(p Prefix) {
			if _, dup := seen[p.Address]; dup {
				return
			}
			seen[p.Address] = struct{}{}
			_, _ = fmt.Fprintln(w, p.Address)
		}
	}

	for _, p := range prefixes {
		printFunc(p)
	}
	return utils.FlushOutput(w)
}
