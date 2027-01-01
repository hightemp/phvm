package ini

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hightemp/phvm/internal/core"
)

func adaptFixture(t *testing.T) *core.Paths {
	t.Helper()
	requirePOSIXPHPProbe(t)
	p := core.NewPaths(t.TempDir())
	if err := p.EnsureDirectories(); err != nil {
		t.Fatal(err)
	}
	for _, version := range []string{"8.5.14", "8.5.13"} {
		extDir := filepath.Join(p.VersionDir(version), "lib", "ext")
		writeProfileFile(t, filepath.Join(p.VersionBin(version), core.PHPBinary()), "#!/bin/sh\ncase \"$*\" in\n*PHP_EXTENSION_DIR*) printf '"+extDir+"\\ncore\\nzend opcache\\n';;\n*) printf phvm-ini-ok;;\nesac\n")
		if err := os.Chmod(filepath.Join(p.VersionBin(version), core.PHPBinary()), 0755); err != nil {
			t.Fatal(err)
		}
		writeProfileFile(t, filepath.Join(extDir, "redis.so"), "")
		writeProfileFile(t, p.VersionPhpIni(version), "memory_limit=128M\n")
		if err := os.MkdirAll(p.VersionConfD(version), 0755); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

func TestProfileOfAnotherVersionUsesOwnFiles(t *testing.T) {
	p := adaptFixture(t)
	old, target := p.VersionDir("8.5.14"), p.VersionDir("8.5.13")
	writeProfileFile(t, p.VersionPhpIni("8.5.14"), "opcache.file_cache="+old+"/cache\ninclude_path=\".:"+old+"/a:/srv/8.5.14/b\"\n")
	writeProfileFile(t, filepath.Join(p.VersionConfD("8.5.14"), "20-redis.ini"), "; mine\nextension = \""+old+"/lib/ext/redis.so\"\nredis.pconnect=1\n")
	writeProfileFile(t, filepath.Join(p.VersionConfD("8.5.14"), "10-opcache.ini"), "zend_extension="+old+"/lib/ext/opcache.so\n")
	writeProfileFile(t, filepath.Join(p.VersionConfD("8.5.14"), "20-apcu.ini.disabled"), "extension="+old+"/lib/ext/apcu.so\n")
	m := NewProfileManager(p)
	if err := m.Save("work", "8.5.14"); err != nil {
		t.Fatal(err)
	}
	if err := m.Apply("work", "8.5.13", false); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"php.ini":               "opcache.file_cache=" + target + "/cache\ninclude_path=\".:" + target + "/a:/srv/8.5.14/b\"\n",
		"conf.d/20-redis.ini":   "; mine\nextension=\"" + target + "/lib/ext/redis.so\"\nredis.pconnect=1\n",
		"conf.d/10-opcache.ini": "; opcache is built into PHP 8.5.13\n",
	} {
		if data, err := os.ReadFile(filepath.Join(target, "etc", filepath.FromSlash(name))); err != nil || string(data) != want {
			t.Errorf("%s = %q, %v; want %q", name, data, err, want)
		}
	}
	// The saved profile still fits its own version.
	if err := m.Apply("work", "8.5.14", false); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(old, "etc", "conf.d", "20-redis.ini")); err != nil || !strings.Contains(string(data), old+"/lib/ext/redis.so") {
		t.Errorf("own profile changed: %q %v", data, err)
	}
}

func TestProfileNamesMissingExtension(t *testing.T) {
	p := adaptFixture(t)
	writeProfileFile(t, filepath.Join(p.VersionConfD("8.5.14"), "20-xdebug.ini"), "zend_extension="+p.VersionDir("8.5.14")+"/lib/ext/xdebug.so\n")
	m := NewProfileManager(p)
	if err := m.Save("work", "8.5.14"); err != nil {
		t.Fatal(err)
	}
	before := configurationBytes(t, p.VersionEtc("8.5.13"))
	err := m.Apply("work", "8.5.13", false)
	if err == nil || !strings.Contains(err.Error(), "phvm ext install xdebug --php 8.5.13") {
		t.Errorf("error = %v", err)
	}
	if after := configurationBytes(t, p.VersionEtc("8.5.13")); len(after) != len(before) || after["php.ini"] != before["php.ini"] {
		t.Error("failed profile changed the configuration")
	}
}

func TestBuiltinProfileKeepsExtensionDir(t *testing.T) {
	requirePOSIXPHPProbe(t)
	p := profileFixture(t)
	writeProfileFile(t, p.VersionPhpIni("8.3.30"), ";extension_dir=\"x\"\nextension_dir = \"D:\\own\\ext\"\n")
	m := NewProfileManager(p)
	if err := m.CreateDefaultProfiles(); err != nil {
		t.Fatal(err)
	}
	if err := m.Apply("development", "8.3.30", false); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(p.VersionPhpIni("8.3.30")); err != nil || !strings.HasPrefix(string(data), "extension_dir = \"D:\\own\\ext\"\n") || !strings.Contains(string(data), "display_errors = On") {
		t.Errorf("php.ini = %q, %v", data, err)
	}
}
