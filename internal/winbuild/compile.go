package winbuild

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/hightemp/phvm/internal/fsutil"
	"github.com/hightemp/phvm/internal/log"
	"github.com/hightemp/phvm/internal/process"
)

// The PHP SDK itself expands unquoted paths in its batch files. Keep those
// scripts in a private, simple path, independent of the installation prefix.
var safeWork = regexp.MustCompile(`^[A-Za-z]:[a-zA-Z0-9._~\\-]+$`)

// BuildFlags returns exactly the arguments passed to Windows configure.js.
func (p Plan) BuildFlags(final string, jobs int) ([]string, error) {
	if strings.ContainsAny(final, "\r\n\x00\"%!$&|<>^=") {
		return nil, fmt.Errorf("unsupported character in Windows PHP installation path")
	}
	return append([]string{"--with-prefix=" + final, "--with-config-file-scan-dir=" + filepath.Join(final, "etc", "conf.d"), "--with-mp=" + strconv.Itoa(jobs)}, p.Flags...), nil
}

// Compile configures and builds a fresh PHP source tree. final is the published
// installation path, already present in flags.
func (p Plan) Compile(ctx context.Context, source, final string, flags []string, output io.Writer) error {
	if err := os.MkdirAll(filepath.Join(filepath.Dir(source), "deps"), 0700); err != nil {
		return err
	}
	if err := configureIni(source); err != nil {
		return err
	}
	if err := checkOptions(source, flags); err != nil {
		return err
	}
	if p.Series == "7.0" {
		if err := linkCurlDependencies(source); err != nil {
			return err
		}
	}
	vc, err := p.findTools(ctx)
	if err != nil {
		return err
	}
	// cmd.exe, cscript and nmake read files in legacy code pages. Configure
	// other paths with a placeholder and put UTF-8 bytes in the C header.
	args := flags
	if !ascii(final) {
		args = make([]string, len(flags))
		for n, flag := range flags {
			args[n] = strings.ReplaceAll(flag, final, placeholderPrefix)
		}
	}
	log.Info("Compiling PHP from source with MSVC (%s x64 NTS) and %s", p.CRT(), SDKVersion)
	configured, err := p.configure(ctx, vc, source, "call buildconf.bat || exit /b 1\r\n", args, output)
	if err != nil {
		return err
	}
	if err := checkConfigured(source, configured, flags); err != nil {
		return fmt.Errorf("configure: %w", err)
	}
	if !ascii(final) {
		if err := embedPrefix(source, final); err != nil {
			return err
		}
	}
	return p.run(ctx, vc, source, "nmake /NOLOGO || exit /b 3\r\nnmake /NOLOGO build-devel || exit /b 4\r\n", output)
}

// configure runs configure.js and returns its complete output.
func (p Plan) configure(ctx context.Context, vc, source, prepare string, flags []string, output io.Writer) ([]byte, error) {
	var task strings.Builder
	task.WriteString(prepare)
	task.WriteString("cscript.exe /nologo /e:jscript configure.js")
	for _, flag := range flags {
		if strings.ContainsAny(flag, "\r\n\x00\"%!&|<>^") {
			return nil, fmt.Errorf("unsupported Windows configure argument")
		}
		task.WriteString(" \"" + flag + "\"")
	}
	// Some php-src releases warn and exit 0 for an unknown switch.
	task.WriteString(" >phvm-configure.log 2>&1\r\nif errorlevel 1 (type phvm-configure.log & exit /b 2)\r\n")
	task.WriteString("type phvm-configure.log\r\nfindstr /c:\"invalid, and therefore ignored\" phvm-configure.log >nul && exit /b 2\r\nexit /b 0\r\n")
	if err := p.run(ctx, vc, source, task.String(), output); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(source)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.ReadFile("phvm-configure.log")
}

// run executes a batch task with the selected compiler and the PHP SDK, which
// is unpacked next to dir.
func (p Plan) run(ctx context.Context, vc, dir, task string, output io.Writer) error {
	if !safeWork.MatchString(dir) {
		return fmt.Errorf("PHP SDK requires a simple build path, got %q", dir)
	}
	tmp := filepath.Join(filepath.Dir(dir), "tmp")
	if err := os.MkdirAll(tmp, 0700); err != nil {
		return err
	}
	script := "@echo off\r\nsetlocal DisableDelayedExpansion\r\n" + callCompiler +
		"call ..\\sdk\\bin\\phpsdk_setvars.bat\r\n" + task
	if err := os.WriteFile(filepath.Join(dir, "phvm-task.bat"), []byte(script), 0600); err != nil {
		return err
	}
	cmd := process.CommandContext(ctx, systemTool("cmd.exe"), "/d", "/c", "phvm-task.bat")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), p.compilerEnvironment(vc, dir)...)
	cmd.Env = append(cmd.Env, "TEMP="+tmp, "TMP="+tmp)
	cmd.Stdout, cmd.Stderr = output, output
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("run Windows SDK configure/nmake: %w", err)
	}
	return nil
}

