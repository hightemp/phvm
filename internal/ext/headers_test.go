package ext

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hightemp/phvm/internal/core"
)

func TestReinstallKeepsUserSettingsInExtensionIni(t *testing.T) {
	p := installationFixture(t, "printf fixture > modules/http.so", "printf '[PHP Modules]\\nhttp\\n'")
	if err := installHTTP(context.Background(), t, p); err != nil {
		t.Fatal(err)
	}
	ini := filepath.Join(p.VersionConfD("8.3.30"), "20-pecl_http.ini")
	before, err := os.ReadFile(ini)
	if err != nil {
		t.Fatal(err)
	}
	const settings = "; mine\r\nhttp.etag.mode = sha1\n"
	want := settings + string(before)
	if err := os.WriteFile(ini, []byte(want), 0600); err != nil {
		t.Fatal(err)
	}
	if err := installHTTP(context.Background(), t, p); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(ini); err != nil || string(got) != want {
		t.Errorf("settings changed: %q %v", got, err)
	}
	// A disabled extension is enabled again with the same settings.
	if err := Disable(p, "8.3.30", "http"); err != nil {
		t.Fatal(err)
	}
	if err := installHTTP(context.Background(), t, p); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(ini); err != nil || string(got) != want {
		t.Errorf("settings of a disabled extension changed: %q %v", got, err)
	}
	if _, err := os.Stat(ini + ".disabled"); !os.IsNotExist(err) {
		t.Error("disabled copy left behind")
	}
}

