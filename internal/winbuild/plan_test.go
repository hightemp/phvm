package winbuild

import (
	"archive/zip"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hightemp/phvm/internal/remote"
)

func TestWindowsProfiles(t *testing.T) {
	for series, vs := range map[string]int{"7.0": 14, "7.1": 14, "7.2": 15, "7.3": 15, "7.4": 15, "8.0": 16, "8.1": 16, "8.2": 16, "8.3": 16, "8.4": 17, "8.5": 17, "8.6": 18} {
		t.Run(series, func(t *testing.T) {
			for _, profile := range []string{"minimal", "common", "full"} {
				p, err := NewPlan(series+".1", profile, nil, nil)
				if err != nil {
					t.Fatal(err)
				}
				if p.VS != vs || !slices.Contains(p.Flags, "--enable-cli") || !slices.Contains(p.Flags, "--disable-zts") || slices.Contains(p.Flags, "--enable-pcntl") {
					t.Fatalf("invalid platform flags: %v", p.Flags)
				}
				if profile == "minimal" && len(p.libs) != 0 {
					t.Fatal("unexpected dependencies for a minimal build")
				}
				seen := map[string]bool{}
				for _, a := range append([]archive{sdk}, p.libs...) {
					if _, err := remote.NormalizeSHA256(a.SHA256); err != nil || !strings.HasPrefix(a.URL, "https://") || seen[a.Name] {
						t.Fatalf("invalid pin: %+v", a)
					}
					seen[a.Name] = true
				}
				for lib, required := range map[string]bool{"ICU": profile == "full", "openssl": profile != "minimal", "libffi": false, "libcurl": profile != "minimal", "libzip": profile == "full" && vs > 14} {
					if slices.ContainsFunc(p.libs, func(a archive) bool { return strings.HasPrefix(a.Name, lib+"-") }) != required {
						t.Errorf("%s: wrong dependency selection for %s", profile, lib)
					}
				}
			}
		})
	}
}

func TestWindowsKeepsUpstreamDefaults(t *testing.T) {
	const pcre, security, file, jit, compat = "--with-pcre-jit", "--enable-security-flags", "--enable-opcache-file", "--enable-opcache-jit", "--enable-vs-link-compat"
	for _, tt := range []struct {
		version, profile string
		custom, want     []string
	}{
		{"7.0.0", "minimal", nil, []string{security}},
		{"7.0.33", "common", nil, []string{pcre, security, file}},
		{"7.4.33", "common", nil, []string{pcre, security}},
		{"8.0.30", "common", nil, []string{pcre, security, jit}},
		{"8.4.29", "common", nil, []string{pcre, security, jit, compat}},
		{"8.4.29", "minimal", nil, []string{pcre, security, compat}},
		{"8.4.29", "common", []string{"--disable-opcache"}, []string{pcre, security, compat}},
		{"8.4.29", "common", []string{"--disable-opcache-jit", "--without-pcre-jit"}, []string{security, compat}},
		{"8.6.1", "minimal", nil, []string{pcre, security, jit, compat}},
	} {
		p, err := NewPlan(tt.version, tt.profile, nil, tt.custom)
		if err != nil {
			t.Fatal(err)
		}
		for _, flag := range []string{pcre, security, file, jit, compat} {
			if slices.Contains(p.Flags, flag) != slices.Contains(tt.want, flag) {
				t.Errorf("PHP %s %s %v: wrong %s in %v", tt.version, tt.profile, tt.custom, flag, p.Flags)
			}
		}
	}
}

func TestWindowsOverrides(t *testing.T) {
	p, err := NewPlan("8.4", "common", []string{"--enable-gd", "--with-zip"}, []string{"--disable-gd", "--without-zlib"})
	if err != nil {
		t.Fatal(err)
	}
	flags, err := p.BuildFlags(filepath.Join(t.TempDir(), "with spaces"), 2)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"--with-mp=2", "--without-gd", "--enable-zip", "--disable-zlib"} {
		if !slices.Contains(flags, want) {
			t.Errorf("missing %s: %v", want, flags)
		}
	}
	for _, bad := range []string{"--with-gd", "--enable-zlib"} {
		if slices.Contains(flags, bad) {
			t.Errorf("overridden option %q remains", bad)
		}
	}
	if _, err := p.BuildFlags("C:\\bad%Path%", 2); err == nil {
		t.Fatal("accepted shell expansion in prefix")
	}
	for _, bad := range []string{"--with-prefix=elsewhere", "--with-mp=4", "--enable-object-out-dir=other", "--disable-cli", "--enable-zts", "--enable-pcntl", "--with-openssl=foo&echo", "CFLAGS=raw", "--with-curl=%PATH%"} {
		if _, err := NewPlan("8.4", "minimal", nil, []string{bad}); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if _, err := NewPlan("5.6", "minimal", nil, nil); err == nil {
		t.Fatal("unsupported branch accepted")
	}
}

