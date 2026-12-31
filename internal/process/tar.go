package process

import (
	"os"
	"path/filepath"
	"runtime"
)

// Tar names the archiver. On Windows it is the system bsdtar: GNU tar from
// Git or MSYS2 treats the colon of a drive letter as a remote host.
func Tar() string {
	if runtime.GOOS == "windows" {
		return filepath.Join(os.Getenv("SystemRoot"), "System32", "tar.exe")
	}
	return "tar"
}
