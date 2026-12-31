package composer

import (
	"strings"
	"testing"
)

func TestWindowsLauncherUsesRelativeNormalizedPaths(t *testing.T) {
	launcher := windowsLauncher("8.4.29")
	for _, want := range []string{
		`%~dp0..\..\..\..\tools\composer\8.4.29\composer.phar`, `%~dp0..\..\tools\composer\8.4.29\composer.phar`,
		`set "PHVM_PHAR=%%~fI"`, `"%~dp0php.exe" "%PHVM_PHAR%" %*` + "\r\n",
	} {
		if !strings.Contains(launcher, want) {
			t.Errorf("missing %s in:\n%s", want, launcher)
		}
	}
	if strings.Contains(strings.ReplaceAll(launcher, "\r\n", ""), "\n") {
		t.Error("batch file must use CRLF")
	}
}
