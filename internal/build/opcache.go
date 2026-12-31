package build

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/hightemp/phvm/internal/core"
	"github.com/hightemp/phvm/internal/fsutil"
	"github.com/hightemp/phvm/internal/toolchain"
)

const (
	opcacheIni    = "10-opcache.ini"
	opcacheHeader = "; OPcache bundled with PHP, enabled by phvm"
)

// findOPcache returns the final path of a freshly built shared OPcache. PHP 8.5
// and later compile it in; Windows builds write their module ini separately.
func findOPcache(ctx context.Context, candidate, final, version string) (string, error) {
	var major, minor int
	if _, err := fmt.Sscanf(version, "%d.%d", &major, &minor); err != nil {
		return "", err
	}
	if runtime.GOOS == "windows" || major > 8 || major == 8 && minor >= 5 {
		return "", nil
	}
	env := toolchain.Current("PHPRC=", "PHP_INI_SCAN_DIR=")
	output, err := probePHP(ctx, env, filepath.Join(candidate, "bin", core.PHPBinary()), "-n", "-r", "echo PHP_EXTENSION_DIR;")
	if err != nil {
		return "", err
	}
	path := filepath.Join(strings.TrimSpace(string(output)), "opcache.so")
	rel, err := filepath.Rel(final, path)
	if err != nil || !filepath.IsLocal(rel) {
		return "", nil // The complete validation reports a foreign directory.
	}
	info, err := os.Lstat(filepath.Join(candidate, rel))
	if os.IsNotExist(err) || err == nil && !info.Mode().IsRegular() {
		return "", nil
	}
	return path, err
}

// enableOPcache writes the loading ini, as php.net packages do. It respects any
// loader kept from a previous installation, including a disabled one.
func enableOPcache(candidate, binary string) error {
	if binary == "" {
		return nil
	}
	if strings.ContainsAny(binary, "\r\n\"") {
		return fmt.Errorf("OPcache path cannot be represented in ini")
	}
	root, err := os.OpenRoot(filepath.Join(candidate, "etc"))
	if err != nil {
		return err
	}
	defer root.Close()
	loader := []byte(opcacheHeader + "\nzend_extension=\"" + binary + "\"\n")
	files := []string{"php.ini"}
	dir, err := root.Open("conf.d")
	if err != nil {
		return err
	}
	entries, err := dir.ReadDir(-1)
	_ = dir.Close()
	if err != nil {
		return err
	}
	for _, entry := range entries {
		files = append(files, filepath.Join("conf.d", entry.Name()))
	}
	for _, name := range files {
		if base := strings.TrimSuffix(name, ".disabled"); !strings.HasSuffix(base, ".ini") {
			continue
		}
		info, err := root.Lstat(name)
		if err != nil {
			return err
		}
		data, err := root.ReadFile(name)
		if err != nil {
			return err
		}
		if !loadsOPcache(data) {
			continue
		}
		if !bytes.HasPrefix(data, []byte(opcacheHeader+"\n")) {
			return nil // The user already manages the loader.
		}
		// A rebuild with another ABI, such as ZTS, changes the directory.
		_, rest, _ := bytes.Cut(data, []byte("\n"))
		if !loadsOPcache(bytes.SplitN(rest, []byte("\n"), 2)[0]) {
			return nil
		}
		_, settings, _ := bytes.Cut(rest, []byte("\n"))
		return fsutil.AtomicWriteRoot(root, name, append(loader, settings...), info.Mode().Perm())
	}
	return fsutil.AtomicWriteRoot(root, filepath.Join("conf.d", opcacheIni), loader, 0644)
}

func loadsOPcache(data []byte) bool {
	for line := range strings.Lines(string(data)) {
		key, value, ok := strings.Cut(line, "=")
		if !ok || !strings.EqualFold(strings.TrimSpace(key), "zend_extension") {
			continue
		}
		value, _, _ = strings.Cut(value, ";")
		value = strings.Trim(strings.TrimSpace(value), `"'`)
		if name := strings.ToLower(filepath.Base(value)); name == "opcache" || name == "opcache.so" {
			return true
		}
	}
	return false
}
