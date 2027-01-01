package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/hightemp/phvm/internal/ext"
	"github.com/hightemp/phvm/internal/fsutil"
	"github.com/hightemp/phvm/internal/log"
	"github.com/hightemp/phvm/internal/redact"
	"github.com/hightemp/phvm/internal/ui"
)

var extCmd = &cobra.Command{
	Use:   "ext",
	Short: "Manage PHP extensions",
	Long: `Manage PHP extensions from PECL.

Subcommands:
  list        - List installed extensions
  list-remote - List available PECL extensions
  install     - Install an extension
  uninstall   - Uninstall an extension
  enable      - Enable an extension
  disable     - Disable an extension`,
}

var extListCmd = &cobra.Command{
	Use:   "list",
	Short: "List installed extensions",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		paths := GetPaths()
		phpVersion, _ := cmd.Flags().GetString("php")

		var resolveErr error
		phpVersion, resolveErr = resolvePHPVersion(paths, phpVersion)
		if resolveErr != nil {
			return fmt.Errorf("failed to resolve installed PHP: %w", resolveErr)
		}

		extensions, err := ext.ListInstalledContext(cmd.Context(), paths, phpVersion)
		if err != nil {
			return fmt.Errorf("failed to list extensions: %w", err)
		}

		if len(extensions) == 0 {
			fmt.Fprintln(cmd.OutOrStdout(), "No extensions installed")
			return nil
		}

		_, err = fmt.Fprint(cmd.OutOrStdout(), formatExtensionList(extensions, phpVersion, commandPalette(cmd, cmd.OutOrStdout())))
		return err
	},
}

var extListRemoteCmd = &cobra.Command{
	Use:   "list-remote",
	Short: "List available PECL extensions",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		paths := GetPaths()
		client := getClient(paths)
		api := getPECLAPI(client)

		search, _ := cmd.Flags().GetString("search")
		limit, _ := cmd.Flags().GetInt("limit")

		var packages []string
		var err error

		if search != "" {
			log.Info("Searching for '%s'...", search)
			packages, err = api.SearchPackages(cmd.Context(), search)
		} else {
			log.Info("Fetching package list...")
			packages, err = api.ListPackages(cmd.Context())
		}

		if err != nil {
			return fmt.Errorf("failed to list packages: %w", err)
		}

		if limit > 0 && len(packages) > limit {
			packages = packages[:limit]
		}

		palette := commandPalette(cmd, cmd.OutOrStdout())
		for _, pkg := range packages {
			fmt.Fprintln(cmd.OutOrStdout(), palette.Text(ui.Value, redact.Text(pkg)))
		}

		if limit > 0 && len(packages) == limit {
			fmt.Fprintf(cmd.OutOrStdout(), "\n%s\n", palette.Text(ui.Muted, fmt.Sprintf("(showing first %d results)", limit)))
		}
		return nil
	},
}

func formatExtensionList(extensions []ext.Extension, phpVersion string, palette ui.Palette) string {
	var output strings.Builder
	paint := func(tone ui.Tone, text string) string { return palette.Text(tone, redact.Text(text)) }
	fmt.Fprintf(&output, "%s %s:\n\n", paint(ui.Heading, "Extensions for PHP"), paint(ui.Value, phpVersion))
	for _, entry := range extensions {
		tone := ui.Muted
		switch entry.State {
		case "enabled":
			tone = ui.Success
		case "disabled":
			tone = ui.Warning
		case "builtin":
			tone = ui.Info
		case "broken", "missing":
			tone = ui.Error
		}
		fmt.Fprintf(&output, "[%s] %s", paint(tone, entry.State), paint(ui.Name, entry.Name))
		if entry.Version != "" {
			fmt.Fprintf(&output, " (%s)", paint(ui.Value, entry.Version))
		}
		if entry.Module != "" && entry.Module != entry.Name {
			fmt.Fprintf(&output, " (module: %s)", paint(ui.Muted, entry.Module))
		}
		if entry.Problem != "" {
			fmt.Fprintf(&output, " - %s", paint(ui.Warning, entry.Problem))
		}
		output.WriteByte('\n')
	}
	return output.String()
}

