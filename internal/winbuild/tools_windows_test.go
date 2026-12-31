package winbuild

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/hightemp/phvm/internal/remote"
)

type unsignedInstaller struct{}

func (unsignedInstaller) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.String() != "https://aka.ms/vs/17/release/vs_buildtools.exe" {
		return nil, fmt.Errorf("unexpected request %s", req.URL)
	}
	const data = "unsigned test fixture"
	return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(data)), ContentLength: int64(len(data)), Request: req}, nil
}

func TestRefuseUnsignedBuildTools(t *testing.T) {
	if runtime.GOARCH != "amd64" {
		t.Skip("requires the Windows x64 builder")
	}
	t.Run("default", checkUnsignedInstaller)
	t.Run("incompatible inherited PowerShell module", func(t *testing.T) {
		// A module for another PowerShell edition can be discovered by
		// Windows PowerShell, but its assembly cannot be loaded there.
		dir := t.TempDir()
		mod := filepath.Join(dir, "Microsoft.PowerShell.Security")
		if err := os.Mkdir(mod, 0700); err != nil {
			t.Fatal(err)
		}
		manifest := `@{
    ModuleVersion = '7.0.0'
    CmdletsToExport = 'Get-AuthenticodeSignature'
    RequiredAssemblies = 'UnavailableInWindowsPowerShell.dll'
}`
		if err := os.WriteFile(filepath.Join(mod, "Microsoft.PowerShell.Security.psd1"), []byte(manifest), 0600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PSModulePath", dir+";"+os.Getenv("PSModulePath"))
		checkUnsignedInstaller(t)
	})
}

func checkUnsignedInstaller(t *testing.T) {
	t.Helper()
	client := remote.NewClient(remote.ClientOptions{Transport: unsignedInstaller{}})
	plan, err := NewPlan("8.4", "minimal", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	err = plan.InstallTools(t.Context(), client)
	if err == nil || !strings.Contains(err.Error(), "Authenticode verification failed") {
		t.Fatalf("expected rejection before launching the installer, got %v", err)
	}
}
