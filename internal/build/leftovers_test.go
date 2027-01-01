package build

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hightemp/phvm/internal/core"
)

func rebuildFixture(t *testing.T, previous, candidate map[string]string, buildFiles []string) string {
	t.Helper()
	dirs := [2]string{t.TempDir(), t.TempDir()}
	for n, files := range []map[string]string{previous, candidate} {
		for name, content := range files {
			path := filepath.Join(dirs[n], filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(content), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	from, err := os.OpenRoot(dirs[0])
	if err != nil {
		t.Fatal(err)
	}
	defer from.Close()
	to, err := os.OpenRoot(dirs[1])
	if err != nil {
		t.Fatal(err)
	}
	defer to.Close()
	metadata := core.NewMetadata("8.4.1")
	metadata.BuildFiles = buildFiles
	leftovers, err := newBuildLeftovers(from, to, metadata)
	if err != nil {
		t.Fatal(err)
	}
	if err := copyPreviousFiles(from, to, ".", leftovers); err != nil {
		t.Fatal(err)
	}
	return dirs[1]
}

func TestRebuildDropsModulesOfPreviousBuild(t *testing.T) {
	previous := map[string]string{
		"bin/php.exe": "old", "bin/php-cgi.exe": "old", "bin/composer.bat": "user",
		"ext/php_openssl.dll": "old", "ext/php_curl.dll": "old", "ext/php_opcache.dll": "old", "ext/php_mine.dll": "user", "ext/php_redis.dll": "pecl",
		"etc/php.ini":                        "user",
		"etc/conf.d/10-openssl.ini":          "extension=php_openssl.dll\r\n",
		"etc/conf.d/20-curl.ini":             "extension=php_curl.dll\r\ncurl.cainfo=C:\\ca.pem\r\n",
		"etc/conf.d/00-opcache.ini":          "zend_extension=php_opcache.dll\r\n",
		"etc/conf.d/20-mine.ini":             "extension=php_mine.dll\r\n",
		"etc/conf.d/20-redis.ini":            "; Extension redis\nextension=\"C:/phvm/ext/php_redis.dll\"\n",
		"etc/conf.d/20-sockets.ini.disabled": "extension=php_sockets.dll\r\n",
		"ext/php_sockets.dll":                "old",
	}
	candidate := map[string]string{"bin/php.exe": "new", "ext/php_opcache.dll": "new", "etc/php.ini": "default", "etc/conf.d/00-opcache.ini": "zend_extension=php_opcache.dll\r\n"}
	recorded := []string{"bin/php.exe", "bin/php-cgi.exe", "ext/php_openssl.dll", "ext/php_curl.dll", "ext/php_opcache.dll", "ext/php_sockets.dll"}
	dir := rebuildFixture(t, previous, candidate, recorded)
	for name, want := range map[string]string{
		"bin/php.exe": "new", "bin/php-cgi.exe": "", "bin/composer.bat": "user", "ext/php_openssl.dll": "", "ext/php_curl.dll": "", "ext/php_sockets.dll": "",
		"ext/php_opcache.dll": "new", "ext/php_mine.dll": "user", "ext/php_redis.dll": "pecl", "etc/php.ini": "user",
		"etc/conf.d/10-openssl.ini": "", "etc/conf.d/20-curl.ini": "", "etc/conf.d/20-sockets.ini.disabled": "",
		"etc/conf.d/20-curl.ini.old": previous["etc/conf.d/20-curl.ini"], "etc/conf.d/00-opcache.ini": candidate["etc/conf.d/00-opcache.ini"],
		"etc/conf.d/20-mine.ini": previous["etc/conf.d/20-mine.ini"], "etc/conf.d/20-redis.ini": previous["etc/conf.d/20-redis.ini"],
	} {
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
		if want == "" && !os.IsNotExist(err) || string(data) != want {
			t.Errorf("%s = %q, %v; want %q", name, data, err, want)
		}
	}
}

func TestRebuildRecognizesModulesWithoutRecordedList(t *testing.T) {
	const opcache = "lib/php/extensions/no-debug-non-zts-1/opcache.so"
	dir := rebuildFixture(t, map[string]string{
		"ext/php_openssl.dll": "old", "etc/conf.d/10-openssl.ini": "extension=php_openssl.dll\r\n",
		opcache: "old", "etc/conf.d/10-opcache.ini": opcacheHeader + "\nzend_extension=\"/x/opcache.so\"\n",
		"ext/php_mine.dll": "user", "etc/conf.d/20-mine.ini": "; my module\nextension=php_mine.dll\n",
	}, nil, nil)
	for name, kept := range map[string]bool{"ext/php_openssl.dll": false, "etc/conf.d/10-openssl.ini": false, opcache: false, "etc/conf.d/10-opcache.ini": false, "ext/php_mine.dll": true, "etc/conf.d/20-mine.ini": true} {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(name))); (err == nil) != kept {
			t.Errorf("%s kept=%v", name, err == nil)
		}
	}
}

func TestBuildFilesExcludeHeadersAndConfiguration(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"bin/php", "ext/php_curl.dll", "include/php/main/php.h", "SDK/include/a.h", "php/man/x", "etc/php.ini"} {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	files, err := listBuildFiles(dir)
	if err != nil || strings.Join(files, " ") != "bin/php ext/php_curl.dll" {
		t.Errorf("files = %v, %v", files, err)
	}
}
