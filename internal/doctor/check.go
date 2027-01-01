// Package doctor provides system requirements checking.
package doctor

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/hightemp/phvm/internal/redact"
	"github.com/hightemp/phvm/internal/toolchain"
	"github.com/hightemp/phvm/internal/ui"
)

// CheckResult represents the result of a dependency check.
type CheckResult struct {
	Name        string
	Found       bool
	Path        string
	Version     string
	Required    bool
	HelpText    string
	Problem     string
	ProblemKind string
	Deferred    bool
	Unverified  bool
}

// DoctorResult holds all check results.
//
//nolint:revive // DoctorResult is more descriptive than just Result
type DoctorResult struct {
	missingVS   bool
	Checks      []CheckResult
	AllOK       bool
	Warnings    int
	Errors      int
	Deferred    int
	Unverified  int
	PHPVersion  string
	Profile     string
	Environment string
}

// GetOpenSSLMajorVersion returns the major version of OpenSSL (1 or 3).
// Returns 0 if OpenSSL is not found or version cannot be determined.
func GetOpenSSLMajorVersion() int {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd, err := toolchain.Current().Command(ctx, "PKG_CONFIG", "pkg-config", "--modversion", "openssl")
	if err != nil {
		return 0
	}
	output, err := cmd.Output()
	if err != nil {
		return 0
	}
	version := strings.TrimSpace(string(output))
	parts := strings.Split(version, ".")
	if len(parts) == 0 {
		return 0
	}
	major, err := strconv.Atoi(parts[0])
	if err != nil {
		return 0
	}
	return major
}

// CheckPHPOpenSSLCompatibility checks if PHP version is compatible with system OpenSSL.
// Returns an error message if incompatible, empty string if compatible.
func CheckPHPOpenSSLCompatibility(phpVersion string) string {
	opensslMajor := GetOpenSSLMajorVersion()
	if opensslMajor == 0 {
		return ""
	}

	// Parse PHP version
	parts := strings.Split(phpVersion, ".")
	if len(parts) < 2 {
		return ""
	}
	phpMajor, err := strconv.Atoi(parts[0])
	if err != nil {
		return ""
	}
	phpMinor, err := strconv.Atoi(parts[1])
	if err != nil {
		return ""
	}

	// PHP < 8.1 is not compatible with OpenSSL 3.0
	if opensslMajor >= 3 && (phpMajor < 8 || (phpMajor == 8 && phpMinor < 1)) {
		return fmt.Sprintf(
			"PHP %s is not compatible with OpenSSL 3.x (you have OpenSSL %d.x).\n"+
				"Options:\n"+
				"  1. Build without OpenSSL: phvm install %s --configure=\"--without-openssl --without-curl\"\n"+
				"  2. Use minimal profile: phvm install %s --profile=minimal\n"+
				"  3. Install PHP 8.1+ which supports OpenSSL 3.x",
			phpVersion, opensslMajor, phpVersion, phpVersion)
	}

	return ""
}

// Check runs common-profile checks for current and returns resolution failures.
func Check() (*DoctorResult, error) {
	return CheckFor(context.Background(), Options{})
}

// checkPkgConfig is also used by isolated library regression tests.
func checkPkgConfig(name string, required bool) CheckResult {
	return checkLibrary(context.Background(), toolchain.Current(), probeFor(name), required)
}

// getInstallHint returns installation instructions for a dependency.
func getInstallHint(name string) string {
	switch runtime.GOOS {
	case "linux":
		return getLinuxInstallHint(name)
	case "darwin":
		return getDarwinInstallHint(name)
	case "windows":
		return "Run phvm doctor --php X.Y --fix to install Windows build tools."
	default:
		return fmt.Sprintf("Install %s using your package manager", name)
	}
}

// getLinuxInstallHint returns Linux installation instructions.
func getLinuxInstallHint(name string) string {
	distro := detectLinuxDistro()
	pkg := getPackageName(name, distro)
	manager := packageManagers[distro]
	if pkg == "" || manager == nil {
		return fmt.Sprintf("Install %s using your package manager", name)
	}
	return strings.Join(append(slices.Clone(manager), pkg), " ")
}

// packageManagers holds install commands by distribution family.
var packageManagers = map[string][]string{
	"debian": {"sudo", "apt-get", "install", "-y"},
	"fedora": {"sudo", "dnf", "install", "-y"},
	"rhel":   {"sudo", "yum", "install", "-y"},
	"arch":   {"sudo", "pacman", "-S", "--noconfirm"},
	"suse":   {"sudo", "zypper", "--non-interactive", "install"},
	"alpine": {"sudo", "apk", "add"},
}

