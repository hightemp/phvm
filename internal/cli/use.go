package cli

import (
	"bytes"
	"context"
	"debug/pe"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/hightemp/phvm/internal/core"
	"github.com/hightemp/phvm/internal/fsutil"
	"github.com/hightemp/phvm/internal/log"
	"github.com/hightemp/phvm/internal/process"
	"github.com/hightemp/phvm/internal/redact"
)

var useCmd = &cobra.Command{
	Use:   "use [version|alias]",
	Short: "Switch to a PHP version",
	Long: `Switch the current PHP version.

Without an argument, read the nearest .php-version from the current directory
or one of its parents. The file contains one version or local alias using the
same syntax as an explicit argument. An explicit argument ignores the file.

The version can be a full version number (8.3.30), a partial version (8.3),
or a local alias (default, prod). Partial versions select the newest matching
installed release. The v and php- prefixes are accepted.

Local aliases take precedence. Without a local alias, latest and stable select
the newest installed release, without network access. Define lts explicitly
as a local alias if needed. Alias cycles and missing versions are errors.

Examples:
  phvm use
  phvm use 8.3.30
  phvm use 8.3
  phvm use default
  phvm use latest`,
	Args:              cobra.MaximumNArgs(1),
	ValidArgsFunction: completeInstalledPHP,
	RunE: func(cmd *cobra.Command, args []string) error {
		var versionArg, projectFile string
		if len(args) == 1 {
			versionArg = args[0]
		} else {
			var err error
			versionArg, projectFile, err = findProjectPHPVersion()
			if err != nil {
				return err
			}
		}
		paths := GetPaths()

		installed := core.NewInstalledManager(paths)
		current := core.NewCurrentManager(paths)

		version, err := installed.Resolve(versionArg)
		if err != nil {
			resolutionErr := redact.Error(err, versionArg)
			if projectFile != "" {
				return fmt.Errorf("resolve %s: %w", projectFile, resolutionErr)
			}
			return resolutionErr
		}

		if err := checkPHPRuns(cmd.Context(), paths, version); err != nil {
			return err
		}

		// Switch
		if err := current.Set(version); err != nil {
			return fmt.Errorf("switch PHP version: %w", err)
		}

		log.Success("Now using PHP %s", version)
		return nil
	},
}

var currentCmd = &cobra.Command{
	Use: "current", Short: "Show the current PHP version", Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		paths := GetPaths()
		current := core.NewCurrentManager(paths)
		version, err := current.Get()
		if err != nil {
			return fmt.Errorf("resolve current PHP: %w; run phvm use <version>", err)
		}
		if _, err := installedBinaryPath(paths, version, core.PHPBinary()); err != nil {
			return err
		}
		showPath, _ := cmd.Flags().GetBool("path")
		if showPath {
			path, err := current.GetPath()
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), path)
			return err
		}
		_, err = fmt.Fprintln(cmd.OutOrStdout(), version)
		return err
	},
}

func init() { currentCmd.Flags().Bool("path", false, "Show the path instead of version") }

var whichCmd = &cobra.Command{
	Use: "which [binary]", Short: "Show path to an existing executable in current PHP", Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		paths := GetPaths()
		version, err := core.NewCurrentManager(paths).Get()
		if err != nil {
			return fmt.Errorf("resolve current PHP: %w", err)
		}
		binary := core.PHPBinary()
		if len(args) > 0 {
			binary = args[0]
			if binary == "php" {
				binary = core.PHPBinary()
			}
		}
		path, err := installedBinaryPath(paths, version, binary)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(cmd.OutOrStdout(), path)
		return err
	},
}

// windowsExecutable applies the extensions that cmd.exe can launch.
func windowsExecutable(root *os.Root, name string) (string, error) {
	extensions := []string{".exe", ".bat", ".cmd"}
	if slices.Contains(extensions, strings.ToLower(filepath.Ext(name))) {
		return name, nil
	}
	for _, ext := range extensions {
		if _, err := root.Lstat(filepath.Join("bin", name+ext)); err == nil {
			return name + ext, nil
		}
	}
	return "", fmt.Errorf("binary %s is unavailable or not executable", name)
}

