//go:build !windows

package winbuild

import "os"

// WorkBase is the directory that receives temporary build trees.
func WorkBase() string { return os.TempDir() }

// NewWorkDir creates a private build tree.
func NewWorkDir() (string, error) { return os.MkdirTemp("", "phvm-") }
