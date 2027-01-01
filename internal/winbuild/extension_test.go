package winbuild

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDeclareModulesAddsOnlyInstalledExtensions(t *testing.T) {
	devel := t.TempDir()
	for name, content := range map[string]string{
		"script/ext_deps.js": "PHP_OPENSSL=true;\r\nPHP_OPENSSL_SHARED=true;\r\n",
		"lib/php8.lib":       "", "lib/php_openssl.lib": "", "lib/php_igbinary.lib": "", "lib/php_redis.lib": "",
	} {
		path := filepath.Join(devel, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := declareModules(devel, "redis"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(devel, "script", "ext_deps.js"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if strings.Count(text, "PHP_OPENSSL=") != 1 || !strings.Contains(text, "PHP_IGBINARY=true;\r\nPHP_IGBINARY_SHARED=true;") || strings.Contains(text, "REDIS") || strings.Contains(text, "PHP_8") {
		t.Errorf("ext_deps.js:\n%s", text)
	}
}
