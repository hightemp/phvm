package winbuild

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/hightemp/phvm/internal/configure"
	"github.com/hightemp/phvm/internal/fsutil"
)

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
	return filepath.Join(source, "x64", "Release", "php_"+module+".dll"), flags, nil
}
