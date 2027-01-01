// Package ext provides PHP extension management.
package ext

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/hightemp/phvm/internal/configure"
	"github.com/hightemp/phvm/internal/core"
	"github.com/hightemp/phvm/internal/fsutil"
	"github.com/hightemp/phvm/internal/log"
	"github.com/hightemp/phvm/internal/process"
	"github.com/hightemp/phvm/internal/remote"
	"github.com/hightemp/phvm/internal/resources"
	"github.com/hightemp/phvm/internal/toolchain"
	"github.com/hightemp/phvm/internal/winbuild"
)

// Installer installs PHP extensions from PECL.
type Installer struct {
	paths             *core.Paths
	client            *remote.Client
	peclAPI           *remote.PECLAPI
	jobs              int
	logWriter         io.Writer
	actualFlags       []string
	actualEnvironment map[string]string
	buildEnvironment  toolchain.Environment
	freeSpace         func(string) (uint64, error)
	windowsPlan       winbuild.Plan
}

// NewInstaller creates a new Installer.
func NewInstaller(paths *core.Paths, client *remote.Client) *Installer {
	return newInstaller(paths, client, resources.AvailableMemory)
}

func newInstaller(paths *core.Paths, client *remote.Client, memory func() (uint64, error)) *Installer {
	available, err := memory()
	if err != nil {
		available = 0
	}
	cpus := runtime.NumCPU()
	if cpus > 4 {
		cpus = 4
	}
	return &Installer{
		paths:     paths,
		client:    client,
		peclAPI:   remote.NewPECLAPI(client),
		jobs:      resources.ResolveJobs(0, cpus, available),
		freeSpace: resources.FreeDiskSpace,
	}
}

// SetJobs sets the number of parallel build jobs.
func (i *Installer) SetJobs(jobs int) {
	if jobs > 0 {
		i.jobs = jobs
	}
}

// SetLogWriter sets the log writer for build output.
func (i *Installer) SetLogWriter(w io.Writer) {
	i.logWriter = w
}

// InstallOptions holds options for installing an extension.
type InstallOptions struct {
	Name        string
	Version     string // Empty for latest
	PHPVersion  string
	CustomFlags []string
	Jobs        int
	SHA256      string // Optional user-pinned archive digest.
}

// Install installs a PECL extension.
func (i *Installer) Install(ctx context.Context, opts InstallOptions) error {
	return i.paths.WithStateLock(ctx, func(locked context.Context) error { return i.install(locked, opts) })
}

