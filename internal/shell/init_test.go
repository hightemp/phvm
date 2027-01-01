package shell

import (
	"os/exec"
	"runtime"
	"strings"
	"testing"
)

func TestPowerShellInitIsASCII(t *testing.T) {
	for root, want := range map[string]string{
		`C:\Users\Имя O'Neil\.phvm`: `[regex]::Unescape('C:\\Users\\\u0418\u043c\u044f O''Neil\\.phvm')`,
		`C:\😀`:                      `[regex]::Unescape('C:\\\ud83d\ude00')`,
		`C:\Users\O'Neil`:           `'C:\Users\O''Neil'`,
	} {
		for _, override := range []bool{false, true} {
			script := GetInitScriptWithOverride(PowerShell, root, override)
			if !strings.Contains(script, "$env:PHVM_DIR = "+want) {
				t.Errorf("%s: missing %s in %s", root, want, script)
			}
			if strings.ContainsFunc(script, func(r rune) bool { return r > '~' }) {
				t.Errorf("%s: script is not ASCII: %s", root, script)
			}
		}
	}
}

func TestPOSIXInitMovesPhvmToTheFront(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil || runtime.GOOS == "windows" {
		t.Skip("bash unavailable")
	}
	const root = "/opt/my phvm"
	script := GetInitScript(Bash, root) + "\n"
	for before, rest := range map[string]string{
		"/other:" + root + "/current/bin:/usr/bin:" + root + "/bin": ":/other:/usr/bin",
		"/usr/bin": ":/usr/bin",
		"":         "",
	} {
		cmd := exec.Command(bash, "--norc", "-uc", script+script+`echo "$PATH"`)
		cmd.Env = []string{"PATH=" + before}
		out, err := cmd.Output()
		if want := root + "/current/bin:" + root + "/bin" + rest + "\n"; err != nil || before != "" && string(out) != want || before == "" && !strings.HasPrefix(string(out), strings.TrimSuffix(want, "\n")) {
			t.Errorf("PATH=%q: got %q, %v; want %q", before, out, err, want)
		}
	}
}
