package build

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/hightemp/phvm/internal/toolchain"
)

func TestLegacyICUFlagsFollowLibraryVersion(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX pkg-config fixture")
	}
	tool := filepath.Join(t.TempDir(), "pkg-config")
	for version, want := range map[string][]string{"60.2": nil, "72.1": {"CPPFLAGS"}, "76.1": {"CPPFLAGS", "CXXFLAGS", "ICU_CXXFLAGS"}} {
		if err := os.WriteFile(tool, []byte("#!/bin/sh\necho "+version+"\n"), 0755); err != nil {
			t.Fatal(err)
		}
		env := toolchain.Current("PKG_CONFIG="+tool, "CPPFLAGS=-I/mine", "CXXFLAGS=-O1", "ICU_CXXFLAGS=")
		got := legacyICU(env, []string{"--enable-intl"})
		if len(got) != len(want) {
			t.Fatalf("ICU %s: %v", version, got)
		}
		for n, item := range got {
			if !strings.HasPrefix(item, want[n]+"=") || want[n] == "CPPFLAGS" && !strings.Contains(item, "-I/mine ") || want[n] == "CXXFLAGS" && item != "CXXFLAGS=-O1 -std=gnu++17" {
				t.Errorf("ICU %s: %s", version, item)
			}
		}
		if extra := legacyICU(env, []string{"--disable-intl"}); extra != nil {
			t.Errorf("flags without intl: %v", extra)
		}
	}
}

func TestPatchSourceAdaptsIntlAndGMP(t *testing.T) {
	write := func(root, name, content string) {
		t.Helper()
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	const header, source = "ext/intl/breakiterator/codepointiterator_internal.h", "ext/intl/breakiterator/codepointiterator_internal.cpp"
	for version, changed := range map[string]bool{"5.6.40": true, "7.0.33": true, "8.0.30": true, "8.1.1": false} {
		root := t.TempDir()
		write(root, header, "using x;\n\nnamespace PHP {\n\t\tvirtual UBool operator==(const BreakIterator& that) const;\n")
		write(root, source, "UBool CodePointBreakIterator::operator==(const BreakIterator& that) const\n")
		write(root, "configure", "  for i in $PHP_GMP /usr; do\n    test -f $i/include/gmp.h && GMP_DIR=$i && break\n  done\n")
		if err := patchSource(root, version); err != nil {
			t.Fatal(err)
		}
		read := func(name string) string {
			data, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
			return string(data)
		}
		if got := strings.Count(read(header), "PHVM_ICU_BOOL"); (got == 3) != changed {
			t.Errorf("PHP %s: header mentions the type %d times", version, got)
		}
		if strings.HasPrefix(read(source), "PHVM_ICU_BOOL") != changed {
			t.Errorf("PHP %s: source not adapted", version)
		}
		if strings.Contains(read("configure"), "dumpmachine") != (version == "5.6.40") {
			t.Errorf("PHP %s: configure = %q", version, read("configure"))
		}
		if (read(icuConfigName) != "") != needsICUConfig(version) {
			t.Errorf("PHP %s: icu-config", version)
		}
	}
}