func TestReplaceLoaderChangesOnlyTheDirective(t *testing.T) {
	got := string(replaceLoader([]byte("; extension=old.so\n zend_extension = old.so ; note\r\nxdebug.mode=debug"), []byte("; Extension x\nextension=\"/new.so\"\n")))
	if want := "; extension=old.so\nextension=\"/new.so\"\r\nxdebug.mode=debug"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestExtensionHeadersArePublishedOwnedAndRemoved(t *testing.T) {
	p := installationFixture(t, "", "printf '[PHP Modules]\\nhttp\\n'")
	version := p.VersionDir("8.3.30")
	include := filepath.Join(version, "include", "php")
	extDir := filepath.Join(version, "lib", "extensions")
	writeScript(t, filepath.Join(p.VersionBin("8.3.30"), "php-config"), "case \"$1\" in --include-dir) printf '%s' "+shellLiteral(include)+";; *) printf '%s' "+shellLiteral(extDir)+";; esac")
	tools := t.TempDir()
	writeScript(t, filepath.Join(tools, "make"), `if [ "$1" = install-headers ]; then
  for a in "$@"; do case "$a" in phpincludedir=*) d=${a#*=};; esac; done
  mkdir -p "$d/ext/http/src" "$d/main"; printf x > "$d/ext/http/src/deep.h"; printf "$HEADER" > "$d/ext/http/php_http.h"; printf bad > "$d/main/php.h"
  printf foreign-new > "$d/ext/http/foreign.h"
else
  mkdir -p modules; printf fixture > modules/http.so; printf 'INSTALL_HEADERS = ext/http/php_http.h\n' > Makefile
fi`)
	t.Setenv("PATH", tools+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("HEADER", "one")
	foreign := filepath.Join(include, "ext", "http", "foreign.h")
	if err := os.MkdirAll(filepath.Dir(foreign), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(foreign, []byte("foreign-old"), 0600); err != nil {
		t.Fatal(err)
	}
	header := filepath.Join(include, "ext", "http", "php_http.h")
	for _, content := range []string{"one", "two"} {
		t.Setenv("HEADER", content)
		if err := installHTTP(context.Background(), t, p); err != nil {
			t.Fatal(err)
		}
		if data, err := os.ReadFile(header); err != nil || string(data) != content {
			t.Errorf("header = %q, %v", data, err)
		}
	}
	if data, _ := os.ReadFile(foreign); string(data) != "foreign-old" {
		t.Errorf("foreign header replaced: %q", data)
	}
	if _, err := os.Stat(filepath.Join(include, "main", "php.h")); !os.IsNotExist(err) {
		t.Error("extension replaced a PHP header")
	}
	if err := NewInstaller(p, nil).Uninstall(context.Background(), "http", "8.3.30"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(header); !os.IsNotExist(err) {
		t.Error("owned header survived uninstall")
	}
	if _, err := os.Stat(foreign); err != nil {
		t.Error("foreign header removed")
	}
	if _, err := os.Stat(filepath.Join(include, "ext", "http", "src")); !os.IsNotExist(err) {
		t.Error("empty header directory remains")
	}
}

func writeScript(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0755); err != nil {
		t.Fatal(err)
	}
}

func TestOrderedIniLoadsAfterRelatedModules(t *testing.T) {
	entry := func(module, file string) *inventoryEntry {
		return &inventoryEntry{Extension: Extension{Module: module}, files: []loadingFile{{name: file}}}
	}
	i := &inventory{entries: map[string]*inventoryEntry{
		"msgpack": entry("msgpack", "20-msgpack.ini"), "igbinary": entry("igbinary", "20-igbinary.ini"),
		"raphf": entry("raphf", "21-raphf.ini"), "custom": entry("custom", "zz.ini"),
	}}
	for _, tt := range []struct {
		name, module, want string
		related            []string
	}{
		{"20-memcached.ini", "memcached", "21-memcached.ini", []string{"igbinary", "msgpack"}},
		{"20-redis.ini", "redis", "20-redis.ini", flagModules([]string{"--enable-redis-igbinary"})},
		{"20-pecl_http.ini", "http", "22-pecl_http.ini", []string{"raphf", "hash"}},
		{"20-redis.ini", "redis", "20-redis.ini", []string{"custom"}},
		{"my.ini", "redis", "my.ini", []string{"raphf"}},
		{"20-memcached.ini", "memcached", "20-memcached.ini", flagModules([]string{"--enable-memcached-msgpack=no"})},
	} {
		if got := i.orderedIni(tt.name, tt.module, tt.related); got != tt.want {
			t.Errorf("%s with %v: got %s, want %s", tt.name, tt.related, got, tt.want)
		}
	}
}

func TestListUsesConfigurationOfSelectedPHP(t *testing.T) {
	p := extensionFixture(t)
	extDir := filepath.Join(p.VersionDir("8.3.30"), "lib", "extensions")
	writeExtensionFile(t, p, "20-redis.ini", "extension=redis.so\n")
	if err := os.WriteFile(filepath.Join(extDir, "redis.so"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PHPRC", "/other")
	t.Setenv("PHP_INI_SCAN_DIR", "/other/conf.d")
	etc := p.VersionEtc("8.3.30")
	writeScript(t, filepath.Join(p.VersionBin("8.3.30"), core.PHPBinary()), `[ "$PHPRC" = `+shellLiteral(etc)+` ] && [ "$PHP_INI_SCAN_DIR" = `+shellLiteral(filepath.Join(etc, "conf.d"))+` ] || exit 9
case "$*" in
*-r*) printf 'PHP Warning:  noise\nphvm-extension-dir:%s' `+shellLiteral(extDir)+`;;
*) [ "$1" = -n ] || echo "PHP Warning:  PHP Startup: redis: Unable to initialize module" >&2; printf '[PHP Modules]\nCore\n';;
esac`)
	if reason := loadFailure([]byte("PHP Warning:  Cannot load module \"redis\" because required module \"igbinary\" is not loaded in Unknown on line 0\n"), "redis"); !strings.Contains(reason, "igbinary") {
		t.Errorf("missing dependency is not explained: %q", reason)
	}
	extensions, err := ListInstalled(p, "8.3.30")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range extensions {
		if e.Name == "redis" {
			if e.State != "broken" || !strings.Contains(e.Problem, "Unable to initialize module") {
				t.Errorf("reason missing: %+v", e)
			}
			return
		}
	}
	t.Error("redis missing")
}
