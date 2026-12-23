package utils

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResolveSource(t *testing.T) {
	t.Cleanup(func() { viper.Reset() })

	viper.Set("source", "config")
	assert.Equal(t, "aws", ResolveSource("aws"))

	viper.Set("source", "hosted")
	assert.Equal(t, "aws", ResolveSource("aws"))
	assert.Equal(t, "cloudflare_ipv6", ResolveSource("cloudflare_ipv6"))

	viper.Set("source", "https://example.com/ranges.csv")
	assert.Equal(t, "https://example.com/ranges.csv", ResolveSource("aws"))

	viper.Set("source", "/tmp/local.csv")
	assert.Equal(t, "/tmp/local.csv", ResolveSource("aws"))

	viper.Set("source", "ranges.csv")
	assert.Equal(t, "ranges.csv", ResolveSource("aws"))
}

func TestContainsIgnoreCase(t *testing.T) {
	tests := []struct {
		name     string
		slice    []string
		item     string
		expected bool
	}{
		{"present same case", []string{"apple", "banana"}, "banana", true},
		{"present different case", []string{"apple", "Banana"}, "banana", true},
		{"absent", []string{"apple", "banana"}, "grape", false},
		{"empty slice", []string{}, "apple", false},
		{"empty item", []string{"apple"}, "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expected, ContainsIgnoreCase(tt.slice, tt.item))
		})
	}
}

func TestIPFamily(t *testing.T) {
	cases := []struct {
		input string
		v4    bool
		v6    bool
	}{
		{"1.2.3.4", true, false},
		{"1.2.3.0/24", true, false},
		{"2606:4700::/32", false, true},
		{"2001:4860:4860::8888", false, true},
		{"::ffff:1.2.3.4", false, true}, // IPv4-mapped IPv6
		{"not-an-ip", false, false},
		{"", false, false},
	}
	for _, c := range cases {
		t.Run(c.input, func(t *testing.T) {
			assert.Equal(t, c.v4, IsIPv4(c.input), "IsIPv4(%q)", c.input)
			assert.Equal(t, c.v6, IsIPv6(c.input), "IsIPv6(%q)", c.input)
		})
	}
}

func TestIsCIDR(t *testing.T) {
	assert.True(t, IsCIDR("1.2.3.0/24"))
	assert.True(t, IsCIDR("2606:4700::/32"))
	assert.False(t, IsCIDR("1.2.3.4"))
	assert.False(t, IsCIDR("not-an-ip"))
}

func TestFlushOutput(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out.txt")
	file, err := os.Create(path)
	require.NoError(t, err)

	w := bufio.NewWriter(file)
	_, _ = w.WriteString("1.1.1.0/24\n")
	require.NoError(t, FlushOutput(w))
	require.NoError(t, file.Close())

	got, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "1.1.1.0/24\n", string(got))

	for name, output := range map[string]string{
		"error on flush":         "1.1.1.0/24\n",
		"error before the flush": strings.Repeat("1.1.1.0/24\n", 1000),
	} {
		t.Run(name, func(t *testing.T) {
			w := bufio.NewWriter(file)
			_, _ = w.WriteString(output)
			err := FlushOutput(w)
			assert.ErrorIs(t, err, os.ErrClosed)
			assert.ErrorContains(t, err, "write output: ")
		})
	}
}
