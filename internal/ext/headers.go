package ext

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/hightemp/phvm/internal/fsutil"
	"github.com/hightemp/phvm/internal/log"
	"github.com/hightemp/phvm/internal/process"
	"github.com/hightemp/phvm/internal/winbuild"
)

var installedHeaders = regexp.MustCompile(`(?m)^INSTALL_HEADERS[ \t]*=[ \t]*\S`)

// stageHeaders collects headers that the package offers to other extensions.
func (i *Installer) stageHeaders(ctx context.Context, srcDir string) error {
	root, err := os.OpenRoot(srcDir)
	if err != nil {
		return err
	}
	makefile, err := root.ReadFile("Makefile")
	_ = root.Close()
	if os.IsNotExist(err) || err == nil && !installedHeaders.Match(makefile) {
		return nil
	}
	if err != nil {
		return err
	}
	stage := filepath.Join(srcDir, winbuild.HeaderStage, "include")
	if err := os.MkdirAll(stage, 0700); err != nil {
		return err
	}
	cmd := process.CommandContext(ctx, "make", "install-headers", "INSTALL_ROOT=", "phpincludedir="+stage)
	cmd.Dir = srcDir
	cmd.Env = []string(i.buildEnvironment)
	if i.logWriter != nil {
		cmd.Stdout = i.logWriter
		cmd.Stderr = i.logWriter
	}
	return cmd.Run()
}

// stagedHeaders reads the include tree and maps it into the installation.
func stagedHeaders(srcDir, phpDir, includeDir string) (map[string][]byte, error) {
	root, err := os.OpenRoot(filepath.Join(srcDir, winbuild.HeaderStage, "include"))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer root.Close()
	phpDir, err = filepath.Abs(phpDir)
	if err != nil {
		return nil, err
	}
	target, err := filepath.Rel(phpDir, includeDir)
	if err != nil || !filepath.IsLocal(target) || target == "." {
		return nil, fmt.Errorf("include directory must be inside selected PHP installation")
	}
	headers := make(map[string][]byte)
	// PHP keeps extension headers under ext; nothing else may be replaced.
	err = fs.WalkDir(root.FS(), "ext", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			if name == "ext" && os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if entry.IsDir() {
			return nil
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("extension header must be a regular file: %s", name)
		}
		data, err := root.ReadFile(filepath.FromSlash(name))
		if err != nil {
			return err
		}
		headers[filepath.Join(target, filepath.FromSlash(name))] = data
		return nil
	})
	if err != nil || len(headers) == 0 || runtime.GOOS != "windows" {
		return headers, err
	}
	// Dependent Windows extensions also link to the import library.
	stage, err := os.OpenRoot(filepath.Join(srcDir, winbuild.HeaderStage))
	if err != nil {
		return nil, err
	}
	defer stage.Close()
	libraries, err := fs.Glob(stage.FS(), "lib/php_*.lib")
	if err != nil {
		return nil, err
	}
	for _, name := range libraries {
		data, err := stage.ReadFile(filepath.FromSlash(name))
		if err != nil {
			return nil, err
		}
		headers[filepath.Join(filepath.Dir(target), filepath.FromSlash(name))] = data
	}
	return headers, nil
}

// headerChanges replaces headers owned by a package. Files that somebody else
// created or edited are left alone.
func (i *inventory) headerChanges(previous map[string]string, headers map[string][]byte) ([]fileChange, map[string]string, error) {
	var changes []fileChange
	published := make(map[string]string)
	for _, path := range slices.Sorted(maps.Keys(headers)) {
		data := headers[path]
		if err := regularPath(i.root, path); err != nil {
			return nil, nil, err
		}
		current, err := i.root.ReadFile(path)
		if err != nil && !os.IsNotExist(err) {
			return nil, nil, err
		}
		if err == nil && !bytes.Equal(current, data) && (previous[path] == "" || binaryHash(current) != previous[path]) {
			log.Warn("Keeping an existing header that does not belong to this extension: %s", path)
			continue
		}
		if err == nil && previous[path] == "" {
			continue // The same bytes, owned by PHP or by another package.
		}
		changes = append(changes, fileChange{path: path, data: data, mode: 0644})
		published[path] = binaryHash(data)
	}
	for _, path := range slices.Sorted(maps.Keys(previous)) {
		if _, ok := headers[path]; ok {
			continue
		}
		if err := regularPath(i.root, path); err != nil {
			return nil, nil, err
		}
		current, err := i.root.ReadFile(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		if binaryHash(current) != previous[path] {
			log.Warn("Keeping a changed extension header: %s", path)
			continue
		}
		changes = append(changes, fileChange{path: path, remove: true})
	}
	return changes, published, nil
}

// provideHeaders places headers of installed extensions next to the source:
// Windows build scripts look for them in sibling directories.
func (i *Installer) provideHeaders(phpDir, work, source string) error {
	dir := filepath.Join(phpDir, "SDK", "include", "ext")
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		target := filepath.Join(work, entry.Name())
		if !entry.IsDir() || entry.Name() == "devel" || entry.Name() == "deps" || fsutil.Exists(target) || strings.EqualFold(target, source) {
			continue
		}
		if err := fsutil.CopyDir(filepath.Join(dir, entry.Name()), target); err != nil {
			return fmt.Errorf("copy headers of extension %s: %w", entry.Name(), err)
		}
	}
	return nil
}

var flagWord = regexp.MustCompile(`[A-Za-z0-9_]+`)

// flagModules returns words of enabled feature switches: --enable-redis-igbinary
// names both modules. Words that are not installed modules are ignored later.
func flagModules(flags []string) []string {
	var names []string
	for _, flag := range flags {
		name, value, _ := strings.Cut(flag, "=")
		if value == "no" || !strings.HasPrefix(name, "--enable-") && !strings.HasPrefix(name, "--with-") {
			continue
		}
		names = append(names, flagWord.FindAllString(name, -1)[1:]...)
	}
	return names
}

var iniPriority = regexp.MustCompile(`^(\d+)-(.+)$`)

// orderedIni raises the numeric prefix until the file sorts after the files that
// load related modules. PHP reads conf.d in alphabetical order.
func (i *inventory) orderedIni(name, module string, related []string) string {
	for _, dependency := range related {
		e := i.entries[canonicalModule(dependency)]
		if e == nil || e.Module == module {
			continue
		}
		for _, file := range e.files {
			if name > file.name {
				continue
			}
			own, other := iniPriority.FindStringSubmatch(name), iniPriority.FindStringSubmatch(file.name)
			if own == nil || other == nil {
				continue // A custom name is the user's choice.
			}
			priority, err := strconv.Atoi(other[1])
			if err != nil || priority >= 98 {
				continue
			}
			name = fmt.Sprintf("%02d-%s", priority+1, own[2])
		}
	}
	return name
}

// replaceLoader updates only the loading directive of an existing ini.
func replaceLoader(current, generated []byte) []byte {
	directive := ""
	for line := range strings.Lines(string(generated)) {
		if len(loadingDirectives([]byte(line))) > 0 {
			directive = strings.TrimRight(line, "\r\n")
		}
	}
	var out strings.Builder
	for line := range strings.Lines(string(current)) {
		if len(loadingDirectives([]byte(line))) == 0 {
			out.WriteString(line)
			continue
		}
		out.WriteString(directive)
		out.WriteString(line[len(strings.TrimRight(line, "\r\n")):])
	}
	return []byte(out.String())
}
