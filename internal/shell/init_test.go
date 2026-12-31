package shell

import (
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
