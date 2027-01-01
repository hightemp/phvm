package core

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/hightemp/phvm/internal/fsutil"
)

// CurrentManager manages the current active PHP version.
type CurrentManager struct {
	paths *Paths
}

// NewCurrentManager creates a new CurrentManager.
func NewCurrentManager(paths *Paths) *CurrentManager {
	return &CurrentManager{paths: paths}
}

// Set switches to a registered, confined installation.
func (m *CurrentManager) Set(version string) error {
	version, err := m.paths.CheckVersionPath(version)
	if err != nil {
		return err
	}
	if !NewInstalledManager(m.paths).IsInstalled(version) {
		return fmt.Errorf("version %s is not installed or is corrupted", version)
	}
	root, err := m.paths.OpenDataDir(m.paths.Root, false)
	if err != nil {
		return err
	}
	defer root.Close()
	target, err := filepath.Abs(m.paths.VersionDir(version))
	if err != nil {
		return err
	}
	tmp := "current.new." + fsutil.RandomSuffix()
	return setCurrentLink(root, target, tmp)
}

// Get returns the registered current version after verifying its target.
func (m *CurrentManager) Get() (string, error) {
	version, err := m.Target()
	if err != nil {
		return "", err
	}
	if !NewInstalledManager(m.paths).IsInstalled(version) {
		return "", fmt.Errorf("current installation of PHP %s is missing or damaged; run phvm install %s --force or phvm uninstall %s --force", version, version, version)
	}
	return version, nil
}

// HasLink reports whether any current link exists, even one that cannot be used.
func (m *CurrentManager) HasLink() bool {
	_, err := os.Lstat(m.paths.Current)
	return err == nil
}

// Target returns the registered version that the link selects, even when its
// installation is damaged.
func (m *CurrentManager) Target() (string, error) {
	root, err := m.paths.OpenDataDir(m.paths.Root, false)
	if err != nil {
		return "", err
	}
	defer root.Close()
	target, err := root.Readlink("current")
	if err != nil {
		return "", fmt.Errorf("no current version set: %w", err)
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(m.paths.Root, target)
	}
	target, err = filepath.Abs(target)
	if err != nil {
		return "", err
	}
	version, err := NormalizeInstalledVersion(filepath.Base(target))
	if err != nil {
		return "", err
	}
	expected, err := filepath.Abs(m.paths.VersionDir(version))
	if err != nil {
		return "", err
	}
	if !samePath(expected, target) {
		return "", fmt.Errorf("current target is outside the registered version directory")
	}
	return version, nil
}

// samePath compares directories, because the root may be reached through a
// symlink. A missing directory is compared through its parent.
func samePath(a, b string) bool {
	if rel, err := filepath.Rel(a, b); err == nil && rel == "." {
		return true
	}
	same := func(a, b string) bool {
		first, err := os.Stat(a)
		if err != nil {
			return false
		}
		second, err := os.Stat(b)
		return err == nil && os.SameFile(first, second)
	}
	return same(a, b) || filepath.Base(a) == filepath.Base(b) && same(filepath.Dir(a), filepath.Dir(b))
}

// GetPath returns the confined path of the registered current version.
func (m *CurrentManager) GetPath() (string, error) {
	version, err := m.Get()
	if err != nil {
		return "", err
	}
	return filepath.Abs(m.paths.VersionDir(version))
}

// GetBinPath returns the bin path of the current version.
func (m *CurrentManager) GetBinPath() (string, error) {
	path, err := m.GetPath()
	if err != nil {
		return "", err
	}
	return filepath.Join(path, "bin"), nil
}

// GetPHPPath returns the path to the current php binary.
func (m *CurrentManager) GetPHPPath() (string, error) {
	binPath, err := m.GetBinPath()
	if err != nil {
		return "", err
	}
	return filepath.Join(binPath, PHPBinary()), nil
}

// IsSet returns true if a current version is set.
func (m *CurrentManager) IsSet() bool {
	_, err := m.Get()
	return err == nil
}

// Clear removes only the current link inside the configured root.
func (m *CurrentManager) Clear() error {
	root, err := m.paths.OpenDataDir(m.paths.Root, false)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer root.Close()
	_, err = root.Readlink("current")
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return root.Remove("current")
}

// Verify checks if the current version is valid.
func (m *CurrentManager) Verify() error {
	if !m.IsSet() {
		return fmt.Errorf("no current version set")
	}

	path, err := m.GetPath()
	if err != nil {
		return err
	}

	if !fsutil.Exists(path) {
		return fmt.Errorf("current version directory does not exist")
	}

	phpPath, err := m.GetPHPPath()
	if err != nil {
		return err
	}

	if !fsutil.Exists(phpPath) {
		return fmt.Errorf("current php binary does not exist")
	}

	return nil
}