func TestWindowsDependencyZIP(t *testing.T) {
	for _, name := range []string{"sdk/bin/tool.exe", "sdk/../outside", "foreign/tool", "sdk/C:/file", "sdk/dir\\outside", "sdk/link"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "fixture.zip")
			f, err := os.Create(path)
			if err != nil {
				t.Fatal(err)
			}
			z := zip.NewWriter(f)
			entry := &zip.FileHeader{Name: name}
			if name == "sdk/link" {
				entry.SetMode(os.ModeSymlink | 0777)
			}
			writer, err := z.CreateHeader(entry)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = writer.Write([]byte("payload")); err != nil {
				t.Fatal(err)
			}
			if err := errors.Join(z.Close(), f.Close()); err != nil {
				t.Fatal(err)
			}
			dest := filepath.Join(dir, "sdk")
			err = extractZip(t.Context(), path, dest, "sdk/")
			if name == "sdk/bin/tool.exe" {
				if err != nil {
					t.Fatal(err)
				}
				if data, err := os.ReadFile(filepath.Join(dest, "bin", "tool.exe")); err != nil || string(data) != "payload" {
					t.Fatalf("payload: %q, %v", data, err)
				}
				ctx, cancel := context.WithCancel(t.Context())
				cancel()
				if !errors.Is(extractZip(ctx, path, dest, "sdk/"), context.Canceled) {
					t.Error("cancellation lost")
				}
			} else if err == nil {
				t.Error("unsafe archive accepted")
			}
		})
	}
}

func TestWindowsStage(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "php-8.4.29")
	candidate := filepath.Join(root, "candidate")
	out := filepath.Join(src, "x64", "Release")
	for _, name := range []string{"php.exe", "php8.dll", "php_opcache.dll", "php_openssl.dll", "php-8.4.29-devel-vs17-x64/phpize.bat", "php.pdb"} {
		path := filepath.Join(out, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := Stage(src, candidate); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"bin/php.exe": "php.exe", "bin/php8.dll": "php8.dll", "ext/php_opcache.dll": "php_opcache.dll", "SDK/phpize.bat": "php-8.4.29-devel-vs17-x64/phpize.bat", "etc/conf.d/00-opcache.ini": "zend_extension=php_opcache.dll", "etc/conf.d/10-openssl.ini": "extension=php_openssl.dll"} {
		data, err := os.ReadFile(filepath.Join(candidate, name))
		if err != nil || strings.TrimSpace(string(data)) != want {
			t.Errorf("%s: %q %v", name, data, err)
		}
	}
	if _, err := os.Stat(filepath.Join(candidate, "bin", "php.pdb")); !os.IsNotExist(err) {
		t.Error("unexpected debug output staged")
	}
}

func TestManagedIniSearch(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "main"), 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "main", "php_ini.c")
	for _, tt := range []struct {
		source string
		valid  bool
	}{
		{"/* Add registry location */", true},
		{"unknown source", false},
		{"/* Add registry location */\n/* Add registry location */", false},
	} {
		if err := os.WriteFile(path, []byte(tt.source), 0600); err != nil {
			t.Fatal(err)
		}
		err := configureIni(root)
		if (err == nil) != tt.valid {
			t.Fatalf("%q: %v", tt.source, err)
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if tt.valid && (!strings.Contains(string(data), `PHP_PREFIX "\\etc"`) || !strings.Contains(string(data), "search_path_size")) {
			t.Errorf("missing ini directory: %s", data)
		}
		if !tt.valid && string(data) != tt.source {
			t.Error("unexpected php-src layout modified")
		}
	}
}

func TestBuildToolsComponents(t *testing.T) {
	for series, want := range map[string]struct {
		major     int
		component string
	}{"7.0": {15, "VC.140"}, "7.4": {15, "VC.Tools.x86.x64"}, "8.0": {16, "Windows10SDK.19041"}, "8.4": {17, "VC.ATL"}, "8.6": {18, "Windows11SDK.26100"}} {
		p, err := NewPlan(series, "minimal", nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		major, components := p.components()
		if major != want.major || !slices.Contains(components, want.component) || !slices.Contains(components, "CoreBuildTools") {
			t.Errorf("%s: %d %v", series, major, components)
		}
	}
}
