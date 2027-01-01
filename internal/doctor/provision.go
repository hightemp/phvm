package doctor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/hightemp/phvm/internal/core"
	"github.com/hightemp/phvm/internal/log"
	"github.com/hightemp/phvm/internal/process"
	"github.com/hightemp/phvm/internal/remote"
	"github.com/hightemp/phvm/internal/resources"
	"github.com/hightemp/phvm/internal/winbuild"
)

func windowsChecks(ctx context.Context, opts Options, installed []CheckResult) (*DoctorResult, error) {
	plan, err := winbuild.NewPlan(opts.PHPVersion, opts.Profile, opts.ConfigFlags, opts.CustomFlags)
	if err != nil {
		return nil, err
	}
	result := &DoctorResult{PHPVersion: opts.PHPVersion, Profile: opts.Profile, Checks: installed,
		Environment: fmt.Sprintf("Build environment:\n  Target=Windows x64 NTS (%s)\n  Private dependencies=%s and %d library archives (verified at build time)\n", plan.CRT(), winbuild.SDKVersion, plan.DependencyCount())}
	vc, err := plan.Probe(ctx)
	tools := CheckResult{Name: "MSVC, ATL and Windows SDK", Path: vc, Required: true, Found: err == nil}
	if err != nil {
		tools.Problem = err.Error()
		tools.ProblemKind = "windows"
		if errors.Is(err, winbuild.ErrMissingTools) {
			result.missingVS = true
			tools.HelpText = "Run phvm doctor --php " + opts.PHPVersion + " --profile " + opts.Profile + " --fix or install Visual Studio C++ Build Tools."
		}
	}
	result.Checks = append(result.Checks, tools)
	for _, name := range []string{process.Tar(), "cscript.exe", "gpg.exe"} {
		path, err := exec.LookPath(name)
		name = filepath.Base(name)
		result.Checks = append(result.Checks, CheckResult{Name: name, Path: path, Found: err == nil, Required: name != "gpg.exe" || opts.GPGRequired})
	}
	space := CheckResult{Name: "Build space", Path: winbuild.WorkBase(), Required: true, Found: true}
	if err := resources.RequireSpace(space.Path, "Windows source and SDK extraction", 3<<30, resources.FreeDiskSpace); err != nil {
		space.Found = false
		space.ProblemKind = "windows"
		space.Problem = err.Error()
	}
	result.Checks = append(result.Checks, space)
	return summarize(ctx, result)
}

// Ensure checks the selected build environment. Only an explicit fix request
// may install system software. All CLI entry points use the same plan.
func Ensure(ctx context.Context, opts Options, client *remote.Client, fix bool) (*DoctorResult, error) {
	result, err := CheckFor(ctx, opts)
	if err != nil || !fix {
		return result, err
	}
	if runtime.GOOS == "windows" {
		plan, err := winbuild.NewPlan(result.PHPVersion, result.Profile, opts.ConfigFlags, opts.CustomFlags)
		if err != nil {
			return nil, err
		}
		if result.missingVS {
			if err := plan.InstallTools(ctx, client); err != nil {
				return nil, err
			}
			result, err = CheckFor(ctx, opts)
			if err != nil {
				return nil, err
			}
		}
		if !result.AllOK {
			return result, nil
		}
		if opts.Paths == nil {
			opts.Paths = core.NewPaths("")
		}
		if err := opts.Paths.WithStateLock(ctx, func(ctx context.Context) error { return plan.Fetch(ctx, opts.Paths, client, "") }); err != nil {
			return nil, err
		}
		return result, nil
	}
	if result.AllOK {
		return result, nil
	}
	// Library probes need a compiler, so more missing packages may be found
	// once it is installed. Stop when a round has nothing new to add.
	previous := ""
	for !result.AllOK {
		packages, err := missingPackages(result)
		if err != nil {
			return nil, err
		}
		command := strings.Join(packages, " ")
		if command == "" || command == previous {
			break
		}
		previous = command
		if err := installPackages(ctx, packages); err != nil {
			return nil, err
		}
		if result, err = CheckFor(ctx, opts); err != nil {
			return nil, err
		}
	}
	return result, nil
}

// missingPackages returns the package manager command for required checks.
func missingPackages(result *DoctorResult) ([]string, error) {
	required := &DoctorResult{}
	for _, c := range result.Checks {
		if !c.Required || !needsPackage(c) {
			continue
		}
		if runtime.GOOS == "darwin" && (c.Name == "cc" || c.Name == "make" || c.Name == "c++") {
			return nil, fmt.Errorf("install Xcode Command Line Tools with xcode-select --install, then retry")
		}
		required.Checks = append(required.Checks, c)
	}
	return packageArgs(required, runtime.GOOS, detectLinuxDistro()), nil
}

func installPackages(ctx context.Context, argv []string) error {
	err := runPackageManager(ctx, argv)
	if err == nil || ctx.Err() != nil {
		return err
	}
	distro := detectLinuxDistro()
	preparations := packagePreparations[distro]
	if distro == "rhel" {
		preparations = rhelPreparations(osRelease())
	}
	if runtime.GOOS != "linux" || len(preparations) == 0 {
		return err
	}
	log.Warn("Package installation failed; refreshing package sources and retrying")
	for _, command := range preparations {
		// One repository may be absent or already enabled. The repeated
		// installation shows whether the packages are available now.
		if err := runPackageManager(ctx, command); err != nil {
			if ctx.Err() != nil {
				return err
			}
			log.Warn("%v", err)
		}
	}
	return runPackageManager(ctx, argv)
}

func runPackageManager(ctx context.Context, argv []string) error {
	if argv[0] == "sudo" && os.Geteuid() == 0 {
		argv = argv[1:]
	}
	log.Info("Running: %s", strings.Join(argv, " "))
	cmd := process.InteractiveCommandContext(ctx, argv[0], argv[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stderr, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("install build dependencies: %w", err)
	}
	return nil
}