// packagePreparations refresh package indexes or enable the repositories that
// carry development packages. They run only after a failed installation.
var packagePreparations = map[string][][]string{
	"debian": {{"sudo", "apt-get", "update"}},
	"arch":   {{"sudo", "pacman", "-Sy", "--noconfirm"}},
	"suse":   {{"sudo", "zypper", "--non-interactive", "refresh"}},
	"alpine": {{"sudo", "apk", "update"}},
}

// rhelPreparations enable EPEL and CodeReady Builder, which have another name
// in every distribution of this family.
func rhelPreparations(release string) [][]string {
	fields := releaseFields(release)
	major, _, _ := strings.Cut(fields["VERSION_ID"], ".")
	arch := map[string]string{"amd64": "x86_64", "arm64": "aarch64"}[runtime.GOARCH]
	switch fields["ID"] {
	case "ol":
		return [][]string{
			{"sudo", "yum", "install", "-y", "oracle-epel-release-el" + major, "dnf-plugins-core"},
			{"sudo", "dnf", "config-manager", "--enable", "ol" + major + "_codeready_builder"},
		}
	case "rhel":
		return [][]string{
			{"sudo", "yum", "install", "-y", "https://dl.fedoraproject.org/pub/epel/epel-release-latest-" + major + ".noarch.rpm"},
			{"sudo", "subscription-manager", "repos", "--enable", "codeready-builder-for-rhel-" + major + "-" + arch + "-rpms"},
		}
	}
	return [][]string{{"sudo", "yum", "install", "-y", "epel-release"}, {"sudo", "crb", "enable"}}
}

func osRelease() string {
	output, err := os.ReadFile("/etc/os-release")
	if err != nil {
		return ""
	}
	return string(output)
}

// detectLinuxDistro returns the distribution family from /etc/os-release.
func detectLinuxDistro() string { return distroFamily(osRelease()) }

func releaseFields(release string) map[string]string {
	fields := make(map[string]string)
	for line := range strings.Lines(release) {
		if key, value, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
			fields[key] = strings.ToLower(strings.Trim(value, `"'`))
		}
	}
	return fields
}

func distroFamily(release string) string {
	fields := releaseFields(release)
	// ID is specific, ID_LIKE lists related distributions from the closest one.
	for _, id := range strings.Fields(fields["ID"] + " " + fields["ID_LIKE"]) {
		switch {
		case id == "debian" || id == "ubuntu":
			return "debian"
		case id == "rhel" || id == "centos" || id == "ol":
			return "rhel"
		case id == "fedora" || id == "arch" || id == "alpine":
			return id
		case strings.Contains(id, "suse"):
			return "suse"
		}
	}
	return ""
}

func getDarwinInstallHint(name string) string {
	packages := map[string]string{
		"make":       "Xcode Command Line Tools (xcode-select --install)",
		"cc":         "Xcode Command Line Tools (xcode-select --install)",
		"autoconf":   "brew install autoconf",
		"bison":      "brew install bison",
		"re2c":       "brew install re2c",
		"pkg-config": "brew install pkg-config",
		"tar":        "Built-in on macOS",
		"openssl":    "brew install openssl",
		"libcurl":    "Built-in on macOS",
		"zlib":       "Built-in on macOS",
		"libxml-2.0": "Built-in on macOS",
	}

	if hint, ok := packages[name]; ok {
		return hint
	}
	return fmt.Sprintf("brew install %s", name)
}

