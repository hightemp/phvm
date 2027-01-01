package ext

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/hightemp/phvm/internal/core"
	"github.com/hightemp/phvm/internal/fsutil"
	"github.com/hightemp/phvm/internal/log"
	"github.com/hightemp/phvm/internal/winbuild"
)

// prepareWindows checks the installed SDK and compiler before any download.
func (i *Installer) prepareWindows(ctx context.Context, version string) error {
	if !fsutil.Exists(filepath.Join(i.paths.VersionDir(version), "SDK", "phpize.bat")) {
		return fmt.Errorf("PHP %s has no development SDK; reinstall it with phvm install %s --force", version, version)
	}
	info, err := core.NewInstalledManager(i.paths).GetVersionInfo(version)
	if err != nil {
		return err
	}
	if info == nil || info.Metadata == nil {
		return fmt.Errorf("PHP %s has no build metadata; reinstall it with phvm install %s --force", version, version)
	}
	i.windowsPlan, err = winbuild.InstalledPlan(version, info.Metadata.ConfigureFlags)
	if err != nil {
		return err
	}
	if _, err := i.windowsPlan.Probe(ctx); err != nil {
		return fmt.Errorf("compiler check: %w; run phvm doctor --php %s --profile minimal --fix", err, version)
	}
	return nil
}

func (i *Installer) buildWindows(ctx context.Context, phpDir, work, source, module string, flags []string) error {
	if err := i.windowsPlan.Fetch(ctx, i.paths, i.client, work); err != nil {
		return fmt.Errorf("build dependencies: %w", err)
	}
	output := io.Discard
	if i.logWriter != nil {
		output = i.logWriter
	}
	if err := i.provideHeaders(phpDir, work, source); err != nil {
		return err
	}
	log.Info("Building with MSVC (%s x64 NTS)...", i.windowsPlan.CRT())
	dll, actual, err := i.windowsPlan.BuildExtension(ctx, filepath.Join(phpDir, "SDK"), source, module, flags, i.jobs, output)
	if err != nil {
		return fmt.Errorf("make: %w", err)
	}
	i.actualFlags = actual
	i.actualEnvironment = map[string]string{"MSVC": i.windowsPlan.CRT(), "ARCH": "x64", "PHP_SDK": winbuild.SDKVersion}
	// Publication expects the phpize layout used on Unix.
	modules := filepath.Join(source, "modules")
	if err := os.MkdirAll(modules, 0700); err != nil {
		return err
	}
	return fsutil.AtomicCopyFile(dll, filepath.Join(modules, extensionBinary(module)), 0600)
}
