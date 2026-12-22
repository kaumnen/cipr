package aws

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSeparateFilters(t *testing.T) {
	testCases := []struct {
		name     string
		input    string
		expected []string
	}{
		{
			name:     "Three items",
			input:    "one,two,three",
			expected: []string{"one", "two", "three"},
		},
		{
			name:     "Two items",
			input:    "one,two",
			expected: []string{"one", "two", "*"},
		},
		{
			name:     "Single item",
			input:    "single,",
			expected: []string{"single", "*", "*"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result := separateFilters(tc.input)
			assert.Equal(t, tc.expected, result, "Test case '%s' failed: input=%s, expected=%v, got=%v",
				tc.name, tc.input, tc.expected, result)
		})
	}
}

func TestFiltrateIPRanges(t *testing.T) {
	testCases := []struct {
		name     string
		ipType   string
		filters  Filters
		expected []IPPrefix
	}{
		{
			name:    "ipv4 - filters: us-east-1 region, EBS service",
			ipType:  "ipv4",
			filters: Filters{Region: []string{"us-east-1"}, Service: []string{"EBS"}},
			expected: []IPPrefix{
				IPv4Prefix{IPAddress: "44.192.140.112/28", Region: "us-east-1", Service: "EBS", NetworkBorderGroup: "us-east-1"},
				IPv4Prefix{IPAddress: "44.192.140.128/29", Region: "us-east-1", Service: "EBS", NetworkBorderGroup: "us-east-1"},
				IPv4Prefix{IPAddress: "44.222.159.166/31", Region: "us-east-1", Service: "EBS", NetworkBorderGroup: "us-east-1"},
				IPv4Prefix{IPAddress: "44.222.159.176/28", Region: "us-east-1", Service: "EBS", NetworkBorderGroup: "us-east-1"},
			},
		},
		{
			name:   "ipv6 - filters: eu-central-1 region, S3 service, eu-central-1 network border group",
			ipType: "ipv6",
			filters: Filters{
				Region:             []string{"eu-central-1"},
				Service:            []string{"S3"},
				NetworkBorderGroup: []string{"eu-central-1"},
			},
			expected: []IPPrefix{
				IPv6Prefix{IPv6Address: "2a05:d070:4000::/40", Region: "eu-central-1", Service: "S3", NetworkBorderGroup: "eu-central-1"},
				IPv6Prefix{IPv6Address: "2a05:d079:4000::/40", Region: "eu-central-1", Service: "S3", NetworkBorderGroup: "eu-central-1"},
				IPv6Prefix{IPv6Address: "2a05:d034:4000::/40", Region: "eu-central-1", Service: "S3", NetworkBorderGroup: "eu-central-1"},
				IPv6Prefix{IPv6Address: "2a05:d07a:4000::/40", Region: "eu-central-1", Service: "S3", NetworkBorderGroup: "eu-central-1"},
				IPv6Prefix{IPv6Address: "2a05:d078:4000::/40", Region: "eu-central-1", Service: "S3", NetworkBorderGroup: "eu-central-1"},
				IPv6Prefix{IPv6Address: "2a05:d050:4000::/40", Region: "eu-central-1", Service: "S3", NetworkBorderGroup: "eu-central-1"},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			rawData := mockGetReq()

			result, err := filtrateIPRanges(rawData, tc.ipType, tc.filters)
			assert.NoError(t, err)

			assert.Equal(t, len(tc.expected), len(result), "Test case '%s' failed: expected %d items, got %d",
				tc.name, len(tc.expected), len(result))

			for i, expectedIP := range tc.expected {
				assert.Equal(t, expectedIP.GetIPAddress(), result[i].GetIPAddress(), "IP address mismatch at index %d", i)
				assert.Equal(t, expectedIP.GetRegion(), result[i].GetRegion(), "Region mismatch at index %d", i)
				assert.Equal(t, expectedIP.GetService(), result[i].GetService(), "Service mismatch at index %d", i)
				assert.Equal(t, expectedIP.GetNetworkBorderGroup(), result[i].GetNetworkBorderGroup(), "Network border group mismatch at index %d", i)
			}
		})
	}
}

