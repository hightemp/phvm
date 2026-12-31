//go:build !windows

package core

import "os"

func setCurrentLink(root *os.Root, target, tmp string) error {
	defer func() { _ = root.Remove(tmp) }()
	if err := root.Symlink(target, tmp); err != nil {
		return err
	}
	return root.Rename(tmp, "current")
}
