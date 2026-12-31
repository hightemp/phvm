package winbuild

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/hightemp/phvm/internal/log"
	"github.com/hightemp/phvm/internal/process"
	"github.com/hightemp/phvm/internal/redact"
	"github.com/hightemp/phvm/internal/remote"
	"github.com/hightemp/phvm/internal/resources"
)

//go:embed visualstudio.ps1
var vsScript string

func systemTool(name string) string {
	return filepath.Join(os.Getenv("SystemRoot"), "System32", name)
}

// ErrMissingTools means the requested MSVC channel or SDK needs installation.
var ErrMissingTools = errors.New("missing MSVC x64 tools, ATL or Windows SDK")

func (p Plan) findTools(ctx context.Context) (string, error) {
	base := os.Getenv("ProgramFiles(x86)")
	if !filepath.IsAbs(base) {
		return "", fmt.Errorf("cannot locate Program Files (x86)")
	}
	where := filepath.Join(base, "Microsoft Visual Studio", "Installer", "vswhere.exe")
	headers, err := filepath.Glob(filepath.Join(base, "Windows Kits", "10", "Include", "*", "um", "Windows.h"))
	if err != nil {
		return "", err
	}
	if len(headers) == 0 {
		return "", ErrMissingTools
	}
	versions := fmt.Sprintf("[%d,%d)", p.VS, p.VS+1)
	cmd := process.CommandContext(ctx, where, "-utf8", "-products", "*", "-version", versions, "-latest", "-requires", "Microsoft.VisualStudio.Component.VC.Tools.x86.x64", "Microsoft.VisualStudio.Component.VC.ATL", "-property", "installationPath")
	data, err := cmd.Output()
	if errors.Is(err, os.ErrNotExist) {
		return "", ErrMissingTools
	}
	if err != nil {
		return "", fmt.Errorf("run vswhere: %w", err)
	}
	path := strings.TrimSpace(string(data))
	vc := filepath.Join(path, "VC", "Auxiliary", "Build", "vcvars64.bat")
	if !filepath.IsAbs(path) || strings.ContainsAny(path, "\r\n%\"") {
		return "", ErrMissingTools
	}
	return vc, nil
}

// Probe verifies the selected MSVC and Windows SDK by compiling and linking
// a tiny program. It neither runs the result nor changes system packages.
func (p Plan) Probe(ctx context.Context) (string, error) {
	if runtime.GOARCH != "amd64" {
		return "", fmt.Errorf("use the windows/amd64 build of phvm for native x64 builds")
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Minute)
	defer cancel()
	vc, err := p.findTools(ctx)
	if err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp("", "phvm-check-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	if err := os.WriteFile(filepath.Join(dir, "check.c"), []byte("#include <windows.h>\nint main(void){return GetCurrentProcessId()==0;}\n"), 0600); err != nil {
		return "", err
	}
	script := "@echo off\r\ncall \"%PHVM_VC%\" || exit /b 1\r\nwhere nmake || exit /b 1\r\ncl /nologo check.c /link kernel32.lib\r\n"
	if err := os.WriteFile(filepath.Join(dir, "probe.cmd"), []byte(script), 0600); err != nil {
		return "", err
	}
	cmd := process.CommandContext(ctx, systemTool("cmd.exe"), "/d", "/c", "probe.cmd")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "PHVM_VC="+vc)
	if out, err := cmd.CombinedOutput(); err != nil {
		if ctx.Err() != nil {
			return vc, fmt.Errorf("MSVC link check: %w", ctx.Err())
		}
		return vc, fmt.Errorf("MSVC link check: %w: %s", err, redact.Text(string(out)))
	}
	return vc, nil
}

// InstallTools invokes only the Microsoft-signed bootstrapper for the
// selected major version. The caller must explicitly request installation.
func (p Plan) InstallTools(ctx context.Context, client *remote.Client) error {
	if runtime.GOARCH != "amd64" {
		return fmt.Errorf("native Windows PHP builds require x64 phvm")
	}
	channel := "release"
	if p.VS >= 18 {
		channel = "stable"
	}
	url := fmt.Sprintf("https://aka.ms/vs/%d/%s/vs_buildtools.exe", p.VS, channel)
	dir, err := os.MkdirTemp("", "phvm-vs-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if err := resources.RequireSpace(os.Getenv("SystemRoot"), "Visual Studio Build Tools", 6<<30, resources.FreeDiskSpace); err != nil {
		return err
	}
	log.Info("Installing Visual Studio %d C++ Build Tools, ATL and Windows SDK (administrator approval may be required)", p.VS)
	setup := filepath.Join(dir, "vs_buildtools.exe")
	if err := remote.NewDownloader(client, dir).DownloadToPath(ctx, url, setup); err != nil {
		return err
	}
	cmd := process.CommandContext(ctx, systemTool(`WindowsPowerShell\v1.0\powershell.exe`), "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", vsScript)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "PHVM_VS_MAJOR="+strconv.Itoa(p.VS), "PHVM_VS_SETUP="+setup)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("install Visual Studio %d: %w: %s", p.VS, err, redact.Text(strings.TrimSpace(string(out))))
	}
	return nil
}
