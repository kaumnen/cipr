package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"sort"
	"strings"

	"github.com/kaumnen/cipr/internal/utils"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

var (
	cfgFile string
	version = ""
)

var rootCmd = &cobra.Command{
	Use:          "cipr",
	Short:        "Retrieve IP ranges from cloud providers and services",
	SilenceUsage: true,
	PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
		if err := initConfig(cmd); err != nil {
			return err
		}
		utils.SetDebug(viper.GetBool("debug"))
		if used := viper.ConfigFileUsed(); used != "" {
			utils.Debugf("config: using %s", used)
		} else {
			utils.Debugf("config: using defaults")
		}
		if err := utils.ValidateProxyURL(viper.GetString("proxy")); err != nil {
			return err
		}
		return nil
	},
	Long: `cipr is a CLI tool for retrieving IP ranges from various cloud providers
and services (Atlassian, AWS, Azure, Cloudflare, DigitalOcean, Fastly,
GitHub, Google Cloud, Googlebot, iCloud Private Relay).

It provides a quick and efficient way to access up-to-date IP ranges, useful
for network administrators, security professionals, and developers working
with cloud infrastructure.`,
}

func Execute() {
	err := rootCmd.Execute()
	if err != nil {
		os.Exit(1)
	}
}

func init() {
	rootCmd.Version = resolveVersion(version)
	if rootCmd.Version != "" {
		utils.UserAgent = "cipr/" + rootCmd.Version
	}

	rootCmd.PersistentFlags().StringVar(&cfgFile, "config", "", "Config file (default is $HOME/.config/cipr/cipr.toml)")

	rootCmd.PersistentFlags().BoolP("verbose", "v", false, "Enable verbose output (equivalent to --verbose-mode=full)")
	rootCmd.PersistentFlags().String("verbose-mode", "none", "Verbosity level: none, mini, full. Overrides --verbose")
	rootCmd.PersistentFlags().String("source", "config", "Data source: config, an HTTP(S) URL, or a local file path")
	rootCmd.PersistentFlags().Bool("merge", false, "Merge overlapping and adjacent ranges into the fewest CIDRs. Cannot be combined with verbose output; ignored with --list")
	rootCmd.PersistentFlags().Bool("no-cache", false, "Bypass cache (skip read and write)")
	rootCmd.PersistentFlags().String("proxy", "", "HTTP(S) proxy URL (defaults to standard proxy environment variables)")
	rootCmd.PersistentFlags().Bool("debug", false, "Enable diagnostic logging on stderr")

	viper.BindPFlag("verbose", rootCmd.PersistentFlags().Lookup("verbose"))
	viper.BindPFlag("verbose_mode", rootCmd.PersistentFlags().Lookup("verbose-mode"))
	viper.BindPFlag("source", rootCmd.PersistentFlags().Lookup("source"))
	viper.BindPFlag("merge", rootCmd.PersistentFlags().Lookup("merge"))
	viper.BindPFlag("no_cache", rootCmd.PersistentFlags().Lookup("no-cache"))
	viper.BindPFlag("proxy", rootCmd.PersistentFlags().Lookup("proxy"))
	viper.BindPFlag("debug", rootCmd.PersistentFlags().Lookup("debug"))
	// Ignore generic names such as DEBUG or SOURCE.
	viper.SetEnvPrefix("cipr")
	viper.SetEnvKeyReplacer(strings.NewReplacer("-", "_"))
}

// resolveVersion falls back to build info for go install builds.
func resolveVersion(linked string) string {
	if linked != "" {
		return linked
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return ""
}

func initConfig(cmd *cobra.Command) error {
	viper.AutomaticEnv()
	configure := cmd.Name() == configureCmd.Name()

	configPath := cfgFile
	if configPath == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			if configure {
				return fmt.Errorf("resolve config path: %w", err)
			}
			fmt.Fprintln(os.Stderr, "Warning: no home directory, using default settings")
			return nil
		}
		configPath = filepath.Join(home, ".config", "cipr", "cipr.toml")
	}

	if err := ensureConfigFile(configPath, cfgFile == "" || configure); err != nil {
		if configure {
			return err
		}
		fmt.Fprintf(os.Stderr, "Warning: %v, using default settings\n", err)
		return nil
	}

	viper.SetConfigFile(configPath)
	viper.SetConfigType("toml")
	if err := viper.ReadInConfig(); err != nil {
		return fmt.Errorf("read config file: %w", err)
	}
	return nil
}

func ensureConfigFile(configPath string, createIfMissing bool) error {
	_, err := os.Stat(configPath)
	switch {
	case err == nil:
		return nil
	case os.IsNotExist(err) && createIfMissing:
		return createDefaultConfig(configPath)
	case os.IsNotExist(err):
		return nil
	default:
		return fmt.Errorf("inspect config file: %w", err)
	}
}

func resolveVerbosity(cmd *cobra.Command) (string, error) {
	var verbosity string
	switch {
	case cmd.Flags().Changed("verbose-mode"):
		verbosity, _ = cmd.Flags().GetString("verbose-mode")
	case cmd.Flags().Changed("verbose"):
		enabled, _ := cmd.Flags().GetBool("verbose")
		if enabled {
			verbosity = "full"
		} else {
			verbosity = "none"
		}
	default:
		verbosity = viper.GetString("verbose_mode")
		if verbosity == "" || verbosity == "none" && viper.GetBool("verbose") {
			if viper.GetBool("verbose") {
				verbosity = "full"
			} else {
				verbosity = "none"
			}
		}
	}

	if !isValidVerbosity(verbosity) {
		return "", fmt.Errorf("invalid verbosity level %q (allowed: none, mini, full)", verbosity)
	}
	if verbosity != "none" && viper.GetBool("merge") {
		return "", fmt.Errorf("--merge cannot be used with %s verbosity (add --verbose-mode none if it is set in the config or environment)", verbosity)
	}
	return verbosity, nil
}

func isValidVerbosity(v string) bool {
	switch v {
	case "none", "mini", "full":
		return true
	}
	return false
}

func createDefaultConfig(configPath string) error {
	dir := filepath.Dir(configPath)
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("create config directory: %w", err)
		}
	}

	file, err := os.OpenFile(configPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("create config file: %w", err)
	}
	defer func() { _ = file.Close() }()

	const header = `# cipr config. Override per-provider data sources here, or pass --source on
# the command line. For each provider:
#   <provider>_endpoint   = URL fetched when --source=config (the default).
#                           Empty means cipr's built-in default URL.
#   <provider>_local_file = if set, read ranges from this path instead of the network
#   <provider>_cache_ttl  = how long to reuse a cached hosted response. Go duration
#                           string ("24h", "30m"). "0s" disables caching for this
#                           provider; defaults to 24h if unset or unparseable.

proxy = ""
debug = false

`
	if _, err := fmt.Fprint(file, header); err != nil {
		return fmt.Errorf("write config file: %w", err)
	}

	keys := make([]string, 0, len(utils.DefaultEndpoints))
	for k := range utils.DefaultEndpoints {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	for _, k := range keys {
		_, err := fmt.Fprintf(file, "%s_endpoint = \"\"\n%s_local_file = \"\"\n%s_cache_ttl = \"24h\"\n\n", k, k, k)
		if err != nil {
			return fmt.Errorf("write config file: %w", err)
		}
	}
	return file.Close()
}

func resolveIPType(ipv4, ipv6 bool) string {
	switch {
	case ipv4 && !ipv6:
		return "ipv4"
	case ipv6 && !ipv4:
		return "ipv6"
	default:
		return "both"
	}
}
