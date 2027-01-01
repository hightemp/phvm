package winbuild

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/hightemp/phvm/internal/configure"
	"github.com/hightemp/phvm/internal/fsutil"
	"github.com/hightemp/phvm/internal/log"
)

var (
	importLibrary  = regexp.MustCompile(`^php_(\w+)\.lib$`)
	declaredModule = regexp.MustCompile(`(?m)^PHP_(\w+)=`)
)

// declareModules tells configure.js about installed extensions whose import
// libraries were added to the SDK. Upstream writes this list only for modules
// built together with PHP, so dependent packages would not link to the others.
func declareModules(devel, current string) error {
	root, err := os.OpenRoot(devel)
	if err != nil {
		return err
	}
	defer root.Close()
	list := filepath.Join("script", "ext_deps.js")
	data, err := root.ReadFile(list)
	if err != nil {
		return err
	}
	known := map[string]bool{strings.ToUpper(current): true}
	for _, match := range declaredModule.FindAllSubmatch(data, -1) {
		known[string(match[1])] = true
	}
	libraries, err := fs.ReadDir(root.FS(), "lib")
	if err != nil {
		return err
	}
	for _, entry := range libraries {
		match := importLibrary.FindStringSubmatch(entry.Name())
		if match == nil || known[strings.ToUpper(match[1])] {
			continue
		}
		name := strings.ToUpper(match[1])
		data = fmt.Appendf(data, "\r\nPHP_%s=true;\r\nPHP_%s_SHARED=true;\r\n", name, name)
	}
	return fsutil.AtomicWriteRoot(root, list, data, 0600)
}

// HeaderStage is the directory in the package source that receives an include
// tree with the headers it installs for other extensions.
const HeaderStage = "phvm-headers"

// BuildExtension compiles an extracted PECL package with the SDK of an
// installed PHP. source must be a direct child of a NewWorkDir directory
// already populated by Fetch. It returns the DLL path and configure arguments.
func (p Plan) BuildExtension(ctx context.Context, devel, source, module string, custom []string, jobs int, output io.Writer) (string, []string, error) {
	options, err := sourceOptions(source, "config*.w32")
	if err != nil {
		return "", nil, err
	}
	if len(options) == 0 {
		return "", nil, fmt.Errorf("extension %s does not support Windows: no usable config.w32 in the package", module)
	}
	flags := []string{"--with-mp=" + strconv.Itoa(jobs), `--with-php-build=..\deps`}
	for _, flag := range custom {
		match := switchPattern.FindStringSubmatch(flag)
		if match == nil {
			return "", nil, fmt.Errorf("unsupported Windows configure argument %q: use a feature switch", flag)
		}
		if kind, name, _ := strings.Cut(configure.Key(flag), ":"); options[name] != kind {
			return "", nil, fmt.Errorf("extension %s has no Windows configure option %q", module, flag)
		}
	}
	for _, name := range []string{module, strings.ReplaceAll(module, "_", "-")} {
		if kind := options[name]; kind != "" {
			flags = append(flags, "--"+kind+"-"+name)
			break
		}
	}
	flags = configure.Merge(flags, custom)

	// phpize.js does not quote its own path: run it from a simple copy.
	work := filepath.Dir(source)
	if err := fsutil.CopyDir(devel, filepath.Join(work, "devel")); err != nil {
		return "", nil, fmt.Errorf("copy PHP SDK: %w", err)
	}
	if err := declareModules(filepath.Join(work, "devel"), module); err != nil {
		return "", nil, fmt.Errorf("prepare PHP SDK: %w", err)
	}
	if err := os.MkdirAll(filepath.Join(work, "deps"), 0700); err != nil {
		return "", nil, err
	}
	vc, err := p.findTools(ctx)
	if err != nil {
		return "", nil, err
	}
	configured, err := p.configure(ctx, vc, source, "call ..\\devel\\phpize.bat || exit /b 1\r\n", flags, output)
	if err != nil {
		return "", nil, err
	}
	enabled := false
	for _, match := range enabledModule.FindAllSubmatch(configured, -1) {
		enabled = enabled || strings.EqualFold(string(match[1]), module)
	}
	if !enabled {
		return "", nil, fmt.Errorf("configure did not enable extension %s; a library or a required PHP module is missing", module)
	}
	if err := p.run(ctx, vc, source, "nmake /NOLOGO || exit /b 3\r\n", output); err != nil {
		return "", nil, err
	}
	// Only other extensions need headers, and some packages declare them wrongly.
	headers := "mkdir " + HeaderStage + "\\lib\r\ncopy /y x64\\Release\\php_" + module + ".lib " + HeaderStage + "\\lib >nul\r\nnmake /NOLOGO build-headers BUILD_DIR_DEV=" + HeaderStage + " || exit /b 3\r\n"
	if err := p.run(ctx, vc, source, headers, output); err != nil {
		if ctx.Err() != nil {
			return "", nil, ctx.Err()
		}
		log.Warn("Extension %s was built, but its headers could not be collected", module)
	}
	return filepath.Join(source, "x64", "Release", "php_"+module+".dll"), flags, nil
}
