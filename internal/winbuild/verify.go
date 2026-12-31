package winbuild

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/hightemp/phvm/internal/configure"
	"github.com/hightemp/phvm/internal/fsutil"
)

const placeholderPrefix = `C:\phvm-prefix`

var (
	sourceOption    = regexp.MustCompile(`ARG_(ENABLE|WITH)\(\s*['"]([\w-]+)['"]`)
	enabledModule   = regexp.MustCompile(`(?m)^\|\s+([\w-]+)\s+\|\s+(?:static|shared)\s+\|`)
	disabledWarning = regexp.MustCompile(`(?mi)^WARNING:\s*(?:static\s+)?([\w-]+).*\b(?:not enabled|not found|not supported|skipping)`)
)

func ascii(value string) bool {
	return !strings.ContainsFunc(value, func(r rune) bool { return r > '~' })
}

// sourceOptions lists the switches declared by a PHP or extension source tree.
func sourceOptions(source string, patterns ...string) (map[string]string, error) {
	root, err := os.OpenRoot(source)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	options := make(map[string]string)
	for _, pattern := range patterns {
		files, err := fs.Glob(root.FS(), pattern)
		if err != nil {
			return nil, err
		}
		for _, file := range files {
			data, err := root.ReadFile(filepath.FromSlash(file))
			if err != nil {
				return nil, err
			}
			for _, match := range sourceOption.FindAllSubmatch(data, -1) {
				options[string(match[2])] = strings.ToLower(string(match[1]))
			}
		}
	}
	return options, nil
}

// checkOptions rejects switches unknown to this php-src release. Branches
// before 7.3 ignore them without any message.
func checkOptions(source string, flags []string) error {
	options, err := sourceOptions(source, "ext/*/config*.w32", "sapi/*/config*.w32", "win32/build/config.w32", "win32/build/confutils.js")
	if err != nil {
		return err
	}
	for _, flag := range flags {
		if flag == "--disable-all" {
			continue
		}
		kind, name, _ := strings.Cut(configure.Key(flag), ":")
		if options[name] != kind {
			return fmt.Errorf("configure: option %q is not supported by this PHP version on Windows", flag)
		}
	}
	return nil
}

// checkConfigured compares requested features with configure's summary.
// configure.js only warns when a library is missing and still succeeds.
func checkConfigured(source string, output []byte, flags []string) error {
	enabled := make(map[string]bool)
	for _, match := range enabledModule.FindAllSubmatch(output, -1) {
		enabled[strings.ToLower(string(match[1]))] = true
	}
	warned := make(map[string]bool)
	for _, match := range disabledWarning.FindAllSubmatch(output, -1) {
		warned[strings.ToLower(string(match[1]))] = true
	}
	var missing []string
	for _, flag := range flags {
		_, name, ok := strings.Cut(configure.Key(flag), ":")
		if !ok || !configure.Enabled(flags, name, false) || slices.Contains(missing, name) {
			continue
		}
		module := strings.ReplaceAll(name, "-", "_")
		declared, err := filepath.Glob(filepath.Join(source, "ext", module, "config*.w32"))
		if err != nil {
			return err
		}
		if len(declared) > 0 && !enabled[module] || warned[strings.TrimPrefix(name, "password-")] {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("requested features were not enabled: %s; a library or a required module is missing", strings.Join(missing, ", "))
	}
	return nil
}

// embedPrefix replaces the placeholder with the UTF-8 installation path. PHP
// calls ANSI loader APIs, so the executable must also select the UTF-8 code page.
func embedPrefix(source, final string) error {
	root, err := os.OpenRoot(source)
	if err != nil {
		return err
	}
	defer root.Close()
	var escaped strings.Builder
	for _, b := range []byte(final) {
		switch {
		case b == '\\':
			escaped.WriteString(`\\`)
		case b > '~':
			fmt.Fprintf(&escaped, `\%03o`, b)
		default:
			escaped.WriteByte(b)
		}
	}
	marker := strings.ReplaceAll(placeholderPrefix, `\`, `\\`)
	const (
		codePage = `<activeCodePage xmlns="http://schemas.microsoft.com/SMI/2019/WindowsSettings">UTF-8</activeCodePage>`
		settings = "</windowsSettings>"
	)
	manifest := filepath.Join("win32", "build", "default.manifest")
	current, err := root.ReadFile(manifest)
	if err != nil {
		return err
	}
	// Older branches have no windowsSettings section.
	anchor, addition := "</assembly>", `<application xmlns="urn:schemas-microsoft-com:asm.v3"><windowsSettings>`+codePage+settings+"</application></assembly>"
	if bytes.Contains(current, []byte(settings)) {
		anchor, addition = settings, codePage+settings
	}
	for _, edit := range []struct{ file, old, new string }{
		{filepath.Join("main", "config.w32.h"), marker, escaped.String()},
		{manifest, anchor, addition},
	} {
		data, err := root.ReadFile(edit.file)
		if err != nil {
			return err
		}
		if !bytes.Contains(data, []byte(edit.old)) {
			return fmt.Errorf("unrecognized Windows build file %s", edit.file)
		}
		if err := fsutil.AtomicWriteRoot(root, edit.file, bytes.ReplaceAll(data, []byte(edit.old), []byte(edit.new)), 0600); err != nil {
			return err
		}
	}
	return nil
}
