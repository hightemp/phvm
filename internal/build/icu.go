package build

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/hightemp/phvm/internal/configure"
	"github.com/hightemp/phvm/internal/toolchain"
)

const icuConfigName = "phvm-icu-config"

// icuConfig replaces the icu-config program, which ICU no longer installs by
// default. PHP 5.6 and 7.0 cannot find the library without it.
const icuConfig = `#!/bin/sh
# Created by phvm: answers ext/intl from pkg-config metadata.
pc=${PKG_CONFIG:-pkg-config}
for option; do
	case $option in
	--prefix) $pc --variable=prefix icu-uc ;;
	--version) $pc --modversion icu-uc ;;
	--cppflags-searchpath) $pc --cflags-only-I icu-uc icu-io icu-i18n ;;
	--ldflags) $pc --libs icu-uc icu-io icu-i18n ;;
	esac
done
`

// icuMajor returns the ICU version known to pkg-config, or zero.
func icuMajor(env toolchain.Environment) int {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd, err := env.Command(ctx, "PKG_CONFIG", "pkg-config", "--modversion", "icu-uc")
	if err != nil {
		return 0
	}
	output, err := cmd.Output()
	if err != nil {
		return 0
	}
	major, _, _ := strings.Cut(strings.TrimSpace(string(output)), ".")
	number, err := strconv.Atoi(major)
	if err != nil {
		return 0
	}
	return number
}

// legacyICU returns flags that let ext/intl of PHP 8.0 and older compile with a
// current ICU, whose headers need C++17 and no longer add the icu namespace or
// the TRUE and FALSE macros on their own.
func legacyICU(env toolchain.Environment, flags []string) []string {
	if !configure.Enabled(flags, "intl", false) {
		return nil
	}
	major := icuMajor(env)
	if major < 61 {
		return nil
	}
	join := func(value, addition string) string { return strings.TrimSpace(value + " " + addition) }
	overrides := []string{"CPPFLAGS=" + join(env.Value("CPPFLAGS", ""), "-DU_USING_ICU_NAMESPACE=1 -DU_DEFINE_FALSE_AND_TRUE=1")}
	if major >= 75 {
		const standard = "-std=gnu++17"
		// PHP 7.4 and 8.0 add -std=c++11 themselves, followed by ICU_CXXFLAGS.
		overrides = append(overrides, "CXXFLAGS="+join(env.Value("CXXFLAGS", "-g -O2"), standard), "ICU_CXXFLAGS="+join(env.Value("ICU_CXXFLAGS", ""), standard))
	}
	return overrides
}

// needsICUConfig reports branches that look only for the icu-config program.
func needsICUConfig(version string) bool {
	var major, minor int
	if _, err := fmt.Sscanf(version, "%d.%d", &major, &minor); err != nil {
		return false
	}
	return major < 7 || major == 7 && minor == 0
}