func (i *Installer) install(ctx context.Context, opts InstallOptions) error {
	if err := configure.ValidateManaged(opts.CustomFlags, true); err != nil {
		return err
	}
	i.buildEnvironment = extensionBuildEnvironment(opts.CustomFlags)
	if err := fsutil.ValidateName(opts.Name); err != nil {
		return err
	}
	if opts.SHA256 != "" {
		hash, err := remote.NormalizeSHA256(opts.SHA256)
		if err != nil {
			return err
		}
		opts.SHA256 = hash
	}
	var err error
	opts.PHPVersion, err = i.paths.CheckVersionPath(opts.PHPVersion)
	if err != nil {
		return err
	}
	if opts.Version != "" {
		if err := fsutil.ValidateName(opts.Version); err != nil {
			return err
		}
	}
	log.Info("Installing extension %s", opts.Name)

	if opts.Jobs > 0 {
		i.SetJobs(opts.Jobs)
	}

	// Get PHP paths
	phpDir := i.paths.VersionDir(opts.PHPVersion)
	phpBin := filepath.Join(phpDir, "bin", core.PHPBinary())
	phpize := filepath.Join(phpDir, "bin", "phpize")
	phpConfig := filepath.Join(phpDir, "bin", "php-config")

	// Verify PHP installation
	if !fsutil.Exists(phpBin) {
		return fmt.Errorf("PHP %s is not installed", opts.PHPVersion)
	}
	if runtime.GOOS == "windows" {
		if err := i.prepareWindows(ctx, opts.PHPVersion); err != nil {
			return err
		}
	} else {
		if !fsutil.Exists(phpize) {
			return fmt.Errorf("phpize not found for PHP %s", opts.PHPVersion)
		}
		if !fsutil.Exists(phpConfig) {
			return fmt.Errorf("php-config not found for PHP %s", opts.PHPVersion)
		}
	}

	// Resolve extension version
	version := opts.Version
	if version == "" {
		var err error
		var skipped string
		version, skipped, err = i.peclAPI.LatestCompatible(ctx, opts.Name, opts.PHPVersion)
		if err != nil {
			return fmt.Errorf("select extension version: %w", err)
		}
		if skipped != "" {
			log.Info("Using version %s: %s does not support PHP %s", version, skipped, opts.PHPVersion)
		} else {
			log.Info("Using version %s", version)
		}
	}

	// Download extension
	if err := fsutil.ValidateName(version); err != nil {
		return err
	}
	downloadURL := i.peclAPI.GetDownloadURL(strings.ToLower(opts.Name), version)
	filename := fmt.Sprintf("%s-%s.tgz", opts.Name, version)

	downloader := remote.NewDownloader(i.client, i.paths.Extensions)
	checks := remote.DownloadChecks{SHA256: opts.SHA256}
	var manifest *remote.PECLManifest
	if opts.SHA256 != "" && !downloader.IsCached(filename) {
		// The digest decides; metadata only supplies the exact archive name.
		if release, err := i.peclAPI.GetRelease(ctx, opts.Name, version); err == nil {
			downloadURL = release.DownloadURL
		} else {
			log.Debug("PECL release metadata: %v", err)
		}
	}
	if opts.SHA256 == "" {
		release, err := i.peclAPI.GetRelease(ctx, opts.Name, version)
		if err != nil {
			return fmt.Errorf("PECL release metadata: %w", err)
		}
		checks.Size = release.FileSize
		downloadURL = release.DownloadURL
		manifest, err = i.peclAPI.GetManifest(ctx, opts.Name, version)
		if err != nil {
			return fmt.Errorf("PECL package metadata: %w", err)
		}
		if opts.Version != "" && !manifest.PHP.Supports(opts.PHPVersion) {
			log.Warn("%s %s declares support for %s, not PHP %s", opts.Name, version, manifest.PHP, opts.PHPVersion)
		}
	}
	checks.Validate = func(ctx context.Context, path string) error {
		return remote.ValidatePECLArchive(ctx, path, opts.Name, version, manifest)
	}
	tgzPath, err := downloader.DownloadChecked(ctx, downloadURL, filename, checks)
	if err != nil {
		return fmt.Errorf("download extension: %w", err)
	}
	sourceHash, err := remote.NewVerifier(i.client, "").ComputeSHA256(tgzPath)
	if err != nil {
		return err
	}
	method := "pecl-https-manifest"
	if manifest != nil && manifest.Unchecked > 0 {
		log.Warn("PECL publishes no checksums for %d of %d files in %s %s; use --sha256 to pin the archive", manifest.Unchecked, len(manifest.Files), opts.Name, version)
		method = "pecl-https-partial-manifest"
	}
	if opts.SHA256 != "" {
		method = "sha256-pinned"
	}
	archiveInfo, err := os.Stat(tgzPath)
	if err != nil {
		return fmt.Errorf("inspect extension archive: %w", err)
	}
	if !archiveInfo.Mode().IsRegular() {
		return fmt.Errorf("extension archive is not a regular file")
	}
	buildNeed, installNeed := resources.EstimateExtensionBuildSpace(archiveInfo.Size())
	if err := resources.RequireSpace(winbuild.WorkBase(), "extension source extraction and build", buildNeed, i.freeSpace); err != nil {
		return err
	}
	if err := resources.RequireSpace(i.paths.VersionDir(opts.PHPVersion), "extension publication", installNeed, i.freeSpace); err != nil {
		return err
	}

	// Create temp directory for building
	buildDir, err := winbuild.NewWorkDir()
	if err != nil {
		return fmt.Errorf("create temp directory: %w", err)
	}
	defer os.RemoveAll(buildDir)

	// Extract
	log.Info("Extracting...")
	if err := i.extract(ctx, tgzPath, buildDir); err != nil {
		return fmt.Errorf("extract: %w", err)
	}

	// Find the source directory
	srcDir, err := i.findSourceDir(buildDir)
	if err != nil {
		return fmt.Errorf("find source directory: %w", err)
	}
	moduleName, related, err := packageModule(buildDir, opts.Name)
	if err != nil {
		return err
	}

	extDir := filepath.Join(phpDir, "ext")
	includeDir := filepath.Join(phpDir, "SDK", "include")
	if runtime.GOOS == "windows" {
		err = i.buildWindows(ctx, phpDir, buildDir, srcDir, moduleName, opts.CustomFlags)
	} else {
		extDir, err = i.buildUnix(ctx, srcDir, phpize, phpConfig, opts.CustomFlags)
		if err == nil {
			includeDir, err = i.phpConfig(ctx, phpConfig, "--include-dir")
		}
	}
	if err != nil {
		return err
	}
	headers, err := stagedHeaders(srcDir, phpDir, includeDir)
	if err != nil {
		return fmt.Errorf("extension headers: %w", err)
	}

	log.Info("Validating and publishing extension...")
	if err := resources.RequireSpace(i.paths.VersionDir(opts.PHPVersion), "extension publication", installNeed, i.freeSpace); err != nil {
		return err
	}
	if err := publishExtension(ctx, i.paths, opts.PHPVersion, opts.Name, moduleName, version, srcDir, extDir, downloadURL, configurationRecord{Flags: i.actualFlags, Environment: i.actualEnvironment, SourceSHA256: sourceHash, SourceVerification: method, Headers: headers, Related: append(related, flagModules(opts.CustomFlags)...)}); err != nil {
		return fmt.Errorf("publish extension: %w", err)
	}

	log.Success("Extension %s %s installed successfully", opts.Name, version)
	return nil
}