var extInstallCmd = &cobra.Command{
	Use:   "install <extension>",
	Short: "Install a PECL extension",
	Long: `Install a PHP extension from PECL.

Without --version, the newest stable release that declares support for the
selected PHP is installed.

Examples:
  phvm ext install xdebug
  phvm ext install redis --version 5.3.7
  phvm ext install mongodb --php 8.3.30`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		extName := args[0]
		paths := GetPaths()

		phpVersion, _ := cmd.Flags().GetString("php")
		extVersion, _ := cmd.Flags().GetString("version")
		jobs := effectiveConfig.General.ParallelJobs
		sha256sum, _ := cmd.Flags().GetString("sha256")

		var resolveErr error
		phpVersion, resolveErr = resolvePHPVersion(paths, phpVersion)
		if resolveErr != nil {
			return fmt.Errorf("failed to resolve installed PHP: %w", resolveErr)
		}

		client := getClient(paths)
		installer := ext.NewInstaller(paths, client)

		customFlags := append([]string{}, configureCLIFlags...)

		opts := ext.InstallOptions{
			Name:        extName,
			Version:     extVersion,
			PHPVersion:  phpVersion,
			CustomFlags: customFlags,
			Jobs:        jobs,
			SHA256:      sha256sum,
		}

		if err := fsutil.ValidateName(extName); err != nil {
			return fmt.Errorf("failed to install extension: %w", err)
		}
		logName := "ext-" + strings.ToLower(extName) + "-" + phpVersion
		logPath := paths.LogFile(logName)
		var logSink io.Writer
		logFile, err := openBuildLog(paths, logName)
		if err != nil {
			log.Warn("Failed to create log file: %s", redact.Text(err.Error()))
			logPath = ""
		} else {
			defer logFile.Close()
			logSink = logFile
		}
		diagnostics := newBuildDiagnostics(logSink)
		installer.SetLogWriter(diagnostics)
		err = installer.Install(cmd.Context(), opts)
		flushErr := diagnostics.Flush()
		if err != nil {
			if stage := extensionStage(err); stage != "" {
				err = &installBuildError{cause: err, outputErr: flushErr, stage: stage, detail: diagnostics.cause(), logPath: logPath}
			}
			return fmt.Errorf("failed to install extension: %w", err)
		}
		return nil
	},
}

var extUninstallCmd = &cobra.Command{
	Use:   "uninstall <extension>",
	Short: "Uninstall an extension",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		extName := args[0]
		paths := GetPaths()

		phpVersion, _ := cmd.Flags().GetString("php")
		var resolveErr error
		phpVersion, resolveErr = resolvePHPVersion(paths, phpVersion)
		if resolveErr != nil {
			return fmt.Errorf("failed to resolve installed PHP: %w", resolveErr)
		}

		client := getClient(paths)
		installer := ext.NewInstaller(paths, client)

		if err := installer.Uninstall(cmd.Context(), extName, phpVersion); err != nil {
			return fmt.Errorf("failed to uninstall extension: %w", err)
		}
		return nil
	},
}

var extEnableCmd = &cobra.Command{
	Use:   "enable <extension>",
	Short: "Enable an extension",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		extName := args[0]
		paths := GetPaths()

		phpVersion, _ := cmd.Flags().GetString("php")
		var resolveErr error
		phpVersion, resolveErr = resolvePHPVersion(paths, phpVersion)
		if resolveErr != nil {
			return fmt.Errorf("failed to resolve installed PHP: %w", resolveErr)
		}

		if err := ext.EnableContext(cmd.Context(), paths, phpVersion, extName); err != nil {
			return fmt.Errorf("failed to enable extension: %w", err)
		}

		log.Success("Enabled %s", extName)
		return nil
	},
}

var extDisableCmd = &cobra.Command{
	Use:   "disable <extension>",
	Short: "Disable an extension",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		extName := args[0]
		paths := GetPaths()

		phpVersion, _ := cmd.Flags().GetString("php")
		var resolveErr error
		phpVersion, resolveErr = resolvePHPVersion(paths, phpVersion)
		if resolveErr != nil {
			return fmt.Errorf("failed to resolve installed PHP: %w", resolveErr)
		}

		if err := ext.DisableContext(cmd.Context(), paths, phpVersion, extName); err != nil {
			return fmt.Errorf("failed to disable extension: %w", err)
		}

		log.Success("Disabled %s", extName)
		return nil
	},
}

func init() {
	extCmd.AddCommand(extListCmd)
	extCmd.AddCommand(extListRemoteCmd)
	extCmd.AddCommand(extInstallCmd)
	extCmd.AddCommand(extUninstallCmd)
	extCmd.AddCommand(extEnableCmd)
	extCmd.AddCommand(extDisableCmd)

	// Common flags
	for _, c := range []*cobra.Command{extListCmd, extInstallCmd, extUninstallCmd, extEnableCmd, extDisableCmd} {
		c.Flags().String("php", "", "Installed PHP version or alias (default: current)")
	}

	extListRemoteCmd.Flags().String("search", "", "Search for extensions")
	extListRemoteCmd.Flags().Int("limit", 50, "Maximum results to show")

	extInstallCmd.Flags().String("version", "", "Extension version (default: newest stable release that supports the PHP version)")
	extInstallCmd.Flags().String("configure", "", "Additional configure flags")
	extInstallCmd.Flags().StringArray("configure-flag", nil, "One exact extension configure argument (repeatable; overrides --configure)")
	extInstallCmd.Flags().Int("jobs", 0, "Number of parallel build jobs (0: extension builder default)")
	extInstallCmd.Flags().String("sha256", "", "Pin the PECL archive SHA256; verifies cached bytes without channel metadata")
}