func TestFiltrateIPRanges_Validation(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{name: "malformed JSON", raw: `{`, want: "parse aws"},
		{name: "empty payload", raw: `{}`, want: "no IP ranges found"},
		{name: "invalid CIDR", raw: `{"prefixes":[{"ip_prefix":"not-a-cidr"}]}`, want: "IPv4 prefix 1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := filtrateIPRanges(tt.raw, "ipv4", Filters{})
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.want)
		})
	}
}

func TestMatchesFilterMultipleValues(t *testing.T) {
	prefix := IPv4Prefix{Region: "eu-central-1", Service: "S3", NetworkBorderGroup: "eu-central-1"}

	assert.True(t, matchesFilter(prefix, Filters{
		Region:             []string{"eu-west-1", "EU-CENTRAL-1"},
		Service:            []string{"EC2", "s3"},
		NetworkBorderGroup: []string{"eu-central-1", "global"},
	}))
	assert.False(t, matchesFilter(prefix, Filters{
		Region:  []string{"eu-west-1", "eu-central-1"},
		Service: []string{"EC2", "DYNAMODB"},
	}))
}

func TestPrintIPRanges(t *testing.T) {
	testCases := []struct {
		name           string
		IPranges       []IPPrefix
		verbosity      string
		expectedOutput string
	}{
		{
			name:           "Empty IP range list",
			IPranges:       []IPPrefix{},
			verbosity:      "none",
			expectedOutput: "",
		},
		{
			name: "IPv4 - Verbosity None",
			IPranges: []IPPrefix{
				IPv4Prefix{IPAddress: "52.216.160.0/23", Region: "us-east-1", Service: "S3", NetworkBorderGroup: "us-east-1"},
				IPv4Prefix{IPAddress: "54.240.224.0/21", Region: "us-west-1", Service: "dynamodb", NetworkBorderGroup: "us-west-1"},
			},
			verbosity:      "none",
			expectedOutput: "52.216.160.0/23\n54.240.224.0/21\n",
		},
		{
			name: "Verbosity None prints each prefix once",
			IPranges: []IPPrefix{
				IPv4Prefix{IPAddress: "3.5.140.0/22", Region: "us-east-1", Service: "AMAZON", NetworkBorderGroup: "us-east-1"},
				IPv4Prefix{IPAddress: "52.216.160.0/23", Region: "us-east-1", Service: "S3", NetworkBorderGroup: "us-east-1"},
				IPv4Prefix{IPAddress: "3.5.140.0/22", Region: "us-east-1", Service: "EC2", NetworkBorderGroup: "us-east-1"},
			},
			verbosity:      "none",
			expectedOutput: "3.5.140.0/22\n52.216.160.0/23\n",
		},
		{
			name: "Verbosity Mini keeps rows that differ by service",
			IPranges: []IPPrefix{
				IPv4Prefix{IPAddress: "3.5.140.0/22", Region: "us-east-1", Service: "AMAZON", NetworkBorderGroup: "us-east-1"},
				IPv4Prefix{IPAddress: "3.5.140.0/22", Region: "us-east-1", Service: "EC2", NetworkBorderGroup: "us-east-1"},
			},
			verbosity:      "mini",
			expectedOutput: "3.5.140.0/22,us-east-1,AMAZON,us-east-1\n3.5.140.0/22,us-east-1,EC2,us-east-1\n",
		},
		{
			name: "IPv6 - Verbosity Mini",
			IPranges: []IPPrefix{
				IPv6Prefix{IPv6Address: "2600:1f18:400:d000::/56", Region: "us-east-1", Service: "EC2", NetworkBorderGroup: "us-east-1"},
			},
			verbosity:      "mini",
			expectedOutput: "2600:1f18:400:d000::/56,us-east-1,EC2,us-east-1\n",
		},
		{
			name: "Mixed IPv4/IPv6 - Verbosity Full",
			IPranges: []IPPrefix{
				IPv4Prefix{IPAddress: "3.5.140.0/22", Region: "us-east-1", Service: "AMAZON", NetworkBorderGroup: "us-east-1"},
				IPv6Prefix{IPv6Address: "2600:1f18:480:d000::/56", Region: "us-west-2", Service: "ROUTE53", NetworkBorderGroup: "us-west-2"},
			},
			verbosity:      "full",
			expectedOutput: "IP Prefix: 3.5.140.0/22, Region: us-east-1, Service: AMAZON, Network Border Group: us-east-1\nIP Prefix: 2600:1f18:480:d000::/56, Region: us-west-2, Service: ROUTE53, Network Border Group: us-west-2\n",
		},
		{
			name: "Invalid Verbosity - Defaults to None",
			IPranges: []IPPrefix{
				IPv4Prefix{IPAddress: "15.181.152.0/22", Region: "eu-west-1", Service: "CLOUDFRONT", NetworkBorderGroup: "eu-west-1"},
			},
			verbosity:      "invalid",
			expectedOutput: "15.181.152.0/22\n",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			oldStdout := os.Stdout
			r, w, _ := os.Pipe()
			os.Stdout = w

			require.NoError(t, printIPRanges(tc.IPranges, tc.verbosity))

			w.Close()
			os.Stdout = oldStdout

			var buf bytes.Buffer
			io.Copy(&buf, r)
			output := buf.String()

			assert.Equal(t, tc.expectedOutput, output, "Output mismatch for test case: %s", tc.name)
		})
	}
}

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	oldStdout := os.Stdout
	r, w, err := os.Pipe()
	require.NoError(t, err)
	os.Stdout = w

	fn()

	w.Close()
	os.Stdout = oldStdout

	var buf bytes.Buffer
	_, _ = io.Copy(&buf, r)
	return buf.String()
}

