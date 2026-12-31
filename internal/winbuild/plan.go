// Package winbuild plans and provisions the native Windows PHP toolchain.
package winbuild

import (
	_ "embed"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/hightemp/phvm/internal/configure"
	"github.com/hightemp/phvm/internal/core"
)

// packages.lock pins selected archives from the official Windows SDK series:
// https://downloads.php.net/~windows/php-sdk/deps/series/packages-X.Y-vsNN-x64-staging.txt.
// Each record contains PHP branches, SHA256 and the exact archive name.
//
//go:embed packages.lock
var packages string

// SDKVersion is the pinned revision of php-sdk-binary-tools.
const SDKVersion = "php-sdk-2.9.0"

var sdk = archive{
	Name:   SDKVersion + ".zip",
	URL:    "https://codeload.github.com/php/php-sdk-binary-tools/zip/refs/tags/" + SDKVersion,
	SHA256: "a97e6d799211be1eea84e1f03d4c84231531edb545be570f07d6f326c155621f",
}

type archive struct {
	Name, URL, SHA256 string
}

// Plan identifies one compiler, PHP SDK and set of pinned library archives.
type Plan struct {
	Series string
	VS     int // Compiler generation: 14 is VC++ 2015, 18 is VS 2026.
	Flags  []string
	libs   []archive
}

// CRT names the compiler generation as php.net does: vc14, vc15, vs16 and later.
func (p Plan) CRT() string {
	if p.VS < 16 {
		return fmt.Sprintf("vc%d", p.VS)
	}
	return fmt.Sprintf("vs%d", p.VS)
}

// Only feature switches are accepted. Paths, build outputs, compiler and
// environment are owned by the driver. Never interpolate shell expressions.
var switchPattern = regexp.MustCompile(`^--(enable|disable|with|without)-([a-zA-Z0-9][a-zA-Z0-9_-]*)(=(yes|no|shared|static|mysqlnd|[0-9]+))?$`)

func translate(flags []string) ([]string, error) {
	out := make([]string, 0, len(flags))
	for _, f := range flags {
		match := switchPattern.FindStringSubmatch(f)
		if match == nil {
			return nil, fmt.Errorf("unsupported Windows configure argument %q: use a feature switch", f)
		}
		switch strings.ToLower(match[2]) {
		case "prefix", "php-build", "mp", "object-out-dir", "config-profile", "config-file-scan-dir", "config-file-path", "toolset", "pgi", "pgo", "analyzer", "debug", "debug-pack", "zts", "snapshot-build", "test-ini", "all", "all-shared":
			return nil, fmt.Errorf("configure option %s is managed by phvm on Windows", f)
		case "fpm", "pcntl", "sysvmsg", "sysvsem", "sysvshm", "pear":
			return nil, fmt.Errorf("configure option %s is unavailable on Windows", f)
		}
		switch match[2] {
		case "gd", "libxml", "xml", "simplexml", "dom":
			f = strings.NewReplacer("--enable-", "--with-", "--disable-", "--without-").Replace(f)
		case "zlib", "zip":
			f = strings.NewReplacer("--with-", "--enable-", "--without-", "--disable-").Replace(f)
		}
		out = append(out, f)
	}
	return out, nil
}

// Supports reports whether a PHP version or branch has a native Windows toolchain.
func Supports(version string) bool {
	v, err := core.ParseVersion(version)
	return err == nil && (v.Major == 7 && v.Minor <= 4 || v.Major == 8 && v.Minor <= 6)
}

// InstalledPlan restores the toolchain and libraries of an existing build from
// its recorded configure flags, for compiling extensions against it.
func InstalledPlan(version string, recorded []string) (Plan, error) {
	var features []string
	for _, flag := range recorded {
		name, _, _ := strings.Cut(flag, "=")
		switch name {
		case "--with-prefix", "--with-config-file-scan-dir", "--with-mp", "--disable-all", "--enable-cli", "--disable-zts":
		default:
			features = append(features, flag)
		}
	}
	return NewPlan(version, "minimal", nil, features)
}

