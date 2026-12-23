package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kaumnen/cipr/internal/utils"
	"github.com/pelletier/go-toml/v2"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResolveIPType(t *testing.T) {
	tests := []struct {
		name       string
		ipv4, ipv6 bool
		want       string
	}{
		{name: "neither", want: "both"},
		{name: "ipv4", ipv4: true, want: "ipv4"},
		{name: "ipv6", ipv6: true, want: "ipv6"},
		{name: "both", ipv4: true, ipv6: true, want: "both"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, resolveIPType(tt.ipv4, tt.ipv6))
		})
	}
}

func TestResolveVerbosityFromConfig(t *testing.T) {
	old := viper.Get("verbose_mode")
	viper.Set("verbose_mode", "mini")
	t.Cleanup(func() { viper.Set("verbose_mode", old) })

	got, err := resolveVerbosity(&cobra.Command{})
	require.NoError(t, err)
	assert.Equal(t, "mini", got)
}

func TestResolveVerbosityRejectsInvalidValue(t *testing.T) {
	old := viper.Get("verbose_mode")
	viper.Set("verbose_mode", "loud")
	t.Cleanup(func() { viper.Set("verbose_mode", old) })

	_, err := resolveVerbosity(&cobra.Command{})
	require.Error(t, err)
}

func TestResolveVerbosityRejectsMergeWithVerboseOutput(t *testing.T) {
	oldMode, oldMerge := viper.Get("verbose_mode"), viper.Get("merge")
	t.Cleanup(func() {
		viper.Set("verbose_mode", oldMode)
		viper.Set("merge", oldMerge)
	})
	viper.Set("merge", true)

	for _, mode := range []string{"mini", "full"} {
		viper.Set("verbose_mode", mode)
		_, err := resolveVerbosity(&cobra.Command{})
		assert.ErrorContains(t, err, "--merge cannot be used with "+mode+" verbosity")
	}

	viper.Set("verbose_mode", "none")
	got, err := resolveVerbosity(&cobra.Command{})
	require.NoError(t, err)
	assert.Equal(t, "none", got)
}

func TestEnsureConfigFileCreatesDefaultsForConfigure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "cipr.toml")
	require.NoError(t, ensureConfigFile(path, true))

	data, err := os.ReadFile(path)
	require.NoError(t, err)
	text := string(data)
	assert.Contains(t, text, `proxy = ""`)
	assert.Contains(t, text, "debug = false")

	var decoded map[string]any
	require.NoError(t, toml.Unmarshal(data, &decoded))
	for key, url := range utils.DefaultEndpoints {
		assert.Equal(t, "", decoded[key+"_endpoint"], key)
		assert.NotContains(t, text, url)
	}
}

func TestEnsureConfigFileLeavesMissingCustomConfigForNormalCommands(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.toml")
	require.NoError(t, ensureConfigFile(path, false))
	_, err := os.Stat(path)
	assert.True(t, os.IsNotExist(err))
}

func TestUsesConfiguredSources(t *testing.T) {
	assert.True(t, usesConfiguredSources("config"))
	assert.True(t, usesConfiguredSources("hosted"))
	assert.False(t, usesConfiguredSources("https://example.test/ranges"))
	assert.False(t, usesConfiguredSources("ranges.txt"))
}

func TestEnvironmentRequiresCiprPrefix(t *testing.T) {
	viper.AutomaticEnv()

	t.Setenv("SOURCE", "unprefixed.json")
	t.Setenv("VERBOSE", "true")
	assert.Equal(t, "config", viper.GetString("source"))
	assert.False(t, viper.GetBool("verbose"))

	t.Setenv("CIPR_SOURCE", "prefixed.json")
	t.Setenv("CIPR_NO_CACHE", "true")
	assert.Equal(t, "prefixed.json", viper.GetString("source"))
	assert.True(t, viper.GetBool("no_cache"))
}

func TestResolveVersion(t *testing.T) {
	assert.Equal(t, "v1.2.3", resolveVersion("v1.2.3"))
	if fallback := resolveVersion(""); fallback != "" {
		assert.True(t, strings.HasPrefix(fallback, "v"), "unexpected build-info version %q", fallback)
	}
}

func TestInitConfigWithoutHomeUsesDefaults(t *testing.T) {
	t.Setenv("HOME", "")

	require.NoError(t, initConfig(awsCmd))
	require.Error(t, initConfig(configureCmd))
}

func TestInitConfigUnwritableHomeUsesDefaults(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write to read-only directories")
	}
	home := t.TempDir()
	require.NoError(t, os.Chmod(home, 0o500))
	t.Cleanup(func() { _ = os.Chmod(home, 0o700) })
	t.Setenv("HOME", home)

	require.NoError(t, initConfig(awsCmd))
	require.Error(t, initConfig(configureCmd))
}