func TestPrintListedValues(t *testing.T) {
	prefixes := []IPPrefix{
		IPv4Prefix{Region: "us-east-1", Service: "EC2", NetworkBorderGroup: "us-east-1"},
		IPv4Prefix{Region: "us-east-1", Service: "S3", NetworkBorderGroup: "us-east-1"},
		IPv6Prefix{Region: "eu-west-1", Service: "EC2", NetworkBorderGroup: "eu-west-1"},
		IPv4Prefix{Region: "", Service: "AMAZON", NetworkBorderGroup: ""},
	}

	t.Run("regions sorted and deduped", func(t *testing.T) {
		out := captureStdout(t, func() {
			require.NoError(t, printListedValues(prefixes, "regions"))
		})
		assert.Equal(t, "eu-west-1\nus-east-1\n", out)
	})

	t.Run("services sorted and deduped", func(t *testing.T) {
		out := captureStdout(t, func() {
			require.NoError(t, printListedValues(prefixes, "services"))
		})
		assert.Equal(t, "AMAZON\nEC2\nS3\n", out)
	})

	t.Run("network-border-groups sorted and deduped", func(t *testing.T) {
		out := captureStdout(t, func() {
			require.NoError(t, printListedValues(prefixes, "network-border-groups"))
		})
		assert.Equal(t, "eu-west-1\nus-east-1\n", out)
	})

	t.Run("empty input prints placeholder", func(t *testing.T) {
		out := captureStdout(t, func() {
			require.NoError(t, printListedValues(nil, "regions"))
		})
		assert.Empty(t, out, "placeholder belongs on stderr")
	})

	t.Run("unknown dim returns error", func(t *testing.T) {
		err := printListedValues(prefixes, "bogus")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "unknown list dimension")
	})
}

func TestGetIPRanges_List(t *testing.T) {
	cfg := Config{
		Source:    filepath.Join("..", "testdata", "mock_ip_ranges_response.json"),
		IPType:    "",
		Filter:    "",
		List:      "regions",
		Verbosity: "none",
	}

	out := captureStdout(t, func() {
		require.NoError(t, GetIPRanges(context.Background(), cfg))
	})

	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	require.NotEmpty(t, lines)
	assert.True(t, sort.StringsAreSorted(lines), "regions output not sorted: %v", lines)

	seen := make(map[string]struct{})
	for _, l := range lines {
		assert.NotEmpty(t, l, "empty region surfaced")
		_, dup := seen[l]
		assert.False(t, dup, "duplicate region %q", l)
		seen[l] = struct{}{}
	}
}
