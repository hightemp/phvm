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

// callCompiler activates PHVM_VC. PHVM_WINSDK may select a Windows SDK, whose
// tools VC++ 2015 looks for in an outdated location.
const callCompiler = "call \"%PHVM_VC%\" amd64 %PHVM_WINSDK% || exit /b 1\r\n" +
	"if defined PHVM_WINSDK set \"PATH=%ProgramFiles(x86)%\\Windows Kits\\10\\bin\\%PHVM_WINSDK%\\x64;%PATH%\"\r\n"

// windowsSDK pins the SDK where the newest installed one is not suitable.
func (p Plan) windowsSDK() string {
	switch {
	case p.VS < 16: // These compilers predate the newer headers.
		return "10.0.19041.0"
	case p.VS >= 18: // The vs18 libcurl imports volatileaccessu.lib.
		return "10.0.26100.0"
	}
	return ""
}

func (p Plan) compilerEnvironment(vc, dir string) []string {
	return []string{"PHVM_VC=" + vc, "PHVM_WINSDK=" + p.windowsSDK(), "VSCMD_START_DIR=" + dir,
		"__VSCMD_ARG_NO_LOGO=yes", "PHP_SDK_ARCH=x64", "PHP_SDK_OS_ARCH=x64", "PHP_SDK_VS=" + p.CRT()}
}

// findTools returns vcvarsall.bat of the selected compiler generation.
func (p Plan) findTools(ctx context.Context) (string, error) {
	base := os.Getenv("ProgramFiles(x86)")
	if !filepath.IsAbs(base) {
		return "", fmt.Errorf("cannot locate Program Files (x86)")
	}
	sdk := p.windowsSDK()
	if sdk == "" {
		sdk = "*"
	}
	headers, err := filepath.Glob(filepath.Join(base, "Windows Kits", "10", "Include", sdk, "um", "Windows.h"))
	if err != nil {
		return "", err
	}
	if len(headers) == 0 {
		return "", ErrMissingTools
	}
	if p.VS == 14 {
		// The VC++ 2015 component of newer installers keeps the old layout.
		vc := filepath.Join(base, "Microsoft Visual Studio 14.0", "VC")
		for _, file := range []string{filepath.Join(vc, "bin", "amd64", "cl.exe"), filepath.Join(vc, "vcvarsall.bat")} {
			if found, err := filepath.Glob(file); err != nil || len(found) == 0 {
				return "", ErrMissingTools
			}
		}
		return filepath.Join(vc, "vcvarsall.bat"), nil
	}
	where := filepath.Join(base, "Microsoft Visual Studio", "Installer", "vswhere.exe")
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
	if !filepath.IsAbs(path) || strings.ContainsAny(path, "\r\n%\"") {
		return "", ErrMissingTools
	}
	// Without this file vcvarsall.bat succeeds but leaves the compiler out of PATH.
	setup, err := filepath.Glob(filepath.Join(path, "Common7", "Tools", "vsdevcmd", "ext", "vcvars.bat"))
	if err != nil || len(setup) == 0 {
		return "", ErrMissingTools
	}
	return filepath.Join(path, "VC", "Auxiliary", "Build", "vcvarsall.bat"), nil
}

// components returns the Visual Studio major version able to install the
// compiler and the component identifiers to request.
func (p Plan) components() (int, []string) {
	major, compiler, sdk := p.VS, []string{"VC.Tools.x86.x64", "VC.ATL"}, "Windows10SDK.19041"
	switch {
	case p.VS == 14:
		major, compiler = 15, []string{"VC.140"}
	case p.VS >= 18:
		sdk = "Windows11SDK.26100"
	}
	return major, append(append([]string{"CoreBuildTools", "VC.CoreBuildTools"}, compiler...), sdk)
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
	dir, err := NewWorkDir()
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	if err := os.WriteFile(filepath.Join(dir, "check.c"), []byte("#include <windows.h>\nint main(void){return GetCurrentProcessId()==0;}\n"), 0600); err != nil {
		return "", err
	}
	script := "@echo off\r\n" + callCompiler + "where nmake || exit /b 1\r\ncl /nologo check.c /link kernel32.lib\r\n"
	if err := os.WriteFile(filepath.Join(dir, "probe.cmd"), []byte(script), 0600); err != nil {
		return "", err
	}
	cmd := process.CommandContext(ctx, systemTool("cmd.exe"), "/d", "/c", "probe.cmd")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), p.compilerEnvironment(vc, dir)...)
	// Visual Studio scripts expand TEMP without quotes.
	cmd.Env = append(cmd.Env, "TEMP="+dir, "TMP="+dir)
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
	major, components := p.components()
	channel := "release"
	if major >= 18 {
		channel = "stable"
	}
	url := fmt.Sprintf("https://aka.ms/vs/%d/%s/vs_buildtools.exe", major, channel)
	dir, err := os.MkdirTemp("", "phvm-vs-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if err := resources.RequireSpace(os.Getenv("SystemRoot"), "Visual Studio Build Tools", 6<<30, resources.FreeDiskSpace); err != nil {
		return err
	}
	log.Info("Installing the %s compiler and Windows SDK with Visual Studio %d Build Tools (administrator approval may be required)", p.CRT(), major)
	setup := filepath.Join(dir, "vs_buildtools.exe")
	if err := remote.NewDownloader(client, dir).DownloadToPath(ctx, url, setup); err != nil {
		return err
	}
	cmd := process.CommandContext(ctx, systemTool(`WindowsPowerShell\v1.0\powershell.exe`), "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", vsScript)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "PHVM_VS_MAJOR="+strconv.Itoa(major), "PHVM_VS_COMPONENTS="+strings.Join(components, " "), "PHVM_VS_SETUP="+setup)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("install Visual Studio %d Build Tools: %w: %s", major, err, redact.Text(strings.TrimSpace(string(out))))
	}
	return nil
}
