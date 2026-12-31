package toolchain

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestLegacyCCompilesOldSources(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix compiler driver")
	}
	for _, cc := range []string{"gcc", "clang"} {
		t.Run(cc, func(t *testing.T) {
			if _, err := exec.LookPath(cc); err != nil {
				t.Skip(err)
			}
			env := Current("CC=" + cc)
			env = Current(append([]string{"CC=" + cc}, env.LegacyC()...)...)
			// ext/standard/scanf.c and ext/pcntl/pcntl.c in PHP 8.0 and older.
			const source = "static long f(const char *s, char **e, int b) { return s && !e ? b : 0; }\nstatic void tick(void) {}\nstatic void add(void (*fn)(int, void *)) { (void)fn; }\nint main(void) { long (*fn)() = f; add(tick); return (int)(*fn)(\"\", 0, 0); }\n"
			cmd, err := env.Command(t.Context(), "CC", "cc", "-x", "c", "-", "-o", filepath.Join(t.TempDir(), "a"))
			if err != nil {
				t.Fatal(err)
			}
			cmd.Stdin = strings.NewReader(source)
			if output, err := cmd.CombinedOutput(); err != nil {
				t.Errorf("CC=%s: %v\n%s", env.Value("CC", ""), err, output)
			}
		})
	}
	// install --install-deps asks before and after installing the compiler.
	real, err := exec.LookPath("cc")
	if err != nil {
		t.Skip(err)
	}
	env := Current("CC=" + filepath.Join(t.TempDir(), "cc"))
	if got := env.LegacyC(); got != nil {
		t.Errorf("missing compiler produced %v", got)
	}
	if err := os.Symlink(real, env.Value("CC", "")); err != nil {
		t.Fatal(err)
	}
	if got := env.LegacyC(); len(got) != 1 {
		t.Errorf("installed compiler produced %v", got)
	}
}
