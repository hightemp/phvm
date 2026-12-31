package winbuild

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeSource(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, data := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestRequestedFeaturesMustBeConfigured(t *testing.T) {
	root := writeSource(t, map[string]string{
		"ext/ffi/config.w32":       `ARG_WITH("ffi", "ffi support", "no");`,
		"ext/pdo_mysql/config.w32": `ARG_WITH('pdo-mysql', 'MySQL', 'no');`,
		"ext/gd/config.w32":        `ARG_WITH("gd", "gd", "no"); ARG_WITH("libwebp", "webp", "yes");`,
		"win32/build/config.w32":   `ARG_ENABLE("zts", "threads", "yes");`,
	})
	table := "| Extension | Mode   |\n| pdo_mysql | static |\n| gd        | shared |\n"
	for _, tt := range []struct {
		name, output string
		flags        []string
		missing      string
	}{
		{"enabled", table, []string{"--with-pdo-mysql", "--with-gd", "--with-libwebp"}, ""},
		{"disabled on request", table, []string{"--without-ffi", "--with-gd"}, ""},
		{"library missing", table + "WARNING: ffi not enabled, headers or libraries not found\n", []string{"--with-ffi", "--with-gd"}, "ffi"},
		{"codec missing", table + "WARNING: libwebp not enabled; libraries and headers not found\n", []string{"--with-gd", "--with-libwebp"}, "libwebp"},
		{"password hash missing", table + "WARNING: Argon2 not enabled; libraries and headers not found\n", []string{"--with-password-argon2"}, "password-argon2"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := checkConfigured(root, []byte(strings.ReplaceAll(tt.output, "\n", "\r\n")), tt.flags)
			if tt.missing == "" && err != nil {
				t.Fatal(err)
			}
			if tt.missing != "" && (err == nil || !strings.Contains(err.Error(), "not enabled: "+tt.missing+";")) {
				t.Fatalf("missing feature accepted: %v", err)
			}
		})
	}
	if err := checkOptions(root, []string{"--disable-all", "--with-gd", "--disable-zts"}); err != nil {
		t.Error(err)
	}
	for _, unknown := range []string{"--with-sodium", "--enable-gd"} {
		if checkOptions(root, []string{unknown}) == nil {
			t.Errorf("unknown option %s accepted", unknown)
		}
	}
}

func TestEmbedNonASCIIPrefix(t *testing.T) {
	for name, manifest := range map[string]string{
		"old":     `<assembly></assembly>`,
		"current": `<assembly><application><windowsSettings></windowsSettings></application></assembly>`,
	} {
		t.Run(name, func(t *testing.T) {
			root := writeSource(t, map[string]string{
				"main/config.w32.h":            `#define PHP_PREFIX "C:\\phvm-prefix"` + "\n" + `#define PHP_EXTENSION_DIR "C:\\phvm-prefix\\ext"`,
				"win32/build/default.manifest": manifest,
			})
			if err := embedPrefix(root, `C:\Имя`); err != nil {
				t.Fatal(err)
			}
			header, err := os.ReadFile(filepath.Join(root, "main", "config.w32.h"))
			if err != nil {
				t.Fatal(err)
			}
			if want := `"C:\\\320\230\320\274\321\217\\ext"`; !strings.Contains(string(header), want) || strings.Contains(string(header), "phvm-prefix") {
				t.Errorf("header: %s", header)
			}
			updated, err := os.ReadFile(filepath.Join(root, "win32", "build", "default.manifest"))
			if err != nil {
				t.Fatal(err)
			}
			if strings.Count(string(updated), "UTF-8</activeCodePage>") != 1 || strings.Count(string(updated), "<windowsSettings") != 1 {
				t.Errorf("manifest: %s", updated)
			}
		})
	}
}

func TestInstalledPlanRestoresLibraries(t *testing.T) {
	built, err := NewPlan("8.4", "common", nil, []string{"--with-tidy"})
	if err != nil {
		t.Fatal(err)
	}
	flags, err := built.BuildFlags(`C:\php`, 2)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := InstalledPlan("8.4.29", flags)
	if err != nil {
		t.Fatal(err)
	}
	if restored.VS != built.VS || restored.DependencyCount() != built.DependencyCount() {
		t.Errorf("restored vs%d with %d libraries, want vs%d with %d", restored.VS, restored.DependencyCount(), built.VS, built.DependencyCount())
	}
}

// PHVM_PHP_SOURCES may point to extracted php-X.Y.Z trees of real releases.
func TestProfilesMatchPHPSources(t *testing.T) {
	sources := os.Getenv("PHVM_PHP_SOURCES")
	if sources == "" {
		t.Skip("set PHVM_PHP_SOURCES to check real php-src trees")
	}
	trees, err := filepath.Glob(filepath.Join(sources, "php-*"))
	if err != nil || len(trees) == 0 {
		t.Fatalf("no sources: %v", err)
	}
	for _, tree := range trees {
		version := strings.TrimPrefix(filepath.Base(tree), "php-")
		for _, profile := range []string{"minimal", "common", "full"} {
			plan, err := NewPlan(version, profile, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			if err := checkOptions(tree, plan.Flags); err != nil {
				t.Errorf("%s %s: %v", version, profile, err)
			}
		}
	}
}

func TestLinkCurlDependencies(t *testing.T) {
	root := writeSource(t, map[string]string{"ext/curl/config.w32": `&& CHECK_LIB("winmm.lib", "curl", PHP_CURL) && more`})
	if err := linkCurlDependencies(root); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, "ext", "curl", "config.w32"))
	if err != nil || !strings.Contains(string(data), `PHP_CURL) && CHECK_LIB("libssh2.lib", "curl", PHP_CURL)`) {
		t.Errorf("%s %v", data, err)
	}
	if linkCurlDependencies(writeSource(t, map[string]string{"ext/curl/config.w32": "changed"})) == nil {
		t.Error("unknown layout accepted")
	}
}
