package toolchain

import (
	"context"
	"strings"
	"sync"
	"time"
)

// legacyFlags caches accepted flags by compiler command and PATH.
var legacyFlags sync.Map

// LegacyC returns a CC override for sources written before C23. GCC 14, GCC 15
// and Clang 16 turned common constructs of such code into errors: calls through
// unprototyped pointers, implicit declarations and mismatched callback types.
// Only flags that the selected compiler accepts are added.
func (e Environment) LegacyC() []string {
	cc := e.Value("CC", "cc")
	key := cc + "\x00" + e.Value("PATH", "")
	if cached, ok := legacyFlags.Load(key); ok {
		return cached.([]string)
	}
	var flags []string
	// Clang accepts -fpermissive for C without relaxing these errors.
	candidates := []string{"-std=gnu17", "-fpermissive"}
	for _, name := range []string{"incompatible-pointer-types", "incompatible-function-pointer-types", "implicit-function-declaration", "implicit-int", "int-conversion"} {
		candidates = append(candidates, "-Wno-error="+name)
	}
	for _, flag := range candidates {
		if e.acceptsFlag(flag) {
			flags = append(flags, flag)
		}
	}
	if len(flags) == 0 {
		return nil // Not cached: --install-deps may install the compiler later.
	}
	overrides := []string{"CC=" + cc + " " + strings.Join(flags, " ")}
	legacyFlags.Store(key, overrides)
	return overrides
}

func (e Environment) acceptsFlag(flag string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// Compilers only warn about some flags they do not support.
	cmd, err := e.Command(ctx, "CC", "cc", "-Werror", flag, "-x", "c", "-fsyntax-only", "-")
	if err != nil {
		return false
	}
	cmd.Stdin = strings.NewReader("int main(void) { return 0; }\n")
	return cmd.Run() == nil
}
