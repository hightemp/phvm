package build

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"

	"github.com/hightemp/phvm/internal/fsutil"
)

// patchSource adapts unmaintained branches to current system libraries.
// Recent libxml2 releases no longer publish the ATTRIBUTE_UNUSED macro, which
// ext/libxml uses up to PHP 8.0.
func patchSource(source, version string) error {
	var major, minor int
	if _, err := fmt.Sscanf(version, "%d.%d", &major, &minor); err != nil {
		return err
	}
	if major > 8 || major == 8 && minor > 0 {
		return nil
	}
	root, err := os.OpenRoot(source)
	if err != nil {
		return err
	}
	defer root.Close()
	name := filepath.Join("ext", "libxml", "libxml.c")
	info, err := root.Lstat(name)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", name)
	}
	data, err := root.ReadFile(name)
	if err != nil {
		return err
	}
	updated := bytes.ReplaceAll(data, []byte(" ATTRIBUTE_UNUSED"), nil)
	if bytes.Equal(updated, data) {
		return nil
	}
	return fsutil.AtomicWriteRoot(root, name, updated, info.Mode().Perm())
}
