package cli

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/hightemp/phvm/internal/core"
	"github.com/hightemp/phvm/internal/fsutil"
)

func TestDamagedVersionsAreListedAndRemovable(t *testing.T) {
	withoutConfigEnv(t)
	bin := buildTestCLI(t)
	p := seedInstalledVersions(t)
	if err := os.Remove(filepath.Join(p.VersionBin("8.2.30"), core.PHPBinary())); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.VersionMetadata("8.3.9"), []byte("{broken"), 0600); err != nil {
		t.Fatal(err)
	}
	code, out, diagnostics := commandStreams(t, bin, p, "ls")
	if code != 0 || !strings.Contains(out, "! 8.2.30 (current, damaged") || !strings.Contains(out, "! 8.3.9 (damaged") || !strings.Contains(out, "  8.4.5\n") {
		t.Errorf("ls: %d %q %q", code, out, diagnostics)
	}
	if code, _, diagnostics := commandStreams(t, bin, p, "current"); code == 0 || !strings.Contains(diagnostics, "phvm install 8.2.30 --force") {
		t.Errorf("current of a damaged version: %d %q", code, diagnostics)
	}
	for _, version := range []string{"8.3.9", "7.4.33"} {
		if code, _, diagnostics := commandStreams(t, bin, p, "uninstall", version); code != 0 {
			t.Errorf("uninstall %s: %q", version, diagnostics)
		}
	}
	if code, _, _ := commandStreams(t, bin, p, "uninstall", "8.2.30"); code == 0 {
		t.Error("damaged current version removed without --force")
	}
	if code, _, diagnostics := commandStreams(t, bin, p, "uninstall", "8.2.30", "--force"); code != 0 {
		t.Errorf("forced uninstall: %q", diagnostics)
	}
	for _, path := range []string{p.Current, p.VersionDir("8.2.30"), p.VersionDir("8.3.9")} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Errorf("%s remains", path)
		}
	}
	if code, _, _ := commandStreams(t, bin, p, "uninstall", "8.1.1"); code == 0 {
		t.Error("missing version removed")
	}
}

func TestUseRejectsPHPThatDoesNotStart(t *testing.T) {
	withoutConfigEnv(t)
	bin := buildTestCLI(t)
	p := seedInstalledVersions(t)
	php := filepath.Join(p.VersionBin("8.3.30"), core.PHPBinary())
	if err := os.Remove(php); err != nil {
		t.Fatal(err)
	}
	if err := core.NewAliasManager(p).Set("prod", "8.3"); err != nil {
		t.Fatal(err)
	}
	project := t.TempDir()
	if err := os.WriteFile(filepath.Join(project, ".php-version"), []byte("8.3\n"), 0600); err != nil {
		t.Fatal(err)
	}
	contents := map[string]string{"text": "not a program"}
	if runtime.GOOS != "windows" {
		contents = map[string]string{"not executable": "#!/bin/sh\nprintf 8.3.30\n", "fails": "#!/bin/sh\necho 'libx.so: cannot open' >&2\nexit 127\n", "other version": "#!/bin/sh\nprintf 8.1.2\n"}
	}
	for name, content := range contents {
		mode := os.FileMode(0755)
		if name == "not executable" {
			mode = 0644
		}
		_ = os.Remove(php)
		if err := os.WriteFile(php, []byte(content), mode); err != nil {
			t.Fatal(err)
		}
		for _, args := range [][]string{{"use", "8.3.30"}, {"use", "8.3"}, {"use", "prod"}, {"use"}} {
			cmd := exec.Command(bin, append([]string{"--phvm-dir", p.Root}, args...)...)
			cmd.Dir = project
			out, err := cmd.CombinedOutput()
			if err == nil || !strings.Contains(string(out), "8.3.30") && name != "not executable" {
				t.Errorf("%s: %v: err=%v %s", name, args, err, out)
			}
		}
	}
	if current, err := core.NewCurrentManager(p).Get(); err != nil || current != "8.2.30" {
		t.Errorf("current changed: %s %v", current, err)
	}
	if runtime.GOOS == "windows" {
		if err := core.NewCurrentManager(p).Set("8.3.30"); err != nil {
			t.Fatal(err)
		}
		for _, args := range [][]string{{"current"}, {"which", "php"}} {
			if code, _, _ := commandStreams(t, bin, p, args...); code == 0 {
				t.Errorf("%v accepts a text file", args)
			}
		}
	}
}

