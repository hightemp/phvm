package winbuild

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/hightemp/phvm/internal/core"
	"github.com/hightemp/phvm/internal/process"
	"github.com/hightemp/phvm/internal/redact"
	"github.com/hightemp/phvm/internal/remote"
	"github.com/hightemp/phvm/internal/toolchain"
)

const testModule = "phvm_check"

var testModuleFiles = map[string]string{
	"config.w32": `ARG_ENABLE("phvm-check", "phvm self-test", "no");
if (PHP_PHVM_CHECK != "no") {
	EXTENSION("phvm_check", "phvm_check.c", true);
}
`,
	"phvm_check.c": `#include "php.h"
static zend_module_entry phvm_check_module_entry = {
	STANDARD_MODULE_HEADER, "phvm_check", NULL,
	NULL, NULL, NULL, NULL, NULL, "1.0.0", STANDARD_MODULE_PROPERTIES
};
ZEND_GET_MODULE(phvm_check)
`,
}

// ErrNoBuildTools means that the PHP SDK tools are not in the download cache.
var ErrNoBuildTools = errors.New("PHP SDK tools are not downloaded")

// TestExtension builds a tiny module with an installed SDK and loads it. It
// needs no downloads and changes nothing in the installation.
func (p Plan) TestExtension(ctx context.Context, paths *core.Paths, devel, php string) error {
	if _, err := os.Stat(paths.DownloadPath(sdk.Name)); err != nil {
		return ErrNoBuildTools
	}
	work, err := NewWorkDir()
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	p.libs = nil // Only the tools are needed, and they are already cached.
	if err := p.Fetch(ctx, paths, remote.DefaultClient, work); err != nil {
		return err
	}
	source := filepath.Join(work, testModule)
	if err := os.Mkdir(source, 0700); err != nil {
		return err
	}
	for name, content := range testModuleFiles {
		if err := os.WriteFile(filepath.Join(source, name), []byte(content), 0600); err != nil {
			return err
		}
	}
	var output bytes.Buffer
	dll, _, err := p.BuildExtension(ctx, devel, source, testModule, nil, 1, &output)
	if err != nil {
		lines := strings.Split(strings.TrimSpace(output.String()), "\n")
		return fmt.Errorf("build a test module: %w: %s", err, redact.Text(strings.Join(lines[max(0, len(lines)-5):], "\n")))
	}
	cmd := process.CommandContext(ctx, php, "-n", "-d", "extension="+core.QuoteIniPath(dll), "-m")
	cmd.Env = []string(toolchain.Current("PHPRC=", "PHP_INI_SCAN_DIR="))
	loaded, err := cmd.CombinedOutput()
	if err != nil || !bytes.Contains(loaded, []byte(testModule)) {
		return fmt.Errorf("load a test module: %v: %s", err, redact.Text(strings.TrimSpace(string(loaded))))
	}
	return nil
}
