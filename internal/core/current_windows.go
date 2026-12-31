package core

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/hightemp/phvm/internal/fsutil"
)

// Windows junctions work without SeCreateSymbolicLinkPrivilege. Only the
// canonical numeric version and a random basename enter cmd.exe. The user's
// root (potentially containing spaces and metacharacters) is the working dir.
func setCurrentLink(root *os.Root, target, tmp string) error {
	version := filepath.Base(target)
	canonical, err := NormalizeInstalledVersion(version)
	if err != nil || canonical != version {
		return fmt.Errorf("invalid junction target")
	}
	cmd := exec.Command(filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe"), "/d", "/c", "mklink", "/J", tmp, filepath.Join("versions", "php", version))
	cmd.Dir = root.Name()
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("create directory junction: %w: %s", err, out)
	}
	defer func() { _ = root.Remove(tmp) }()
	// Inspect the temporary link before moving any existing selection.
	link, err := root.Readlink(tmp)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(target, link)
	if err != nil || rel != "." {
		return fmt.Errorf("junction target mismatch: %s", link)
	}
	if _, err := root.Readlink("current"); os.IsNotExist(err) {
		return root.Rename(tmp, "current")
	} else if err != nil {
		return fmt.Errorf("inspect existing current link: %w", err)
	}
	// Replacing a directory reparse point via a single rename is unsupported.
	previous := "current.old." + fsutil.RandomSuffix()
	if err := root.Rename("current", previous); err != nil {
		return err
	}
	if err := root.Rename(tmp, "current"); err != nil {
		return errors.Join(err, root.Rename(previous, "current"))
	}
	return root.Remove(previous)
}
