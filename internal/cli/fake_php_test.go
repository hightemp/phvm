package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"

	"github.com/hightemp/phvm/internal/core"
)

// TestMain lets a linked copy of the test binary act as php.exe, because
// Windows cannot run script fixtures.
func TestMain(m *testing.M) {
	if runtime.GOOS == "windows" && filepath.Base(os.Args[0]) == "php.exe" {
		fmt.Print(filepath.Base(filepath.Dir(filepath.Dir(os.Args[0]))))
		os.Exit(0)
	}
	code := m.Run()
	if fakePHPDir != "" {
		_ = os.RemoveAll(fakePHPDir)
	}
	os.Exit(code)
}

// writeFakePHP creates a runnable PHP that reports its version.
func writeFakePHP(t *testing.T, p *core.Paths, version string) {
	t.Helper()
	if err := os.MkdirAll(p.VersionBin(version), 0755); err != nil {
		t.Fatal(err)
	}
	php := filepath.Join(p.VersionBin(version), core.PHPBinary())
	if runtime.GOOS != "windows" {
		if err := os.WriteFile(php, []byte("#!/bin/sh\nprintf "+version+"\n"), 0755); err != nil {
			t.Fatal(err)
		}
		return
	}
	// Versions share one copy, so that removing them does not touch the running
	// test program.
	program, err := fakePHPProgram()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Link(program, php); err != nil {
		t.Fatal(err)
	}
}

var fakePHPDir string

var fakePHPProgram = sync.OnceValues(func() (string, error) {
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(self)
	if err != nil {
		return "", err
	}
	if fakePHPDir, err = os.MkdirTemp("", "phvm-fake-php-"); err != nil {
		return "", err
	}
	path := filepath.Join(fakePHPDir, "php.exe")
	return path, os.WriteFile(path, data, 0755)
})
