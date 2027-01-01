package doctor

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/hightemp/phvm/internal/core"
	"github.com/hightemp/phvm/internal/toolchain"
)

func fakeDoctorTools(t *testing.T, compilerOK bool) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX tool fixtures")
	}
	dir := t.TempDir()
	for _, name := range []string{"make", "autoconf", "bison", "re2c", "tar", "gpg", "curl"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\necho 'fixture 1.0'\n"), 0755); err != nil {
			t.Fatal(err)
		}
	}
	compiler := "#!/bin/sh\ncase \"$1\" in\n--version) echo 'fixture cc 1.0'; exit 0;;\n-print-prog-name=ld) echo '/home/linuxbrew/.linuxbrew/bin/ld'; exit 0;;\nesac\n"
	if compilerOK {
		compiler += "exit 0\n"
	} else {
		compiler += "echo 'incompatible Homebrew linker' >&2\nexit 1\n"
	}
	if err := os.WriteFile(filepath.Join(dir, "cc"), []byte(compiler), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pkg-config"), []byte("#!/bin/sh\ncase \"$1\" in\n--modversion) echo '100.0.0';;\n--variable=pcfiledir) echo '/usr/local/lib/pkgconfig';;\n--version) echo '1.0';;\n*) exit 0;;\nesac\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	for _, name := range []string{"CC", "CXX", "PKG_CONFIG", "CPPFLAGS", "CFLAGS", "LDFLAGS", "LIBS"} {
		t.Setenv(name, "")
	}
	return dir
}

func TestDoctorFailsForUnusableRequiredLibraries(t *testing.T) {
	fakeDoctorTools(t, false)
	// This test checks common-profile libraries independently of current selection.
	result, err := CheckFor(context.Background(), Options{PHPVersion: "8.3", Profile: "common"})
	if err != nil {
		t.Fatal(err)
	}
	if result.AllOK || result.Errors == 0 {
		t.Errorf("common profile accepted unusable libraries: %+v", result)
	}
	for _, name := range []string{"libcurl (lib)", "libxml-2.0 (lib)", "readline (lib)"} {
		for _, check := range result.Checks {
			if check.Name == name && !check.Required {
				t.Errorf("%s must be required in common profile", name)
			}
		}
	}
}

