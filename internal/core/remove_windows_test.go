package core

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestRemoveKeepsRunningVersionIntact(t *testing.T) {
	paths := NewPaths(t.TempDir())
	bin := paths.VersionBin("8.4.29")
	if err := os.MkdirAll(bin, 0700); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(os.Getenv("SystemRoot"), "System32", "PING.EXE"))
	if err != nil {
		t.Fatal(err)
	}
	php := filepath.Join(bin, PHPBinary())
	marker := filepath.Join(bin, "marker")
	for _, path := range []string{php, marker} {
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command(php, "-n", "60", "127.0.0.1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	manager := NewInstalledManager(paths)
	removeErr := manager.Remove("8.4.29")
	_, markerErr := os.Stat(marker)
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	if removeErr == nil || markerErr != nil {
		t.Fatalf("running version was modified: remove=%v marker=%v", removeErr, markerErr)
	}
	if err := manager.Remove("8.4.29"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(bin); !os.IsNotExist(err) {
		t.Errorf("version remains: %v", err)
	}
}
