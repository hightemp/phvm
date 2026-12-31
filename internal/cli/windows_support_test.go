package cli

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestDecodeProjectVersion(t *testing.T) {
	for name, data := range map[string]string{
		"plain": "8.4\r\n", "utf8 bom": "\xef\xbb\xbf8.4\r\n", "utf16le": "\xff\xfe8\x00.\x004\x00", "utf16be": "\xfe\xff\x008\x00.\x004",
	} {
		text, err := decodeProjectVersion([]byte(data))
		if err != nil || text[:3] != "8.4" {
			t.Errorf("%s: %q %v", name, text, err)
		}
	}
	if _, err := decodeProjectVersion([]byte("\xff\xfe8")); err == nil {
		t.Error("truncated UTF-16 accepted")
	}
}

func TestWindowsExecutable(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "bin"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"php.exe", "php8.dll", "composer.bat"} {
		if err := os.WriteFile(filepath.Join(dir, "bin", name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	for name, want := range map[string]string{"php": "php.exe", "php.exe": "php.exe", "composer": "composer.bat", "php8.dll": "", "missing": ""} {
		got, err := windowsExecutable(root, name)
		if got != want || (err == nil) != (want != "") {
			t.Errorf("%s: %q %v", name, got, err)
		}
	}
}

func TestGroupByBranch(t *testing.T) {
	branches, grouped := groupByBranch([]string{"8.6.1", "8.6.0", "8.5.14"}, 1)
	if !slices.Equal(branches, []string{"8.6", "8.5"}) || !slices.Equal(grouped["8.6"], []string{"8.6.1"}) {
		t.Errorf("%v %v", branches, grouped)
	}
}
