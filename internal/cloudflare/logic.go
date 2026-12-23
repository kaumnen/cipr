package cloudflare

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/kaumnen/cipr/internal/utils"
)

type Config struct {
	Source    string
	IPType    string
	Verbosity string
	Merge     bool
}

func GetIPRanges(ctx context.Context, config Config) error {
	rawData, err := utils.GetRawData(ctx, config.Source)
	if err != nil {
		return err
	}
	ipRanges, err := parseIPRanges(rawData)
	if err != nil {
		utils.DropCache(config.Source)
		return err
	}
	filtered := filterIPType(ipRanges, config.IPType)
	if config.Merge {
		return utils.PrintMerged(filtered, func(ip string) string { return ip })
	}
	return printIPRanges(filtered, config.Verbosity)
}

func filterIPType(ipRanges []string, ipType string) []string {
	var keep func(string) bool
	switch ipType {
	case "ipv4":
		keep = utils.IsIPv4
	case "ipv6":
		keep = utils.IsIPv6
	default:
		return ipRanges
	}
	var result []string
	for _, ip := range ipRanges {
		if keep(ip) {
			result = append(result, ip)
		}
	}
	return result
}

func parseIPRanges(rawData string) ([]string, error) {
	lines := strings.Split(rawData, "\n")
	var ipRanges []string
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			if !utils.IsCIDR(trimmed) {
				return nil, fmt.Errorf("validate cloudflare line %d: %q is not a valid CIDR", i+1, trimmed)
			}
			ipRanges = append(ipRanges, trimmed)
		}
	}
	if len(ipRanges) == 0 {
		return nil, fmt.Errorf("validate cloudflare data: no IP ranges found")
	}
	return ipRanges, nil
}

func printIPRanges(ipRanges []string, verbosity string) error {
	if len(ipRanges) == 0 {
		fmt.Fprintln(os.Stderr, "No IP ranges to display.")
		return nil
	}

	w := bufio.NewWriter(os.Stdout)
	for _, ip := range ipRanges {
		if verbosity == "full" {
			_, _ = fmt.Fprintf(w, "Cloudflare IP: %s\n", ip)
		} else {
			_, _ = fmt.Fprintln(w, ip)
		}
	}
	return utils.FlushOutput(w)
}