// NewPlan derives Windows options without passing Unix-only flags to configure.js.
func NewPlan(version, profile string, config, explicit []string) (Plan, error) {
	v, err := core.ParseVersion(version)
	if err != nil {
		return Plan{}, err
	}
	if !Supports(version) {
		return Plan{}, fmt.Errorf("native Windows builds support PHP 7.0 through 8.6 x64")
	}
	// Two-digit branch number: 7.4 is 74.
	branch := v.Major*10 + v.Minor
	p := Plan{Series: fmt.Sprintf("%d.%d", v.Major, v.Minor), VS: 14}
	for _, step := range []struct{ since, vs int }{{72, 15}, {80, 16}, {84, 17}, {86, 18}} {
		if branch >= step.since {
			p.VS = step.vs
		}
	}
	if err := configure.ValidateManaged(append(slices.Clone(config), explicit...), false); err != nil {
		return Plan{}, err
	}
	flags := []string{"--disable-all", "--enable-cli", "--disable-zts"}
	switch profile {
	case "minimal":
	case "common", "full":
		flags = append(flags,
			"--enable-bcmath", "--enable-calendar", "--enable-ctype", "--enable-filter",
			"--enable-session", "--enable-tokenizer", "--enable-phar", "--enable-exif",
			"--enable-ftp", "--enable-mbstring", "--enable-mbregex", "--enable-shmop",
			"--enable-soap", "--enable-sockets", "--with-bz2", "--with-curl",
			"--with-openssl", "--enable-zlib", "--with-libxml", "--with-xml",
			"--with-dom", "--with-simplexml", "--enable-xmlreader", "--enable-xmlwriter",
			"--with-iconv", "--enable-pdo", "--with-sqlite3", "--with-pdo-sqlite",
			"--enable-fileinfo")
		// These modules are always compiled in newer branches.
		if branch < 74 {
			flags = append(flags, "--enable-hash")
		}
		if branch < 80 {
			flags = append(flags, "--enable-json")
		}
		if branch >= 71 {
			flags = append(flags, "--with-readline")
		}
		if branch < 85 {
			flags = append(flags, "--enable-opcache")
		}
		if profile == "full" {
			// --disable-all also turns off the GD codecs enabled upstream.
			flags = append(flags, "--with-gd", "--with-libwebp", "--enable-intl", "--with-gettext",
				"--with-gmp", "--with-mysqlnd", "--with-pdo-mysql", "--with-pdo-pgsql",
				"--with-xsl", "--enable-zip")
			if branch >= 72 {
				flags = append(flags, "--with-sodium")
			}
			if branch >= 81 {
				flags = append(flags, "--with-libavif")
			}
		}
	default:
		return Plan{}, fmt.Errorf("unknown build profile %q", profile)
	}
	overrides, err := translate(append(slices.Clone(config), explicit...))
	if err != nil {
		return Plan{}, err
	}
	p.Flags = configure.Merge(flags, defaultSwitches(v, configure.Merge(flags, overrides)), overrides)
	for line := range strings.Lines(packages) {
		fields := strings.Fields(line)
		if len(fields) != 3 {
			return Plan{}, fmt.Errorf("invalid Windows dependency lock entry")
		}
		if !slices.Contains(strings.Split(fields[0], ","), p.Series) {
			continue
		}
		name := fields[2]
		if !p.needs(name) {
			continue
		}
		url := fmt.Sprintf("https://downloads.php.net/~windows/php-sdk/deps/%s/x64/%s", p.CRT(), name)
		p.libs = append(p.libs, archive{Name: name, SHA256: fields[1], URL: url})
	}
	return p, nil
}

// defaultSwitches restores upstream defaults that --disable-all turns off
// although they are not extensions: JIT, compiler hardening and library checks.
func defaultSwitches(v *core.Version, flags []string) []string {
	branch := v.Major*10 + v.Minor
	out := []string{"--enable-security-flags"}
	if branch > 70 || v.Patch < 0 || v.Patch >= 12 { // Added in 7.0.12.
		out = append(out, "--with-pcre-jit")
	}
	opcache := branch >= 85 || configure.Enabled(flags, "opcache", false)
	if opcache && branch < 74 {
		out = append(out, "--enable-opcache-file")
	}
	if opcache && branch >= 80 {
		out = append(out, "--enable-opcache-jit")
	}
	if branch >= 81 {
		out = append(out, "--enable-vs-link-compat")
	}
	return out
}

// Include transitive native dependencies. A plain minimal CLI needs only
// the SDK; adding e.g. bcmath must not pull in OpenSSL or ICU.
var libraryFeatures = map[string]string{
	"ICU": "intl", "libbzip2": "bz2 zip", "libintl": "gettext enchant", "mpir": "gmp",
	"libonig": "mbregex", "wineditline": "readline", "sqlite3": "sqlite3 pdo-sqlite",
	"libzip": "zip", "libsodium": "sodium", "libxslt": "xsl", "libxml2": "libxml xsl soap",
	"libiconv": "iconv libxml xsl gettext gd enchant", "liblzma": "libxml xsl zip",
	"libcurl": "curl", "libssh2": "curl", "nghttp2": "curl", "brotli": "curl gd",
	"libzstd": "curl zip", "openssl": "openssl curl pdo-pgsql pgsql zip ldap snmp imap",
	"libpq": "pdo-pgsql pgsql", "openldap": "pdo-pgsql pgsql ldap", "libsasl": "pdo-pgsql pgsql ldap",
	"libpng": "gd", "libwebp": "gd", "libavif": "gd", "libjpeg": "gd", "libjpeg-turbo": "gd",
	"libheif": "heif", "libjxl": "jxl", "libultrahdr": "uhdr", "libtiff": "tiff",
	"libxpm": "gd", "freetype": "gd", "zlib": "zlib zip curl libxml gd pdo-pgsql pgsql",
	"libffi": "ffi", "libtidy": "tidy", "glib": "enchant", "libenchant": "enchant", "libenchant2": "enchant",
	"libargon2": "password-argon2", "liblmdb": "dba", "libqdbm": "dba", "net-snmp": "snmp",
	"c-client": "imap", "libmcrypt": "mcrypt", "fbclient": "pdo-firebird interbase",
}

func (p Plan) needs(name string) bool {
	for prefix, features := range libraryFeatures {
		if strings.HasPrefix(name, prefix+"-") {
			for _, feature := range strings.Fields(features) {
				if configure.Enabled(p.Flags, feature, false) {
					return true
				}
			}
			return false
		}
	}
	return false
}