func TestDefaultVersionUsesCurrentInSelectedRoot(t *testing.T) {
	fakeDoctorTools(t, true)
	p := core.NewPaths(t.TempDir())
	if err := p.EnsureDirectories(); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(p.VersionBin("8.5.11"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p.VersionBin("8.5.11"), core.PHPBinary()), []byte("fixture"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := core.NewCurrentManager(p).Set("8.5.11"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PHVM_DIR", p.Root)
	if result, err := Check(); err != nil || result.PHPVersion != "8.5.11" {
		t.Fatalf("default Check ignored PHVM_DIR/current: %+v %v", result, err)
	}
	result, err := CheckFor(context.Background(), Options{Paths: p, Profile: "minimal"})
	if err != nil {
		t.Fatal(err)
	}
	if result.PHPVersion != "8.5.11" {
		t.Errorf("default version ignores current: %s", result.PHPVersion)
	}
	if err := core.NewCurrentManager(p).Clear(); err != nil {
		t.Fatal(err)
	}
	if result, err := CheckFor(context.Background(), Options{Paths: p, Profile: "minimal"}); err == nil || result != nil {
		t.Errorf("missing current replaced with baseline: %+v %v", result, err)
	}
	if result, err := Check(); err == nil || result != nil {
		t.Errorf("Check hid current error: %+v %v", result, err)
	}
}

func TestBzip2ProbeChecksLinking(t *testing.T) {
	fakeDoctorTools(t, false)
	if err := checkLibraryLink("bzip2"); err == nil || !strings.Contains(err.Error(), "incompatible Homebrew linker") {
		t.Errorf("bzip2 passed without a usable library/linker: %v", err)
	}
}

func TestPkgConfigOverrideIsUsed(t *testing.T) {
	dir := fakeDoctorTools(t, true)
	custom := filepath.Join(dir, "custom-pkg-config")
	if err := os.Rename(filepath.Join(dir, "pkg-config"), custom); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pkg-config"), []byte("#!/bin/sh\nexit 1\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PKG_CONFIG", custom)
	if result := checkPkgConfig("libcurl", true); !result.Found || result.Version != "100.0.0" {
		t.Errorf("custom PKG_CONFIG ignored: %+v", result)
	}
}

func TestUnusableLibraryDoesNotSuggestReinstall(t *testing.T) {
	result := &DoctorResult{AllOK: false, Errors: 1, Checks: []CheckResult{{Name: "libcurl (lib)", Required: true, Path: "/usr/local/lib/pkgconfig/libcurl.pc", Problem: "incompatible Homebrew linker"}}}
	if hint := GetInstallCommand(result); hint != "" {
		t.Errorf("unusable metadata was mistaken for missing package: %s", hint)
	}
	report := FormatResults(result)
	if strings.Contains(report, "To install missing packages") || !strings.Contains(report, "PATH") {
		t.Errorf("report must explain toolchain selection instead of reinstalling packages: %s", report)
	}
}

func TestMinimalRequiresWorkingCompiler(t *testing.T) {
	fakeDoctorTools(t, false)
	result, err := CheckFor(context.Background(), Options{PHPVersion: "8.5.11", Profile: "minimal", Paths: nil})
	if err != nil {
		t.Fatal(err)
	}
	if result.AllOK {
		t.Error("minimal profile accepted a compiler that cannot link any program")
	}
}

func TestExplicitLibraryFlagsOverrideStaleMetadata(t *testing.T) {
	dir := fakeDoctorTools(t, true)
	if err := os.WriteFile(filepath.Join(dir, "pkg-config"), []byte("#!/bin/sh\ncase \"$1\" in\n--modversion) echo 7.10.0;;\n--variable=pcfiledir) echo /fixture/stale;;\n*) exit 0;;\nesac\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CURL_CFLAGS", "-I/fixture/explicit/include")
	t.Setenv("CURL_LIBS", "-L/fixture/explicit/lib -lcurl")
	probe := probeFor("libcurl")
	probe.minVersion = "7.61.0"
	if result := checkLibrary(context.Background(), toolchain.Current(), probe, true); !result.Found {
		t.Errorf("explicit configure flags were ignored: %+v", result)
	}
}

func TestPrivateLibrariesAreDeferredUntilBuilt(t *testing.T) {
	fakeDoctorTools(t, true)
	result, err := CheckFor(context.Background(), Options{PHPVersion: "7.4.33", Profile: "common", Paths: core.NewPaths(t.TempDir())})
	if err != nil {
		t.Fatal(err)
	}
	if !result.AllOK || result.Deferred != 2 {
		t.Fatalf("private dependencies must be planned, not reported missing/usable: %+v", result)
	}
	report := FormatResults(result)
	if !strings.Contains(report, "DEFERRED") || strings.Contains(report, "All required build checks passed!") || GetInstallCommand(result) != "" {
		t.Errorf("misleading private dependency report: %s", report)
	}
}

func TestCheckForHonorsCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := CheckFor(ctx, Options{PHPVersion: "8.5.11", Profile: "minimal", Paths: core.NewPaths(t.TempDir())}); err != context.Canceled {
		t.Errorf("cancellation ignored: %v", err)
	}
}

func checkNames(result *DoctorResult) string {
	var names []string
	for _, check := range result.Checks {
		names = append(names, check.Name)
	}
	return strings.Join(names, "\n")
}

func TestRequirementsFollowBranchAndPrivateCurl(t *testing.T) {
	fakeDoctorTools(t, true)
	p := core.NewPaths(t.TempDir())
	for _, tt := range []struct {
		version, flag, library string
		want                   bool
	}{
		{"7.3.33", "--enable-zip", "libzip (lib)", true}, {"7.2.34", "--enable-zip", "libzip (lib)", false},
		{"8.0.30", "--with-curl", "zlib (lib)", true}, {"8.1.34", "--with-curl", "zlib (lib)", false},
	} {
		result, err := CheckFor(context.Background(), Options{PHPVersion: tt.version, Profile: "minimal", CustomFlags: []string{tt.flag}, Paths: p})
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(checkNames(result), tt.library); got != tt.want {
			t.Errorf("PHP %s %s: %s required=%v", tt.version, tt.flag, tt.library, got)
		}
	}
}

func TestUncheckedOptionsAreReported(t *testing.T) {
	fakeDoctorTools(t, true)
	result, err := CheckFor(context.Background(), Options{PHPVersion: "8.4.1", Profile: "minimal", CustomFlags: []string{"--with-ldap", "--with-ffi", "--without-tidy"}, Paths: core.NewPaths(t.TempDir())})
	if err != nil {
		t.Fatal(err)
	}
	report := FormatResults(result)
	if !result.AllOK || result.Unverified != 2 || !strings.Contains(report, "ldap (option) - NOT CHECKED") || strings.Contains(report, "tidy") || strings.Contains(report, "All required build checks passed") {
		t.Errorf("unverified=%d\n%s", result.Unverified, report)
	}
}

func TestInstalledSDKIsChecked(t *testing.T) {
	fakeDoctorTools(t, true)
	p := core.NewPaths(t.TempDir())
	const version = "8.3.30"
	include := filepath.Join(p.VersionDir(version), "include", "php")
	write := func(path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0755); err != nil {
			t.Fatal(err)
		}
	}
	phpize, config, header := filepath.Join(p.VersionBin(version), "phpize"), filepath.Join(p.VersionBin(version), "php-config"), filepath.Join(include, "Zend", "zend_modules.h")
	good := map[string]string{
		filepath.Join(p.VersionBin(version), core.PHPBinary()): "fixture", phpize: "#!/bin/sh\n", header: "", filepath.Join(include, "main", "php.h"): "",
		config: "#!/bin/sh\ncase $1 in --version) echo " + version + ";; *) echo " + include + ";; esac\n",
	}
	check := func(php string, installed bool) *DoctorResult {
		t.Helper()
		result, err := CheckFor(context.Background(), Options{PHPVersion: php, Profile: "minimal", Paths: p, CheckInstalled: installed})
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	for _, tt := range []struct {
		name, want string
		damage     func() error
	}{
		{"working", "", func() error { return nil }},
		{"no phpize", "phpize", func() error { return os.Remove(phpize) }},
		{"phpize is not executable", "phpize", func() error { return os.Chmod(phpize, 0600) }},
		{"phpize fails", "phpize", func() error { return os.WriteFile(phpize, []byte("#!/bin/sh\nexit 3\n"), 0755) }},
		{"other version", "reports PHP 8.3.1", func() error { return os.WriteFile(config, []byte("#!/bin/sh\necho 8.3.1\n"), 0755) }},
		{"no header", "zend_modules.h", func() error { return os.Remove(header) }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for path, content := range good {
				write(path, content)
				if err := os.Chmod(path, 0755); err != nil {
					t.Fatal(err)
				}
			}
			if err := tt.damage(); err != nil {
				t.Fatal(err)
			}
			result := check(version, true)
			if result.AllOK != (tt.want == "") || !strings.Contains(FormatResults(result), tt.want) || !strings.Contains(checkNames(result), "extension SDK") {
				t.Errorf("ok=%v\n%s", result.AllOK, FormatResults(result))
			}
			// Installation with --force must be able to repair this version.
			if !check(version, false).AllOK {
				t.Error("damaged SDK blocks a rebuild")
			}
		})
	}
	for _, php := range []string{"8.3", "8.4.1"} {
		if strings.Contains(checkNames(check(php, true)), "extension SDK") {
			t.Errorf("SDK of PHP %s is not installed but was checked", php)
		}
	}
}