// getPackageName returns the package name for a dependency on the given distro.
func getPackageName(name, distro string) string {
	debianPackages := map[string]string{
		"make":       "build-essential",
		"perl":       "perl",
		"cc":         "build-essential",
		"xz":         "xz-utils",
		"c++":        "build-essential",
		"autoconf":   "autoconf",
		"bison":      "bison",
		"re2c":       "re2c",
		"pkg-config": "pkg-config",
		"tar":        "tar",
		"gpg":        "gnupg",
		"curl":       "curl",
		"openssl":    "libssl-dev",
		"libcurl":    "libcurl4-openssl-dev",
		"zlib":       "zlib1g-dev",
		"libxml-2.0": "libxml2-dev",
		"readline":   "libreadline-dev",
		"bz2":        "libbz2-dev",
		"bzip2":      "libbz2-dev",
		"sqlite3":    "libsqlite3-dev",
		"oniguruma":  "libonig-dev",
		"icu-uc":     "libicu-dev", "libpng": "libpng-dev", "libjpeg": "libjpeg-dev", "freetype2": "libfreetype6-dev", "gmp": "libgmp-dev", "iconv": "libc6-dev", "gettext": "gettext", "libpq": "libpq-dev", "libsodium": "libsodium-dev", "libxslt": "libxslt1-dev", "libzip": "libzip-dev",
	}

	fedoraPackages := map[string]string{
		"make":       "make",
		"perl":       "perl-core",
		"xz":         "xz",
		"cc":         "gcc",
		"c++":        "gcc-c++",
		"autoconf":   "autoconf",
		"bison":      "bison",
		"re2c":       "re2c",
		"pkg-config": "pkgconfig",
		"tar":        "tar",
		"gpg":        "gnupg2",
		"curl":       "curl",
		"openssl":    "openssl-devel",
		"libcurl":    "libcurl-devel",
		"zlib":       "zlib-devel",
		"libxml-2.0": "libxml2-devel",
		"readline":   "readline-devel",
		"bz2":        "bzip2-devel",
		"bzip2":      "bzip2-devel",
		"sqlite3":    "sqlite-devel",
		"oniguruma":  "oniguruma-devel",
		"icu-uc":     "libicu-devel", "libpng": "libpng-devel", "libjpeg": "libjpeg-turbo-devel", "freetype2": "freetype-devel", "gmp": "gmp-devel", "iconv": "glibc-devel", "gettext": "gettext-devel", "libpq": "libpq-devel", "libsodium": "libsodium-devel", "libxslt": "libxslt-devel", "libzip": "libzip-devel",
	}

	archPackages := map[string]string{
		"make":       "base-devel",
		"perl":       "perl",
		"cc":         "base-devel",
		"xz":         "xz",
		"c++":        "base-devel",
		"autoconf":   "autoconf",
		"bison":      "bison",
		"re2c":       "re2c",
		"pkg-config": "pkgconf",
		"tar":        "tar",
		"gpg":        "gnupg",
		"curl":       "curl",
		"openssl":    "openssl",
		"libcurl":    "curl",
		"zlib":       "zlib",
		"libxml-2.0": "libxml2",
		"readline":   "readline",
		"bz2":        "bzip2",
		"bzip2":      "bzip2",
		"sqlite3":    "sqlite",
		"oniguruma":  "oniguruma",
		"icu-uc":     "icu", "libpng": "libpng", "libjpeg": "libjpeg-turbo", "freetype2": "freetype2", "gmp": "gmp", "iconv": "glibc", "gettext": "gettext", "libpq": "postgresql-libs", "libsodium": "libsodium", "libxslt": "libxslt", "libzip": "libzip",
	}

	susePackages := map[string]string{
		"perl": "perl", "xz": "xz", "make": "make", "cc": "gcc", "c++": "gcc-c++", "autoconf": "autoconf", "bison": "bison", "re2c": "re2c",
		"pkg-config": "pkg-config", "tar": "tar", "gpg": "gpg2", "curl": "curl", "openssl": "libopenssl-devel",
		"libcurl": "libcurl-devel", "zlib": "zlib-devel", "libxml-2.0": "libxml2-devel", "readline": "readline-devel",
		"bz2": "libbz2-devel", "bzip2": "libbz2-devel", "sqlite3": "sqlite3-devel", "oniguruma": "oniguruma-devel",
		"icu-uc": "libicu-devel", "libpng": "libpng16-compat-devel", "libjpeg": "libjpeg8-devel", "freetype2": "freetype2-devel",
		"gmp": "gmp-devel", "iconv": "glibc-devel", "gettext": "gettext-tools", "libpq": "postgresql-devel",
		"libsodium": "libsodium-devel", "libxslt": "libxslt-devel", "libzip": "libzip-devel",
	}

	alpinePackages := map[string]string{
		"perl": "perl", "xz": "xz", "make": "build-base", "cc": "build-base", "c++": "build-base", "autoconf": "autoconf", "bison": "bison", "re2c": "re2c",
		"pkg-config": "pkgconf", "tar": "tar", "gpg": "gnupg", "curl": "curl", "openssl": "openssl-dev",
		"libcurl": "curl-dev", "zlib": "zlib-dev", "libxml-2.0": "libxml2-dev", "readline": "readline-dev",
		"bz2": "bzip2-dev", "bzip2": "bzip2-dev", "sqlite3": "sqlite-dev", "oniguruma": "oniguruma-dev",
		"icu-uc": "icu-dev", "libpng": "libpng-dev", "libjpeg": "libjpeg-turbo-dev", "freetype2": "freetype-dev",
		"gmp": "gmp-dev", "iconv": "musl-dev", "gettext": "gettext-dev", "libpq": "libpq-dev",
		"libsodium": "libsodium-dev", "libxslt": "libxslt-dev", "libzip": "libzip-dev",
	}

	packages := map[string]map[string]string{
		"debian": debianPackages, "fedora": fedoraPackages, "rhel": fedoraPackages, "arch": archPackages,
		"suse": susePackages, "alpine": alpinePackages,
	}[distro]
	if packages == nil {
		return name
	}

	// Strip " (lib)" suffix if present
	cleanName := name
	if len(name) > 6 && name[len(name)-6:] == " (lib)" {
		cleanName = name[:len(name)-6]
	}

	if pkg, ok := packages[cleanName]; ok {
		return pkg
	}
	return ""
}