// PHP 7.0 predates the published static libcurl. Link the same libraries that
// PHP 7.1 checks for libcurl newer than 7.59.
func linkCurlDependencies(source string) error {
	root, err := os.OpenRoot(source)
	if err != nil {
		return err
	}
	defer root.Close()
	file := filepath.Join("ext", "curl", "config.w32")
	data, err := root.ReadFile(file)
	if err != nil {
		return err
	}
	marker := []byte(`CHECK_LIB("winmm.lib", "curl", PHP_CURL)`)
	if bytes.Count(data, marker) != 1 {
		return fmt.Errorf("unrecognized PHP 7.0 curl configuration")
	}
	patched := slices.Clone(marker)
	for _, lib := range []string{"normaliz.lib", "libssh2.lib", "nghttp2.lib"} {
		patched = append(patched, []byte(` && CHECK_LIB("`+lib+`", "curl", PHP_CURL)`)...)
	}
	return fsutil.AtomicWriteRoot(root, file, bytes.Replace(data, marker, patched, 1), 0600)
}

// Windows PHP ignores PHP_CONFIG_FILE_PATH. Add the version's etc directory
// after explicit PHPRC/-c overrides, before system-wide registry defaults.
func configureIni(source string) error {
	root, err := os.OpenRoot(source)
	if err != nil {
		return err
	}
	defer root.Close()
	file := filepath.Join("main", "php_ini.c")
	data, err := root.ReadFile(file)
	if err != nil {
		return err
	}
	marker := []byte("/* Add registry location */")
	if bytes.Count(data, marker) != 1 {
		return fmt.Errorf("unrecognized Windows php.ini search path in main/php_ini.c")
	}
	// Older php-src branches don't provide the append_ini_path helper.
	patch := []byte(`if (*php_ini_search_path) {
			strlcat(php_ini_search_path, ";", search_path_size);
		}
		strlcat(php_ini_search_path, PHP_PREFIX "\\etc", search_path_size);
		`)
	return fsutil.AtomicWriteRoot(root, file, bytes.Replace(data, marker, append(patch, marker...), 1), 0600)
}

// Stage places only runtime files and the SDK produced by nmake in the
// transaction. Upstream's install target would modify the system registry.
func Stage(source, candidate string) error {
	out := filepath.Join(source, "x64", "Release")
	bin := filepath.Join(candidate, "bin")
	ext := filepath.Join(candidate, "ext")
	for _, dir := range []string{bin, ext} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return err
		}
	}
	entries, err := os.ReadDir(out)
	if err != nil {
		return err
	}
	var sdkDir string
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() && strings.Contains(name, "-devel-") && strings.HasPrefix(name, "php-") {
			if sdkDir != "" {
				return fmt.Errorf("multiple Windows development kits in build output")
			}
			sdkDir = filepath.Join(out, name)
			continue
		}
		// The debugger and CGI are built only on request.
		if name != "php.exe" && name != "php-cgi.exe" && name != "phpdbg.exe" && !strings.HasSuffix(name, ".dll") {
			continue
		}
		dir := bin
		if strings.HasPrefix(name, "php_") {
			dir = ext
			if err := moduleIni(candidate, name); err != nil {
				return err
			}
		}
		if err := fsutil.AtomicCopyFile(filepath.Join(out, name), filepath.Join(dir, name), 0755); err != nil {
			return err
		}
	}
	if sdkDir == "" {
		return fmt.Errorf("nmake build-devel did not create an SDK")
	}
	if err := fsutil.CopyDir(sdkDir, filepath.Join(candidate, "SDK")); err != nil {
		return err
	}
	depBin := filepath.Join(filepath.Dir(source), "deps", "bin")
	libs, err := os.ReadDir(depBin)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	for _, entry := range libs {
		name := entry.Name()
		if !strings.HasSuffix(strings.ToLower(name), ".dll") {
			continue
		}
		target := filepath.Join(bin, name)
		if fsutil.Exists(target) {
			continue
		}
		if err := fsutil.AtomicCopyFile(filepath.Join(depBin, name), target, 0755); err != nil {
			return err
		}
	}
	return nil
}

// Windows may build shared modules even when requested without "=shared".
// Write one directive per DLL so ini and ext can manage them individually.
func moduleIni(candidate, dll string) error {
	module := strings.TrimSuffix(strings.TrimPrefix(dll, "php_"), ".dll")
	if err := fsutil.ValidateName(module); err != nil {
		return err
	}
	key, priority := "extension", "20"
	switch module {
	case "opcache":
		key, priority = "zend_extension", "00"
	case "openssl", "pdo", "mbstring", "mysqlnd":
		priority = "10"
	}
	dir := filepath.Join(candidate, "etc", "conf.d")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	return fsutil.AtomicWriteFile(filepath.Join(dir, priority+"-"+module+".ini"), []byte(key+"="+dll+"\r\n"), 0644)
}
