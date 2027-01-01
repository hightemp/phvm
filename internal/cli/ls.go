package cli

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/hightemp/phvm/internal/core"
	"github.com/hightemp/phvm/internal/log"
	"github.com/hightemp/phvm/internal/ui"
	"github.com/hightemp/phvm/internal/winbuild"
)

var lsCmd = &cobra.Command{
	Use:     "ls",
	Aliases: []string{"list"},
	Short:   "List installed PHP versions",
	Args:    cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		paths := GetPaths()
		installed := core.NewInstalledManager(paths)
		current := core.NewCurrentManager(paths)
		aliases := core.NewAliasManager(paths)

		versions, err := installed.List()
		if err != nil {
			return fmt.Errorf("list installed PHP versions: %w", err)
		}

		damaged, err := installed.Damaged()
		if err != nil {
			return fmt.Errorf("list damaged PHP versions: %w", err)
		}
		if len(versions) == 0 && len(damaged) == 0 {
			fmt.Fprintln(cmd.OutOrStdout(), "No PHP versions installed")
			fmt.Fprintln(cmd.OutOrStdout(), "Run 'phvm install <version>' to install a version")
			return nil
		}

		currentVer, err := current.Target()
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("read current PHP: %w", err)
		}
		defaultVer, err := aliases.GetDefault()
		if err != nil && !errors.Is(err, core.ErrAliasNotFound) {
			return fmt.Errorf("read default alias: %w", err)
		}
		// The alias may name a branch or another alias.
		if resolved, err := installed.Resolve("default"); err == nil && defaultVer != "" {
			defaultVer = resolved
		}

		logger := log.New(cmd.OutOrStdout(), log.LevelNormal)
		logger.SetNoColor(!effectiveConfig.General.Color)
		logger.SetColorMode(commandColorMode(cmd))
		logger.PrintVersions(versions, currentVer, defaultVer)
		palette := commandPalette(cmd, cmd.OutOrStdout())
		for _, version := range damaged {
			note := "damaged"
			if version == currentVer {
				note = "current, damaged"
			}
			note += "; run phvm install " + version + " --force or phvm uninstall " + version
			fmt.Fprintf(cmd.OutOrStdout(), "%s %s\n", palette.Text(ui.Error, "! "+version), palette.Text(ui.Muted, "("+note+")"))
		}
		return nil
	},
}

var lsRemoteCmd = &cobra.Command{
	Use:   "ls-remote [version]",
	Short: "List available PHP versions",
	Long: `List every PHP release available for installation from php.net.

Without an argument, releases are grouped by branch. With a major version or a
branch, or with --all, each X.Y.Z version is printed on its own line.

Examples:
  phvm ls-remote
  phvm ls-remote 8.3
  phvm ls-remote 8 --limit 3
  phvm ls-remote --all`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		all, _ := cmd.Flags().GetBool("all")
		limit, _ := cmd.Flags().GetInt("limit")
		if limit < 0 {
			return fmt.Errorf("--limit must not be negative")
		}
		prefix := ""
		if len(args) > 0 {
			prefix = args[0]
		}

		paths := GetPaths()
		api := getAPI(getClient(paths))
		log.Info("Fetching available versions...")
		versions, err := api.GetAvailableVersions(cmd.Context(), prefix)
		if err != nil {
			return fmt.Errorf("fetch PHP versions: %w", err)
		}
		branches, grouped := groupByBranch(versions, limit)
		palette := commandPalette(cmd, cmd.OutOrStdout())
		if all || prefix != "" {
			for _, branch := range branches {
				for _, version := range grouped[branch] {
					fmt.Fprintln(cmd.OutOrStdout(), palette.Text(ui.Value, version))
				}
			}
			return nil
		}
		supported, err := api.GetSupportedVersions(cmd.Context())
		if err != nil {
			return fmt.Errorf("fetch supported PHP branches: %w", err)
		}
		for _, branch := range branches {
			var notes []string
			if slices.Contains(supported, branch) {
				notes = append(notes, "supported")
			}
			if runtime.GOOS == "windows" && !winbuild.Supports(branch) {
				notes = append(notes, "not available on Windows")
			}
			heading := palette.Text(ui.Name, "PHP "+branch)
			if len(notes) > 0 {
				heading += " " + palette.Text(ui.Muted, "("+strings.Join(notes, ", ")+")")
			}
			fmt.Fprintln(cmd.OutOrStdout(), heading)
			// Ten versions per line fit an 80-column terminal.
			for chunk := range slices.Chunk(grouped[branch], 10) {
				fmt.Fprintln(cmd.OutOrStdout(), "  "+palette.Text(ui.Value, strings.Join(chunk, " ")))
			}
		}
		return nil
	},
}

// groupByBranch splits sorted versions into X.Y branches, keeping their order.
func groupByBranch(versions []string, limit int) ([]string, map[string][]string) {
	var branches []string
	grouped := make(map[string][]string)
	for _, version := range versions {
		branch := version[:strings.LastIndexByte(version, '.')]
		if grouped[branch] == nil {
			branches = append(branches, branch)
		}
		if limit == 0 || len(grouped[branch]) < limit {
			grouped[branch] = append(grouped[branch], version)
		}
	}
	return branches, grouped
}

func init() {
	lsRemoteCmd.Flags().Bool("all", false, "Print every version on its own line")
	lsRemoteCmd.Flags().Int("limit", 0, "Newest versions to show per branch (0: all)")
}