// GetInstallCommand returns a single command to install all missing packages.
func GetInstallCommand(result *DoctorResult) string {
	return strings.Join(packageArgs(result, runtime.GOOS, detectLinuxDistro()), " ")
}

func packageArgs(result *DoctorResult, platform, distro string) []string {
	if platform != "linux" {
		if platform == "darwin" {
			return macOSArgs(result)
		}
		return nil
	}

	if distro == "" {
		return nil
	}

	// Collect unique packages
	packageSet := make(map[string]bool)
	for _, check := range result.Checks {
		if needsPackage(check) {
			pkg := getPackageName(check.Name, distro)
			if pkg != "" {
				packageSet[pkg] = true
			}
		}
	}

	if len(packageSet) == 0 {
		return nil
	}
	// Build inputs that minimal systems lack and no check covers.
	switch distro {
	case "alpine": // Kernel headers for ext/sockets.
		packageSet["linux-headers"] = true
	case "suse": // configure requires awk.
		packageSet["gawk"] = true
	}

	// Convert to sorted slice for consistent output
	packages := make([]string, 0, len(packageSet))
	for pkg := range packageSet {
		packages = append(packages, pkg)
	}
	sort.Strings(packages)

	manager := packageManagers[distro]
	if manager == nil {
		return nil
	}
	return append(slices.Clone(manager), packages...)
}

// macOSArgs returns brew install command for macOS.
func macOSArgs(result *DoctorResult) []string {
	brewPackages := map[string]string{
		"autoconf":   "autoconf",
		"bison":      "bison",
		"re2c":       "re2c",
		"pkg-config": "pkg-config",
		"openssl":    "openssl",
		"sqlite3":    "sqlite",
		"gpg":        "gnupg",
		"libcurl":    "", // Built-in
		"zlib":       "", // Built-in
		"libxml-2.0": "", // Built-in
		"readline":   "readline",
		"bz2":        "", // Built-in
		"bzip2":      "", "icu-uc": "icu4c", "libpng": "libpng", "libjpeg": "jpeg", "freetype2": "freetype", "gmp": "gmp", "iconv": "libiconv", "gettext": "gettext", "libpq": "libpq", "libsodium": "libsodium", "libxslt": "libxslt", "libzip": "libzip", "oniguruma": "oniguruma",
	}

	packages := make([]string, 0)
	for _, check := range result.Checks {
		if needsPackage(check) {
			cleanName := check.Name
			if len(cleanName) > 6 && cleanName[len(cleanName)-6:] == " (lib)" {
				cleanName = cleanName[:len(cleanName)-6]
			}
			if pkg, ok := brewPackages[cleanName]; ok && pkg != "" {
				packages = append(packages, pkg)
			}
		}
	}

	if len(packages) == 0 {
		return nil
	}

	cmd := []string{"brew", "install"}
	return append(cmd, packages...)
}

// FormatResults formats check results for display.
func FormatResults(result *DoctorResult) string {
	return FormatResultsWithPalette(result, ui.Plain())
}