func TestUnknownSubcommandsFail(t *testing.T) {
	withoutConfigEnv(t)
	bin := buildTestCLI(t)
	p := core.NewPaths(t.TempDir())
	for _, args := range [][]string{{"ext", "instal", "redis"}, {"cache", "clearr"}, {"composer", "instal"}, {"ini", "profile", "aply"}, {"config", "shw"}, {"completion", "bsh"}} {
		code, out, diagnostics := commandStreams(t, bin, p, args...)
		if code == 0 || out != "" || !strings.Contains(diagnostics, "unknown command") {
			t.Errorf("%v: %d %q %q", args, code, out, diagnostics)
		}
	}
	if _, _, diagnostics := commandStreams(t, bin, p, "cache", "clearr"); !strings.Contains(diagnostics, "did you mean clear?") {
		t.Errorf("no suggestion: %q", diagnostics)
	}
	if code, out, _ := commandStreams(t, bin, p, "ext"); code != 0 || !strings.Contains(out, "list-remote") {
		t.Errorf("group help: %d %q", code, out)
	}
}

func TestReadOnlyCommandsDoNotWaitAndOthersSayWhy(t *testing.T) {
	withoutConfigEnv(t)
	bin := buildTestCLI(t)
	p := seedInstalledVersions(t)
	root, err := os.OpenRoot(p.Root)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	release, err := fsutil.AcquireRootLock(context.Background(), root, ".lock")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = release() }()
	for _, args := range [][]string{{"help", "install"}, {"completion", "bash"}, {"cache", "show"}, {"ext"}, {"__complete", "use", ""}} {
		start := time.Now()
		if code, _, diagnostics := commandStreams(t, bin, p, args...); code != 0 || time.Since(start) > 10*time.Second || strings.Contains(diagnostics, "Waiting") {
			t.Errorf("%v waited for the lock: %q", args, diagnostics)
		}
	}
	timer := time.AfterFunc(1200*time.Millisecond, func() { _ = release() })
	defer timer.Stop()
	if code, _, diagnostics := commandStreams(t, bin, p, "ls"); code != 0 || !strings.Contains(diagnostics, "Waiting for another phvm process") {
		t.Errorf("silent wait: %d %q", code, diagnostics)
	}
}

func TestCompletionHonorsSelectedRoot(t *testing.T) {
	withoutConfigEnv(t)
	bin := buildTestCLI(t)
	p := seedInstalledVersions(t)
	cmd := exec.Command(bin, "__complete", "--phvm-dir", p.Root, "use", "8.4")
	cmd.Env = append(os.Environ(), "PHVM_DIR="+t.TempDir())
	if out, err := cmd.Output(); err != nil || !strings.HasPrefix(string(out), "8.4.5\n") {
		t.Errorf("completion: %v %q", err, out)
	}
}

func TestConfigureDiagnosticsNameTheFailedCheck(t *testing.T) {
	const probes = "--- config.log ---\nconfigure:1: checking for C compiler version\ncc: fatal error: no input files\nconfigure:2: $? = 1\n"
	for _, tt := range []struct{ log, want string }{
		{"configure: error: Package requirements (enchant-2) were not met\n" + probes + "configure:9: checking for enchant-2\nconfigure:10: error: Package requirements (enchant-2) were not met\nconftest.c: fatal error: late.h: No such file\n", "enchant-2"},
		{"configure: error: libfoo check failed\n" + probes + "configure:9: checking for foo in -lfoo\nld: cannot find -lfoo\nconfigure:10: result: no\nconfigure:11: error: libfoo check failed\n", "cannot find -lfoo"},
	} {
		d := newBuildDiagnostics(nil)
		if _, err := d.Write([]byte(tt.log)); err != nil {
			t.Fatal(err)
		}
		if got := d.cause(); !strings.Contains(got, tt.want) {
			t.Errorf("cause %q, want %q", got, tt.want)
		}
	}
}

func TestBuildLogPathSurvivesWorkingDirectory(t *testing.T) {
	t.Setenv("PWD", "/home/someone")
	message := (&installBuildError{cause: os.ErrInvalid, stage: "make", logPath: "/home/someone/.phvm/logs/x.log"}).Error()
	if !strings.Contains(message, "/home/someone/.phvm/logs/x.log") {
		t.Errorf("log path hidden: %s", message)
	}
}