func installedBinaryPath(paths *core.Paths, version, binary string) (string, error) {
	if err := fsutil.ValidateName(binary); err != nil {
		return "", err
	}
	root, err := paths.OpenVersion(version, false)
	if err != nil {
		return "", err
	}
	defer root.Close()
	if runtime.GOOS == "windows" {
		if binary, err = windowsExecutable(root, binary); err != nil {
			return "", err
		}
	}
	info, err := root.Lstat(filepath.Join("bin", binary))
	if err != nil {
		return "", fmt.Errorf("binary %s is unavailable: %w", binary, err)
	}
	if !info.Mode().IsRegular() || runtime.GOOS != "windows" && info.Mode().Perm()&0111 == 0 {
		return "", fmt.Errorf("binary %s is not a regular executable", binary)
	}
	if binary == "php.exe" {
		// A damaged file passes the check of its name.
		file, err := root.Open(filepath.Join("bin", binary))
		if err != nil {
			return "", fmt.Errorf("binary %s is unavailable: %w", binary, err)
		}
		_, err = pe.NewFile(file)
		_ = file.Close()
		if err != nil {
			return "", fmt.Errorf("binary %s of PHP %s is not a Windows program; run phvm install %s --force", binary, version, version)
		}
	}
	return filepath.Abs(filepath.Join(paths.VersionBin(version), binary))
}

// checkPHPRuns starts the selected PHP, which also finds missing libraries.
func checkPHPRuns(ctx context.Context, paths *core.Paths, version string) error {
	php, err := installedBinaryPath(paths, version, core.PHPBinary())
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := process.CommandContext(ctx, php, "-n", "-r", "echo PHP_VERSION, PHP_EOL, PHP_CONFIG_FILE_SCAN_DIR, PHP_EOL;")
	cmd.WaitDelay = time.Second
	var diagnostics bytes.Buffer
	cmd.Stderr = &diagnostics
	output, err := cmd.Output()
	if err != nil {
		detail, _, _ := strings.Cut(strings.TrimSpace(diagnostics.String()), "\n")
		if detail != "" {
			detail = ": " + redact.Text(shortDiagnosticLine(detail))
		}
		return fmt.Errorf("PHP %s does not start: %w%s; run phvm install %s --force", version, err, detail, version)
	}
	actual, scanDir, reported := strings.Cut(strings.ReplaceAll(string(output), "\r\n", "\n"), "\n")
	if actual = strings.TrimSpace(actual); !strings.HasPrefix(actual, version) {
		return fmt.Errorf("the directory of PHP %s contains another program or version: %q; run phvm install %s --force", version, shortDiagnosticLine(redact.Text(actual)), version)
	}
	if reported {
		warnUnusedConfiguration(paths, version, strings.TrimSpace(scanDir))
	}
	return nil
}

// warnUnusedConfiguration explains that a PHP placed by hand ignores files that
// the ini and ext commands manage.
func warnUnusedConfiguration(paths *core.Paths, version, scanDir string) {
	etc, err := filepath.Abs(paths.VersionEtc(version))
	if err != nil {
		return
	}
	confD := filepath.Join(etc, "conf.d")
	same := func(a, b string) bool {
		first, err := os.Stat(a)
		if err != nil {
			return false
		}
		second, err := os.Stat(b)
		return err == nil && os.SameFile(first, second)
	}
	if scanDir == confD || same(scanDir, confD) || filepath.Clean(os.Getenv("PHP_INI_SCAN_DIR")) == confD {
		return
	}
	log.Warn("PHP %s was not built by phvm and does not read its managed configuration. Set PHPRC=%s and PHP_INI_SCAN_DIR=%s, or run phvm install %s --force", version, etc, confD, version)
}