// FormatResultsWithPalette highlights report meaning without changing its text.
func FormatResultsWithPalette(result *DoctorResult, palette ui.Palette) string {
	var sb strings.Builder
	paint := func(tone ui.Tone, text string) string { return palette.Text(tone, redact.Text(text)) }

	sb.WriteString(paint(ui.Heading, "System Requirements Check") + "\n")
	sb.WriteString(paint(ui.Muted, "=========================") + "\n\n")
	if result.PHPVersion != "" {
		fmt.Fprintf(&sb, "PHP %s; profile: %s\n\n", paint(ui.Value, result.PHPVersion), paint(ui.Value, result.Profile))
	}
	sb.WriteString(formatEnvironment(result.Environment, palette))

	for _, check := range result.Checks {
		status := "✓"
		tone := ui.Success
		if !check.Found {
			if check.Required {
				status = "✗"
				tone = ui.Error
			} else {
				status = "!"
				tone = ui.Warning
			}
		}
		if check.Deferred {
			status = "→"
			tone = ui.Info
		}
		if check.Unverified {
			status = "?"
			tone = ui.Warning
		}

		_, _ = fmt.Fprintf(&sb, "%s %s", paint(tone, status), paint(ui.Name, check.Name))
		if check.Deferred {
			fmt.Fprintf(&sb, " - %s: %s\n", paint(ui.Info, "DEFERRED"), paint(ui.Muted, check.HelpText))
			continue
		}
		if check.Unverified {
			fmt.Fprintf(&sb, " - %s: %s\n", paint(ui.Warning, "NOT CHECKED"), paint(ui.Muted, check.HelpText))
			continue
		}
		if check.Found {
			if check.Version != "" {
				_, _ = fmt.Fprintf(&sb, " (%s)", paint(ui.Value, check.Version))
			}
			if check.Path != "" {
				fmt.Fprintf(&sb, " [%s]", paint(ui.Muted, check.Path))
			}
			sb.WriteString("\n")
		} else {
			if check.Problem != "" {
				sb.WriteString(" - " + paint(tone, "UNUSABLE") + "\n")
				sb.WriteString("    " + paint(ui.Muted, strings.ReplaceAll(check.Problem, "\n", "\n    ")) + "\n")
				if check.Path != "" {
					label := "selected path"
					if strings.HasSuffix(check.Path, ".pc") {
						label = "pkg-config file"
					}
					_, _ = fmt.Fprintf(&sb, "    %s: %s\n", paint(ui.Info, label), paint(ui.Muted, check.Path))
				}
			} else {
				sb.WriteString(" - " + paint(tone, "NOT FOUND") + "\n")
			}
			if check.HelpText != "" {
				_, _ = fmt.Fprintf(&sb, "    %s\n", paint(ui.Warning, check.HelpText))
			}
		}
	}

	sb.WriteString("\n")
	for _, check := range result.Checks {
		if check.Problem != "" && check.ProblemKind != "version" && check.ProblemKind != "windows" && check.ProblemKind != "sdk" && check.Name != "perl" {
			sb.WriteString(paint(ui.Warning, "Check toolchain selection: PATH, CC, PKG_CONFIG, selected .pc files, CPPFLAGS/CFLAGS/LDFLAGS/LIBS. A Homebrew/system toolchain mix or stale /usr/local metadata can cause this; reinstalling packages alone may not fix it.") + "\n\n")
			break
		}
	}

	if result.AllOK && result.Warnings == 0 && result.Deferred == 0 && result.Unverified == 0 {
		sb.WriteString(paint(ui.Success, "All required build checks passed!") + "\n")
	} else if result.AllOK {
		sb.WriteString(paint(ui.Success, "All checked required dependencies are usable.") + "\n")
		if result.Warnings > 0 {
			sb.WriteString(paint(ui.Warning, fmt.Sprintf("Optional missing or unusable: %d", result.Warnings)) + "\n")
		}
	} else {
		sb.WriteString(paint(ui.Error, fmt.Sprintf("Missing or unusable: %d required, %d optional", result.Errors, result.Warnings)) + "\n")
	}
	if result.Deferred > 0 {
		sb.WriteString(paint(ui.Info, fmt.Sprintf("Deferred private libraries: %d (checked by configure after phvm builds them)", result.Deferred)) + "\n")
	}

	if result.Unverified > 0 {
		sb.WriteString(paint(ui.Warning, fmt.Sprintf("Options not checked by phvm: %d", result.Unverified)) + "\n")
	}

	// Add install command suggestion if anything is missing
	if result.Errors > 0 || result.Warnings > 0 {
		if installCmd := GetInstallCommand(result); installCmd != "" {
			sb.WriteString("\n" + paint(ui.Heading, "To install missing packages, run:") + "\n")
			_, _ = fmt.Fprintf(&sb, "  %s\n", paint(ui.Value, installCmd))
		}
	}

	return sb.String()
}

func formatEnvironment(environment string, palette ui.Palette) string {
	lines := strings.Split(redact.Text(environment), "\n")
	for i, line := range lines {
		if line == "Build environment:" {
			lines[i] = palette.Text(ui.Heading, line)
		} else if prefix, value, ok := strings.Cut(line, "linker selected by CC: "); ok {
			lines[i] = prefix + "linker selected by CC: " + palette.Text(ui.Value, value)
		} else if key, value, ok := strings.Cut(line, "="); ok {
			lines[i] = palette.Text(ui.Muted, key+"=") + value
		}
	}
	return strings.Join(lines, "\n")
}
