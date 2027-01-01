package build

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/hightemp/phvm/internal/core"
	"github.com/hightemp/phvm/internal/ext"
	"github.com/hightemp/phvm/internal/fsutil"
	"github.com/hightemp/phvm/internal/log"
)

// listBuildFiles names programs and libraries produced by this build, so that a
// later rebuild can tell them from files added by the user. Headers and manuals
// are harmless and only make the list long.
func listBuildFiles(candidate string) ([]string, error) {
	root, err := os.OpenRoot(candidate)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	var files []string
	err = fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if name == "etc" || name == "include" || name == "SDK" || name == "php" {
				return fs.SkipDir
			}
			return nil
		}
		files = append(files, name)
		return nil
	})
	return files, err
}

// buildLeftovers decides which files of the replaced installation are outdated.
type buildLeftovers struct {
	files     map[string]bool // Slash-separated paths produced by the previous build.
	candidate *os.Root
}

func newBuildLeftovers(previous, candidate *os.Root, metadata *core.Metadata) (*buildLeftovers, error) {
	l := &buildLeftovers{files: make(map[string]bool), candidate: candidate}
	if metadata != nil && len(metadata.BuildFiles) > 0 {
		for _, name := range metadata.BuildFiles {
			l.files[name] = true
		}
		return l, nil
	}
	// Installations of phvm 1.3.1 and older have no list. Their bundled modules
	// are recognized by the loading ini that phvm generated.
	entries, err := fs.ReadDir(previous.FS(), "etc/conf.d")
	if err != nil {
		if os.IsNotExist(err) {
			return l, nil
		}
		return nil, err
	}
	for _, entry := range entries {
		name := path.Join("etc/conf.d", entry.Name())
		if !entry.Type().IsRegular() || !isIni(name) {
			continue
		}
		data, err := previous.ReadFile(filepath.FromSlash(name))
		if err != nil {
			return nil, err
		}
		if !generatedIni(data) {
			continue
		}
		for _, library := range ext.ConfigurationLibraries(data) {
			if strings.HasPrefix(library, "php_") {
				l.files["ext/"+library] = true
				continue
			}
			matches, err := fs.Glob(previous.FS(), "lib/php/extensions/*/"+library)
			if err != nil {
				return nil, err
			}
			for _, match := range matches {
				l.files[match] = true
			}
		}
	}
	return l, nil
}

func isIni(name string) bool {
	return strings.HasSuffix(strings.TrimSuffix(name, ".disabled"), ".ini")
}

// generatedIni recognizes an untouched loader of a bundled module.
func generatedIni(data []byte) bool {
	text := strings.ReplaceAll(strings.TrimSpace(string(data)), "\r\n", "\n")
	first, rest, _ := strings.Cut(text, "\n")
	if first == opcacheHeader {
		text = rest
	}
	return !strings.Contains(text, "\n") && len(ext.ConfigurationLibraries([]byte(text))) == 1 && (first == opcacheHeader || strings.Contains(text, "=php_"))
}

// outdated reports a file of the previous build that the new one does not have.
func (l *buildLeftovers) outdated(name string) bool {
	if !l.files[filepath.ToSlash(name)] {
		return false
	}
	_, err := l.candidate.Lstat(name)
	return os.IsNotExist(err)
}

// keepIni returns the name for a configuration file in the new installation. An
// untouched loader of a removed or built-in module is dropped; an edited one is
// kept under a name that PHP does not read.
func (l *buildLeftovers) keepIni(name string, data []byte) string {
	if filepath.Dir(name) != filepath.Join("etc", "conf.d") || !isIni(name) {
		return name
	}
	for _, library := range ext.ConfigurationLibraries(data) {
		for file := range l.files {
			if !fsutil.SameFileName(path.Base(file), library) || !l.outdated(filepath.FromSlash(file)) {
				continue
			}
			if generatedIni(data) {
				log.Info("The new build has no separate %s; removing %s", library, filepath.Base(name))
				return ""
			}
			log.Warn("The new build has no separate %s; its settings are kept in %s.old", library, name)
			return name + ".old"
		}
	}
	return name
}
