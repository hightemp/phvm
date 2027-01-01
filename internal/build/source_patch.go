package build

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"

	"github.com/hightemp/phvm/internal/fsutil"
)

type sourceEdit struct{ file, old, new string }

// legacyEdits adapt PHP 8.0 and older to current system libraries.
var legacyEdits = []sourceEdit{
	// Recent libxml2 releases no longer publish this macro.
	{"ext/libxml/libxml.c", " ATTRIBUTE_UNUSED", ""},
	// ICU 70 changed the type returned by this virtual operator.
	{"ext/intl/breakiterator/codepointiterator_internal.h", "\nnamespace PHP {", "\n" + icuBool + "\nnamespace PHP {"},
	{"ext/intl/breakiterator/codepointiterator_internal.h", "virtual UBool operator==(", "virtual PHVM_ICU_BOOL operator==("},
	{"ext/intl/breakiterator/codepointiterator_internal.cpp", "UBool CodePointBreakIterator::operator==(", "PHVM_ICU_BOOL CodePointBreakIterator::operator==("},
}

const icuBool = `#if U_ICU_VERSION_MAJOR_NUM >= 70
#define PHVM_ICU_BOOL bool
#else
#define PHVM_ICU_BOOL UBool
#endif
`

// gmpEdit lets PHP 5.6 find gmp.h in the multiarch directory of Debian, as
// later branches do.
var gmpEdit = sourceEdit{"configure",
	"    test -f $i/include/gmp.h && GMP_DIR=$i && break\n",
	"    test -f $i/include/gmp.h && GMP_DIR=$i && break\n    test -f $i/include/`$CC -dumpmachine`/gmp.h && GMP_DIR=$i && break\n"}

// patchSource adapts unmaintained branches to current system libraries.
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
	edits := legacyEdits
	if major < 7 {
		edits = append([]sourceEdit{gmpEdit}, edits...)
	}
	for _, edit := range edits {
		if err := applyEdit(root, edit); err != nil {
			return err
		}
	}
	if needsICUConfig(version) {
		return fsutil.AtomicWriteRoot(root, icuConfigName, []byte(icuConfig), 0700)
	}
	return nil
}

// applyEdit ignores an absent file or text: branches differ in details.
func applyEdit(root *os.Root, edit sourceEdit) error {
	name := filepath.FromSlash(edit.file)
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
	updated := bytes.ReplaceAll(data, []byte(edit.old), []byte(edit.new))
	if bytes.Equal(updated, data) {
		return nil
	}
	return fsutil.AtomicWriteRoot(root, name, updated, info.Mode().Perm())
}
