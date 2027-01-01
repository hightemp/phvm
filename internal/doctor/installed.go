package doctor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/hightemp/phvm/internal/core"
	"github.com/hightemp/phvm/internal/process"
	"github.com/hightemp/phvm/internal/redact"
	"github.com/hightemp/phvm/internal/toolchain"
	"github.com/hightemp/phvm/internal/winbuild"
)

// checkInstalledSDK verifies that an installed PHP can build PECL extensions.
func checkInstalledSDK(ctx context.Context, paths *core.Paths, version string) CheckResult {
	result := CheckResult{Name: "PHP " + version + " extension SDK", Path: paths.VersionDir(version), Required: true, ProblemKind: "sdk"}
	check := unixSDK
	if runtime.GOOS == "windows" {
		check = windowsSDK
	}
	err := check(ctx, paths, version)
	if errors.Is(err, winbuild.ErrNoBuildTools) {
		result.Required, result.Unverified = false, true
		result.HelpText = "the files are present; to build a test module, run phvm doctor --php " + version + " --fix once"
		return result
	}
	if err != nil {
		result.Problem = err.Error()
		result.HelpText = "Extensions cannot be built; rebuild this version with phvm install " + version + " --force"
		return result
	}
	result.Found, result.ProblemKind = true, ""
	return result
}

func unixSDK(ctx context.Context, paths *core.Paths, version string) error {
	run := func(tool, option string) (string, error) {
		path := filepath.Join(paths.VersionBin(version), tool)
		ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		cmd := process.CommandContext(ctx, path, option)
		cmd.Env = []string(toolchain.Current())
		cmd.WaitDelay = time.Second
		output, err := cmd.CombinedOutput()
		if err != nil {
			return "", fmt.Errorf("%s %s: %w: %s", path, option, redact.Error(err, ""), redact.Text(strings.TrimSpace(string(output))))
		}
		return strings.TrimSpace(string(output)), nil
	}
	if _, err := run("phpize", "--version"); err != nil {
		return err
	}
	reported, err := run("php-config", "--version")
	if err != nil {
		return err
	}
	if reported != version {
		return fmt.Errorf("%s reports PHP %s instead of %s", filepath.Join(paths.VersionBin(version), "php-config"), reported, version)
	}
	include, err := run("php-config", "--include-dir")
	if err != nil {
		return err
	}
	return regularFiles(include, "main/php.h", "Zend/zend_modules.h")
}

func windowsSDK(ctx context.Context, paths *core.Paths, version string) error {
	major, _, _ := strings.Cut(version, ".")
	sdk := filepath.Join(paths.VersionDir(version), "SDK")
	if err := regularFiles(sdk, "phpize.bat", "script/phpize.js", "lib/php"+major+".lib", "include/main/php.h", "include/main/config.w32.h", "include/Zend/zend_modules.h"); err != nil {
		return err
	}
	info, err := core.NewInstalledManager(paths).GetVersionInfo(version)
	if err != nil {
		return err
	}
	if info == nil || info.Metadata == nil {
		return fmt.Errorf("PHP %s has no build metadata", version)
	}
	plan, err := winbuild.InstalledPlan(version, info.Metadata.ConfigureFlags)
	if err != nil {
		return err
	}
	return plan.TestExtension(ctx, paths, sdk, filepath.Join(paths.VersionBin(version), core.PHPBinary()))
}

func regularFiles(dir string, names ...string) error {
	for _, name := range names {
		path := filepath.Join(dir, filepath.FromSlash(name))
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s is not a regular file", path)
		}
	}
	return nil
}
