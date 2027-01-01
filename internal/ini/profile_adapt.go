package ini

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/hightemp/phvm/internal/core"
	"github.com/hightemp/phvm/internal/ext"
	"github.com/hightemp/phvm/internal/fsutil"
	"github.com/hightemp/phvm/internal/process"
	"github.com/hightemp/phvm/internal/redact"
	"github.com/hightemp/phvm/internal/toolchain"
)

// versionPath matches a path inside any version directory of this root, with
// either path separator. Its first group is the version.
func versionPath(paths *core.Paths) (*regexp.Regexp, error) {
	versions, err := filepath.Abs(paths.Versions)
	if err != nil {
		return nil, err
	}
	parts := strings.Split(filepath.ToSlash(versions), "/")
	for n := range parts {
		parts[n] = regexp.QuoteMeta(parts[n])
	}
	pattern := strings.Join(parts, `[\\/]`) + `[\\/](\d+\.\d+\.\d+)`
	if runtime.GOOS == "windows" {
		pattern = "(?i)" + pattern
	}
	return regexp.Compile(pattern + `([\\/"';\s]|$)`)
}

func activeSetting(data []byte, name string) string {
	for line := range strings.Lines(string(data)) {
		if key, _, ok := strings.Cut(line, "="); ok && strings.EqualFold(strings.TrimSpace(key), name) {
			return strings.TrimRight(line, "\r\n")
		}
	}
	return ""
}

// keepExtensionDir carries extension_dir into a php.ini-only profile: modules of
// the selected PHP stay enabled in conf.d and may depend on it.
func keepExtensionDir(current, candidate *os.Root) error {
	old, err := current.ReadFile("php.ini")
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	line := activeSetting(old, "extension_dir")
	data, err := candidate.ReadFile("php.ini")
	if err != nil || line == "" || activeSetting(data, "extension_dir") != "" {
		return err
	}
	info, err := candidate.Lstat("php.ini")
	if err != nil {
		return err
	}
	// The beginning of the file is never inside a [PATH=] or [HOST=] section.
	return fsutil.AtomicWriteRoot(candidate, "php.ini", append([]byte(line+"\n"), data...), info.Mode().Perm())
}

// adaptToVersion replaces paths into other PHP versions, so that a profile does
// not depend on the version where it was saved.
func (m *ProfileManager) adaptToVersion(ctx context.Context, candidate *os.Root, version string) error {
	pattern, err := versionPath(m.paths)
	if err != nil {
		return err
	}
	foreign := func(text string) bool {
		for _, match := range pattern.FindAllStringSubmatch(text, -1) {
			if match[1] != version {
				return true
			}
		}
		return false
	}
	var target *targetPHP
	var missing []string
	entries, err := fs.ReadDir(candidate.FS(), "conf.d")
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	names := []string{"php.ini"}
	for _, entry := range entries {
		names = append(names, path.Join("conf.d", entry.Name()))
	}
	for _, name := range names {
		if !strings.HasSuffix(strings.TrimSuffix(name, ".disabled"), ".ini") {
			continue
		}
		file := filepath.FromSlash(name)
		data, err := candidate.ReadFile(file)
		if err != nil {
			return err
		}
		if !foreign(string(data)) {
			continue
		}
		if target == nil {
			if target, err = m.inspectTarget(ctx, version); err != nil {
				return err
			}
		}
		var out strings.Builder
		for line := range strings.Lines(string(data)) {
			libraries := ext.ConfigurationLibraries([]byte(line))
			if !foreign(line) || len(libraries) == 0 {
				out.WriteString(pattern.ReplaceAllStringFunc(line, func(match string) string {
					groups := pattern.FindStringSubmatch(match)
					return strings.TrimSuffix(match, groups[1]+groups[2]) + version + groups[2]
				}))
				continue
			}
			library := libraries[0]
			module := strings.TrimPrefix(strings.TrimSuffix(library, path.Ext(library)), "php_")
			key, _, _ := strings.Cut(line, "=")
			ending := line[len(strings.TrimRight(line, "\r\n")):]
			switch {
			case target.builtin[strings.ToLower(module)]:
				out.WriteString("; " + module + " is built into PHP " + version + ending)
			case target.modules[library]:
				out.WriteString(strings.TrimRight(key, " \t") + "=\"" + filepath.ToSlash(filepath.Join(target.extensionDir, library)) + "\"" + ending)
			default:
				if !strings.HasSuffix(name, ".disabled") {
					missing = append(missing, module)
				}
				out.WriteString(line)
			}
		}
		info, err := candidate.Lstat(file)
		if err != nil {
			return err
		}
		if err := fsutil.AtomicWriteRoot(candidate, file, []byte(out.String()), info.Mode().Perm()); err != nil {
			return err
		}
	}
	if len(missing) > 0 {
		slices.Sort(missing)
		missing = slices.Compact(missing)
		return fmt.Errorf("the profile was saved on another PHP and loads %s, which PHP %s does not have; run phvm ext install %s --php %s and retry", strings.Join(missing, ", "), version, missing[0], version)
	}
	return nil
}

type targetPHP struct {
	extensionDir     string
	builtin, modules map[string]bool
}

func (m *ProfileManager) inspectTarget(ctx context.Context, version string) (*targetPHP, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	php := filepath.Join(m.paths.VersionBin(version), core.PHPBinary())
	cmd := process.CommandContext(ctx, php, "-n", "-r", `echo PHP_EXTENSION_DIR, "\n", strtolower(implode("\n", array_merge(get_loaded_extensions(), get_loaded_extensions(true))));`)
	cmd.Env = []string(toolchain.Current("PHPRC=", "PHP_INI_SCAN_DIR="))
	cmd.WaitDelay = time.Second
	output, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("query modules of PHP %s: %w", version, redact.Error(err, ""))
	}
	lines := strings.Split(strings.ReplaceAll(strings.TrimSpace(string(output)), "\r\n", "\n"), "\n")
	target := &targetPHP{builtin: make(map[string]bool), modules: make(map[string]bool)}
	for _, name := range lines[1:] {
		target.builtin[strings.TrimPrefix(name, "zend ")] = true
	}
	// An official Windows build reports C:\php\ext wherever it is placed.
	target.extensionDir = lines[0]
	if rel, err := filepath.Rel(m.paths.VersionDir(version), target.extensionDir); err != nil || !filepath.IsLocal(rel) {
		target.extensionDir = filepath.Join(m.paths.VersionDir(version), "ext")
	}
	root, err := m.paths.OpenDataDir(target.extensionDir, false)
	if os.IsNotExist(err) {
		return target, nil
	}
	if err != nil {
		return nil, err
	}
	defer root.Close()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		target.modules[entry.Name()] = entry.Type().IsRegular()
	}
	return target, nil
}
