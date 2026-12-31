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
	VS     int
	Flags  []string
	libs   []archive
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

// NewPlan derives Windows options without passing Unix-only flags to configure.js.
func NewPlan(version, profile string, config, explicit []string) (Plan, error) {
	v, err := core.ParseVersion(version)
	if err != nil || v.Major != 8 || v.Minor < 2 || v.Minor > 6 {
		return Plan{}, fmt.Errorf("native Windows builds support PHP 8.2 through 8.6 x64")
	}
	p := Plan{Series: fmt.Sprintf("8.%d", v.Minor), VS: 16}
	if v.Minor >= 4 {
		p.VS = 17
	}
	if v.Minor >= 6 {
		p.VS = 18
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
			"--with-readline")
		if v.Minor < 5 {
			flags = append(flags, "--enable-opcache")
		}
		if profile == "full" {
			flags = append(flags, "--with-gd", "--enable-intl", "--with-gettext",
				"--with-gmp", "--with-mysqlnd", "--with-pdo-mysql", "--with-pdo-pgsql",
				"--with-sodium", "--with-xsl", "--enable-zip")
		}
	default:
		return Plan{}, fmt.Errorf("unknown build profile %q", profile)
	}
	overrides, err := translate(append(slices.Clone(config), explicit...))
	if err != nil {
		return Plan{}, err
	}
	p.Flags = configure.Merge(flags, overrides)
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
		url := fmt.Sprintf("https://downloads.php.net/~windows/php-sdk/deps/vs%d/x64/%s", p.VS, name)
		p.libs = append(p.libs, archive{Name: name, SHA256: fields[1], URL: url})
	}
	return p, nil
}

// Include transitive native dependencies. A plain minimal CLI needs only
// the SDK; adding e.g. bcmath must not pull in OpenSSL or ICU.
var libraryFeatures = map[string]string{
	"ICU": "intl", "libbzip2": "bz2 zip", "libintl": "gettext", "mpir": "gmp",
	"libonig": "mbregex", "wineditline": "readline", "sqlite3": "sqlite3 pdo-sqlite",
	"libzip": "zip", "libsodium": "sodium", "libxslt": "xsl", "libxml2": "libxml xsl soap",
	"libiconv": "iconv libxml xsl gettext", "liblzma": "libxml xsl zip",
	"libcurl": "curl", "libssh2": "curl", "nghttp2": "curl", "brotli": "curl gd",
	"libzstd": "curl zip", "openssl": "openssl curl pdo-pgsql pgsql zip",
	"libpq": "pdo-pgsql pgsql", "openldap": "pdo-pgsql pgsql", "libsasl": "pdo-pgsql pgsql",
	"libpng": "gd", "libwebp": "gd", "libavif": "gd", "libjpeg-turbo": "gd",
	"libxpm": "gd", "freetype": "gd", "zlib": "zlib zip curl libxml gd pdo-pgsql pgsql",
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
