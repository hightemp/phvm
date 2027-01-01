package core

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestCurrentWorksThroughLinkedRoot(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink fixture")
	}
	base := t.TempDir()
	actual := NewPaths(filepath.Join(base, "data"))
	linked := NewPaths(filepath.Join(base, "link"))
	if err := os.MkdirAll(actual.VersionBin("8.3.1"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(actual.VersionBin("8.3.1"), PHPBinary()), nil, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("data", linked.Root); err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2]*Paths{{actual, linked}, {linked, actual}} {
		if err := NewCurrentManager(pair[0]).Set("8.3.1"); err != nil {
			t.Fatal(err)
		}
		if version, err := NewCurrentManager(pair[1]).Get(); err != nil || version != "8.3.1" {
			t.Errorf("current = %q, %v", version, err)
		}
	}
	// A version of another root with the same name is still refused.
	other := NewPaths(filepath.Join(base, "other"))
	if err := os.MkdirAll(other.VersionBin("8.3.1"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(actual.Current); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other.VersionDir("8.3.1"), actual.Current); err != nil {
		t.Fatal(err)
	}
	current := NewCurrentManager(actual)
	if _, err := current.Target(); err == nil {
		t.Error("foreign directory accepted")
	}
	if !current.HasLink() || current.IsSet() {
		t.Error("unusable link reported wrongly")
	}
}

func TestDefaultRootFollowsXDGUnlessHomeIsInUse(t *testing.T) {
	home, data := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("PHVM_DIR", "")
	check := func(xdg, want string) {
		t.Helper()
		t.Setenv("XDG_DATA_HOME", xdg)
		if got := DefaultRoot(); got != want {
			t.Errorf("XDG_DATA_HOME=%q: %s, want %s", xdg, got, want)
		}
	}
	old, xdg := filepath.Join(home, ".phvm"), filepath.Join(data, "phvm")
	check("", old)
	check("relative", old)
	check(data, xdg)
	if err := os.Mkdir(old, 0755); err != nil {
		t.Fatal(err)
	}
	check(data, old)
	if err := os.Mkdir(xdg, 0755); err != nil {
		t.Fatal(err)
	}
	check(data, xdg)
}
