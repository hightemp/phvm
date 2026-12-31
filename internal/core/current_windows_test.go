package core

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWindowsCurrentDirectoryJunction(t *testing.T) {
	p := NewPaths(filepath.Join(t.TempDir(), "PHP versions & tools"))
	if err := p.EnsureDirectories(); err != nil {
		t.Fatal(err)
	}
	m := NewCurrentManager(p)
	for _, v := range []string{"8.3.38", "8.4.29"} {
		if err := os.MkdirAll(p.VersionBin(v), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p.VersionBin(v), PHPBinary()), []byte(v), 0600); err != nil {
			t.Fatal(err)
		}
		if err := m.Set(v); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(p.Current, "bin", "php.exe"))
		if err != nil || string(data) != v {
			t.Fatalf("current/bin/php.exe = %q: %v", data, err)
		}
	}
	if err := m.Clear(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(p.Current); !os.IsNotExist(err) {
		t.Errorf("junction not removed: %v", err)
	}
	if !NewInstalledManager(p).IsInstalled("8.4.29") {
		t.Error("clearing current removed its target")
	}
	if err := os.Mkdir(p.Current, 0700); err != nil {
		t.Fatal(err)
	}
	if err := m.Set("8.3.38"); err == nil {
		t.Error("overwrote a real directory")
	}
	if err := m.Clear(); err == nil {
		t.Error("cleared a real directory")
	}
}
