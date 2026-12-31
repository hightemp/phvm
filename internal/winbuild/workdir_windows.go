package winbuild

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"

	"golang.org/x/sys/windows"
)

// WorkBase is the directory that receives temporary build trees. The PHP SDK
// batch files need a path without spaces and non-ASCII characters, so TEMP
// falls back to its short name and then to ProgramData.
func WorkBase() string {
	temp := os.TempDir()
	if safeWork.MatchString(temp) {
		return temp
	}
	if short := shortPath(temp); safeWork.MatchString(short) {
		return short
	}
	return os.Getenv("ProgramData")
}

func shortPath(path string) string {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return ""
	}
	buffer := make([]uint16, 1024)
	size, err := windows.GetShortPathName(name, &buffer[0], uint32(len(buffer)))
	if err != nil || int(size) > len(buffer) {
		return ""
	}
	return windows.UTF16ToString(buffer[:size])
}

// NewWorkDir creates a private build tree in WorkBase.
func NewWorkDir() (string, error) {
	base := WorkBase()
	if !safeWork.MatchString(base) {
		return "", fmt.Errorf("PHP SDK requires a simple temporary path; set TEMP to a directory without spaces or special characters")
	}
	dir, err := os.MkdirTemp(base, "phvm-")
	if err != nil {
		return "", err
	}
	if base != os.Getenv("ProgramData") {
		return dir, nil
	}
	// ProgramData is shared: leave access only to the current user, SYSTEM
	// and administrators before any build input is written.
	current, err := user.Current()
	if err != nil {
		return "", errors.Join(err, os.Remove(dir))
	}
	out, err := exec.Command(systemTool("icacls.exe"), dir, "/inheritance:r", "/grant:r", "*"+current.Uid+":(OI)(CI)F", "*S-1-5-18:(OI)(CI)F", "*S-1-5-32-544:(OI)(CI)F").CombinedOutput()
	if err != nil {
		return "", errors.Join(fmt.Errorf("restrict build directory: %w: %s", err, out), os.Remove(dir))
	}
	return dir, nil
}