func (i *Installer) buildUnix(ctx context.Context, srcDir, phpize, phpConfig string, flags []string) (string, error) {
	// Run phpize
	log.Info("Running phpize...")
	if err := i.runPhpize(ctx, srcDir, phpize); err != nil {
		return "", fmt.Errorf("phpize: %w", err)
	}

	// Run configure
	log.Info("Configuring...")
	if err := i.runConfigure(ctx, srcDir, phpConfig, flags); err != nil {
		return "", fmt.Errorf("configure: %w", err)
	}

	// Run make
	log.Info("Building...")
	if err := i.runMake(ctx, srcDir); err != nil {
		return "", fmt.Errorf("make: %w", err)
	}

	if err := i.stageHeaders(ctx, srcDir); err != nil {
		return "", fmt.Errorf("make: install headers: %w", err)
	}

	// Get extension directory
	extDir, err := i.phpConfig(ctx, phpConfig, "--extension-dir")
	if err != nil {
		return "", fmt.Errorf("get extension directory: %w", err)
	}
	return extDir, nil
}

// extract extracts the tgz file.
func (i *Installer) extract(ctx context.Context, tgzPath, destDir string) error {
	cmd := process.CommandContext(ctx, process.Tar(), "-xzf", tgzPath, "-C", destDir)
	if i.logWriter != nil {
		cmd.Stdout = i.logWriter
		cmd.Stderr = i.logWriter
	}
	return cmd.Run()
}

// findSourceDir finds the source directory after extraction.
func (i *Installer) findSourceDir(buildDir string) (string, error) {
	entries, err := os.ReadDir(buildDir)
	if err != nil {
		return "", err
	}

	for _, entry := range entries {
		if entry.IsDir() {
			// Check if it contains a build definition
			dir := filepath.Join(buildDir, entry.Name())
			if fsutil.Exists(filepath.Join(dir, "config.m4")) ||
				fsutil.Exists(filepath.Join(dir, "config.w32")) ||
				fsutil.Exists(filepath.Join(dir, "configure")) {
				return dir, nil
			}
		}
	}

	return "", fmt.Errorf("source directory not found")
}

// runPhpize runs phpize.
func (i *Installer) runPhpize(ctx context.Context, srcDir, phpize string) error {
	cmd := process.CommandContext(ctx, phpize)
	cmd.Dir = srcDir
	cmd.Env = []string(i.buildEnvironment)
	if i.logWriter != nil {
		cmd.Stdout = i.logWriter
		cmd.Stderr = i.logWriter
	}
	return cmd.Run()
}

// runConfigure runs ./configure.
func (i *Installer) runConfigure(ctx context.Context, srcDir, phpConfig string, customFlags []string) error {
	if err := configure.ValidateManaged(customFlags, true); err != nil {
		return err
	}
	args := append(configure.Merge(customFlags), "--with-php-config="+phpConfig)
	env := extensionBuildEnvironment(customFlags)
	i.buildEnvironment = env
	if err := configure.CheckSupported(ctx, filepath.Join(srcDir, "configure"), srcDir, env, customFlags); err != nil {
		return err
	}

	cmd := process.CommandContext(ctx, "./configure", args...)
	cmd.Dir = srcDir
	cmd.Env = []string(env)
	i.actualFlags = append([]string{}, args...)
	i.actualEnvironment = configure.RecordEnvironment(env)
	if i.logWriter != nil {
		cmd.Stdout = i.logWriter
		cmd.Stderr = i.logWriter
	}
	return cmd.Run()
}

// runMake runs make.
func (i *Installer) runMake(ctx context.Context, srcDir string) error {
	cmd := process.CommandContext(ctx, "make", fmt.Sprintf("-j%d", i.jobs))
	cmd.Dir = srcDir
	cmd.Env = []string(i.buildEnvironment)
	if i.logWriter != nil {
		cmd.Stdout = i.logWriter
		cmd.Stderr = i.logWriter
	}
	return cmd.Run()
}

func extensionBuildEnvironment(flags []string) toolchain.Environment {
	var overrides []string
	for _, arg := range configure.Merge(flags) {
		if !strings.HasPrefix(arg, "--") {
			overrides = append(overrides, arg)
		}
	}
	return toolchain.Current(overrides...)
}

// phpConfig reads one value from php-config.
func (i *Installer) phpConfig(ctx context.Context, phpConfig, option string) (string, error) {
	output, err := phpOutput(ctx, phpConfig, option)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(output)), nil
}

// isZendExtension checks if an extension is a Zend extension.
func isZendExtension(name string) bool {
	zendExts := []string{"xdebug", "opcache", "zend_test", "ionCube"}
	name = strings.ToLower(name)
	for _, ze := range zendExts {
		if strings.ToLower(ze) == name {
			return true
		}
	}
	return false
}

// Uninstall removes the exact extension's configuration and verified owned binary.
func (i *Installer) Uninstall(ctx context.Context, name, phpVersion string) error {
	return i.paths.WithStateLock(ctx, func(locked context.Context) error { return i.uninstall(locked, name, phpVersion) })
}

func (i *Installer) uninstall(ctx context.Context, name, phpVersion string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := removeExact(ctx, i.paths, phpVersion, name); err != nil {
		return err
	}
	log.Success("Extension %s uninstalled", name)
	return nil
}
