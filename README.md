# phvm - PHP Version Manager

[![GitHub release](https://img.shields.io/github/v/release/hightemp/phvm)](https://github.com/hightemp/phvm/releases/latest)
[![Go version](https://img.shields.io/github/go-mod/go-version/hightemp/phvm/main?logo=go)](https://github.com/hightemp/phvm/blob/main/go.mod)
[![GitHub downloads](https://img.shields.io/github/downloads/hightemp/phvm/total)](https://github.com/hightemp/phvm/releases)
[![CI](https://github.com/hightemp/phvm/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/hightemp/phvm/actions/workflows/ci.yml)
[![Tests](https://github.com/hightemp/phvm/actions/workflows/scenarios.yml/badge.svg?branch=main)](https://github.com/hightemp/phvm/actions/workflows/scenarios.yml)
[![Release](https://github.com/hightemp/phvm/actions/workflows/release.yml/badge.svg)](https://github.com/hightemp/phvm/actions/workflows/release.yml)
![](https://asdertasd.site/counter/phvm)

A fast, cross-platform PHP version manager inspired by [nvm](https://github.com/nvm-sh/nvm). Install PHP from source, manage multiple versions, and switch between them seamlessly.

## Features

- **Install PHP from source** with configurable build profiles (minimal, common, full)
- **Switch PHP versions** via symlinks on Unix or directory junctions on Windows
- **Manage php.ini** settings with profiles (development, production)
- **Manage extensions** on Linux, macOS and Windows. Build PECL packages from source.
- **Shell integration** for bash, zsh, fish, and PowerShell
- **Cross-platform** support for Linux, macOS, and Windows. See [Platform support](#platform-support) for the limits of each system.

## Platform support

| Operation | Linux, macOS, WSL | Native Windows |
|-----------|-------------------|----------------|
| CLI and shell integration | bash, zsh, fish | Windows PowerShell 5.1 and PowerShell 7. In cmd, add `current\bin` to `PATH` yourself |
| Install PHP | 5.6 through 8.6, `configure` and `make` | 7.0 through 8.6, x64 NTS CLI, MSVC and `nmake`. Needs Visual Studio Build Tools, which `--install-deps` installs |
| Switch versions | Symlink | Directory junction, no administrator rights |
| `php.ini`, `conf.d`, ini profiles | Yes | Yes. A PHP copied by hand needs `PHPRC` and `PHP_INI_SCAN_DIR`; `phvm use` shows the values |
| Composer | Yes | Yes, through `composer.bat` |
| PECL extensions | Packages with `config.m4` | Packages with `config.w32`. Libraries outside the PHP dependency set, such as ImageMagick, are not provided |
| FPM, pcntl, System V IPC | Yes, if enabled in configure | Not available in PHP for Windows |

WSL is a Linux system: use `install.sh` and the Linux packages there. PHP built in
WSL does not run in native Windows and the reverse. Linux builds are checked on
x86_64. macOS support is covered by unit tests and an archive smoke test, not by
complete PHP builds.

Releases contain phvm for x86_64 and arm64 on Linux and macOS, and for x86_64 on
Windows. On Windows 11 on ARM, `install.ps1` installs the x86_64 program, which Windows
runs by emulation. PHP builds on that system have not been tested.

## Quick Start

### Installation

**Linux/macOS:**

```bash
curl -fsSL https://raw.githubusercontent.com/hightemp/phvm/main/scripts/install.sh | bash
```

**Windows (Windows PowerShell 5.1 or PowerShell 7):**

```powershell
iwr -useb https://raw.githubusercontent.com/hightemp/phvm/main/scripts/install.ps1 | iex
```

For the x64 toolchain and a first PHP build, see [Native Windows builds](#native-windows-builds).

Both installers download `checksums.txt` from the selected GitHub release and
require exactly one valid SHA256 entry for the archive. Verification happens
before extraction; only a regular binary is staged and published. Missing or
ambiguous checksums, changed bytes and invalid archives preserve the active
binary. Linux/macOS requires curl or GNU wget and one of sha256sum, shasum or openssl.
Curl is preferred; wget handles a bounded redirect chain explicitly, checking
that each destination uses HTTPS before making the next request. BusyBox wget
cannot do this, so install curl first on Alpine: `apk add curl bash`.

Files go to `PHVM_DIR`, or to `$XDG_DATA_HOME/phvm` when that variable holds an
absolute path, or to `~/.phvm`. An existing `~/.phvm` stays in use until
`$XDG_DATA_HOME/phvm` appears. The phvm command follows the same rule.

**Linux packages:** each [release](https://github.com/hightemp/phvm/releases/latest) also
has `.deb` and `.rpm` files. They contain only `/usr/local/bin/phvm`, without build
dependencies or shell setup. Download the file for your architecture and install it:

```bash
sudo apt-get install ./phvm_*_linux_amd64.deb   # Debian, Ubuntu
sudo dnf install ./phvm_*_linux_amd64.rpm       # Fedora, RHEL
```

Then use `phvm` instead of `~/.phvm/bin/phvm` in the shell setup line below. PHP versions
still go to the directory described above.

### Shell Setup

Add to your shell profile the line printed by the installer. For the default directory it is equivalent to:

**Bash (~/.bashrc):**
```bash
eval "$(~/.phvm/bin/phvm init bash)"
```

**Zsh (~/.zshrc):**
```zsh
eval "$(~/.phvm/bin/phvm init zsh)"
```

**Fish (~/.config/fish/config.fish):**
```fish
~/.phvm/bin/phvm init fish | source
```

**PowerShell ($PROFILE):**
```powershell
Invoke-Expression (& "$HOME\.phvm\bin\phvm.exe" init powershell | Out-String)
```

`init` uses the effective phvm root. If `PHVM_DIR` is already set, sourcing the
script preserves it; an explicit `--phvm-dir` selects that root even when the
environment contains another value. For example:

```bash
eval "$(phvm --phvm-dir '/path/with spaces' init bash)"
```

Reloading the script moves its `PATH` entries to the front without duplicates. Paths are quoted
for the selected shell. Completions come from the CLI command tree; `use` and
`uninstall` suggest installed versions, while `use` also suggests local aliases.
`install` suggests `latest` and `stable`; enter a numeric branch or release
directly. The generated script configures Zsh completion when needed.

### Basic Usage

Before the first installation, pass `--php` to check the
[PHP build requirements](#php-build-requirements) for your target version.

```bash
# Check dependencies before the first installation
phvm doctor --php 8.3 --profile common

# List every available PHP version, or only one branch
phvm ls-remote
phvm ls-remote 8.3

# Install the latest release in the 8.3 branch
phvm install 8.3 --profile common

# List installed versions
phvm ls

# Select the newest installed 8.3 release
phvm use 8.3

# Check build dependencies for the current PHP version
phvm doctor

# Save the selection as an alias for use with "phvm use default"
phvm alias default "$(phvm current)"

# Show current version
phvm current
```

## Commands

### Version Management

| Command | Description |
|---------|-------------|
| `phvm install <version>` | Install PHP from source. Accepts `X.Y.Z`, a branch, `latest` or `stable` |
| `phvm install <version> --install-deps` | Install missing build dependencies, recheck, then build PHP |
| `phvm uninstall <version>` | Remove an installed or damaged version; the current one needs `--force` |
| `phvm use [version-or-alias]` | Switch to an explicit or project-selected installed version |
| `phvm current` | Show active version |
| `phvm which [binary]` | Print the absolute path to an executable in the current PHP installation (default `php`) |
| `phvm ls` | List installed versions, including damaged ones |
| `phvm ls-remote` | List `X.Y.Z` releases grouped by branch. Releases without a published SHA256 are omitted, because phvm cannot verify them |
| `phvm ls-remote <version>` | List releases of a major version or branch, one per line |
| `phvm ls-remote --all` | List every release, one per line. `--limit N` keeps the newest N per branch |

### PHP installation and reinstallation

`phvm install <version> --force` rebuilds an installed version. On Unix, PHP is configured
with its final prefix and installed into a temporary directory using
[PHP's `INSTALL_ROOT`](https://github.com/php/php-src/blob/PHP-8.3/build/Makefile.global).
On Windows, phvm stages the outputs of `nmake` and `nmake build-devel`.
The candidate stays outside the installed-version list until publication.

Before publication, phvm checks the PHP version/prefix, CLI runtime, platform SDK,
module API in the installed headers and startup with the candidate configuration.
Metadata is required and written as part of the candidate. Startup diagnostics
or a metadata write error fail installation. User configuration, Composer
launchers, extension metadata and other existing files are preserved; recorded
extension libraries are copied with their ownership hashes checked. Enabled
extensions must load with the new PHP runtime.

Reinstallation keeps the previous directory until the candidate also passes
validation at its final path. Returned publication errors restore the previous
installation; failures do not switch current or aliases. A transaction journal
allows the next managed-state command to roll back interrupted publication or
clean up a committed transaction.

Directory replacement uses two renames under the shared state lock. Commands
using that lock see the completed state; programs accessing PHP paths directly
can observe the short interval between renames. The journal supports process
interruption recovery and does not promise durability after sudden power loss.
Legacy installations without a publication marker remain supported. New ready
installations require their metadata and SDK files. Incomplete or corrupt
installations cannot be selected. `ls` marks them as `damaged`; rebuild one with
`phvm install <version> --force` or remove it with `phvm uninstall <version>`.

A rebuild with other options removes programs and modules that only the previous
build had, together with their loading ini files. An ini file that you edited is
kept with the `.old` suffix, which PHP does not read.

The first installed version becomes current. Later installations never change an
existing selection. `uninstall` refuses to remove the current version without
`--force`.

### Aliases

| Command | Description |
|---------|-------------|
| `phvm alias <name> <version-or-alias>` | Create or update an alias |
| `phvm alias <name>` | Show the target of an alias |
| `phvm alias list` or `phvm alias` | List all aliases |
| `phvm unalias <name>` | Remove an alias |

`phvm use` resolves only installed PHP releases. A full version selects that
exact release; `8.3` selects the highest installed `8.3.x`, and `8` selects the
highest installed `8.x.x`. The `v` and `php-` prefixes are accepted for full and
partial versions. Missing versions and corrupt installations are rejected.

Local aliases take precedence and may point to another alias or a partial
version. Cycles, corrupt alias files and chains longer than 10 links are errors.
Without a local override, `latest` and `stable` select the newest installed
release without contacting php.net. `lts` must be defined as a local alias.

```bash
phvm alias prod 8.3
phvm use prod
phvm use latest
phvm composer disable --php 8.3
phvm ext disable redis --php prod
```

### Project PHP version

Place one version or local alias in `.php-version` and run `phvm use` from the
project directory:

```bash
printf '8.3\n' > .php-version
phvm use
```

Without an argument, `use` reads the nearest `.php-version`, searching from the
current directory through its parents to the filesystem root. It accepts the
same full/partial versions and aliases as `phvm use <version>` and selects only
an installed PHP release. An explicit argument ignores `.php-version`.
`PHVM_VERSION` selects the phvm release in the installer; it does not select a
PHP version for `phvm use`.

The file must be a regular file with one nonempty value (at most 4 KiB).
Symlinks, multiple values, unknown aliases and uninstalled versions produce an
error without changing `current`. No file also produces an error with a hint to
pass a version explicitly. Sourcing shell initialization does not switch PHP
when changing directories; run `phvm use` in the project when needed.

The `--php` flags for Composer and extensions use the same installed-version
resolver. They select the target for that operation and do not switch `current`.
When `--php` is omitted, the current installed version is used. A failed `use`
leaves the previous current version intact. Before switching, `use` starts the
selected PHP. A program that does not run or reports another version is refused.

### Extensions

On all three platforms, `phvm ext list` shows built-in and loadable modules.
Use `ext enable` and `ext disable` for modules with their own loading ini file. `ext enable`
also accepts a library from the extension directory that has no ini file yet.
On Windows this includes DLLs built with PHP, such as OpenSSL and intl.
`ext install` builds PECL packages with `phpize`, `configure` and `make` on
Unix, and with the PHP SDK, MSVC and `nmake` on Windows. A Windows build needs
a package with `config.w32`. Libraries outside the PHP dependency set, such as
ImageMagick, are not downloaded, and such packages fail with an error.
The compiler output is saved to `logs/ext-<name>-<php version>.log`.

Without `--version`, phvm selects the newest stable release whose `package.xml`
declares support for the target PHP. For PHP 7.4 that is xdebug 3.1.6 rather than
the latest one. If even the newest release does not support this PHP yet, the
command stops and names the supported range. An explicit `--version` only warns.

Reinstalling an extension keeps your settings in its ini file. Headers that a
package offers to other extensions are installed too, so dependent packages find
them. An extension loads after the ones it uses:

```bash
phvm ext install igbinary
phvm ext install redis --configure-flag=--enable-redis-igbinary
```

| Command | Description |
|---------|-------------|
| `phvm ext list-remote [--search <text>]` | List or search PECL packages |
| `phvm ext install <name>` | Build and install the newest compatible PECL release |
| `phvm ext install <name> --version X.Y.Z` | Install an exact release, even if it does not declare support for this PHP |
| `phvm ext uninstall <name>` | Remove exact configuration, metadata and verified owned library |
| `phvm ext enable <name>` | Enable extension |
| `phvm ext disable <name>` | Disable extension |
| `phvm ext list` | List built-in, enabled, disabled, missing and broken extensions |

Extension identities match exact module or recorded PECL package names, ignoring
case. `redis` never selects `rediscluster`. Loading identity comes from active
`extension` / `zend_extension` directives; an ini filename or comment alone
does not establish ownership. Custom ini names and disabled `.ini.disabled`
files are supported. The provided module from [PECL package.xml](https://pear.php.net/manual/en/guide.developers.package2.pecl.php)
is recorded with its exact binary and ini paths in installation metadata.

```bash
phvm ext list
phvm ext list --php 8.3
phvm ext disable redis --php prod
phvm ext enable redis --php prod
```

`ext list` joins metadata, ini directives, extension-directory files and PHP's
loaded modules. A separate [PHP `-n -m` query](https://www.php.net/manual/en/features.commandline.options.php)
identifies built-in modules. The query uses the
configuration of the selected PHP and ignores `PHPRC` of the shell. The output distinguishes `builtin`, `enabled`,
`disabled`, `missing` (no available binary) and `broken` (for example an enabled
directive whose module is not loaded, with the reason given by PHP). Loaded state and configured enabled
state are tracked separately. External library directories are inspected read-only.

Missing exact identities return an error and a nonzero CLI status. Multiple
loading ini files or an ini shared by multiple extensions block mutation; edit
such files explicitly. Legacy metadata without a module field uses its exact
package name, and does not guess a different module from the ini filename.
Installation requires the exact regular binary produced by the build. Before
publishing it, phvm loads a temporary copy with the selected PHP and checks the
module name and startup diagnostics. Enabled extension dependencies are included
in this isolated check; the working configuration is unchanged. Missing binaries,
wrong module names and incompatible ABIs fail installation.

Uninstall removes the matching ini, metadata entry and library recorded by phvm.
The library must remain inside the selected PHP installation and match its
recorded SHA256. Changed, shared or symlinked libraries block removal. Built-in
modules cannot be uninstalled. Libraries without recorded ownership, including
legacy installations, are retained while their matching ini/metadata are removed.
File writes are atomic and returned write errors trigger rollback. Commands
coordinate through a shared state lock; recovery after process interruption
does not have a transaction guarantee.

### Configuration

| Command | Description |
|---------|-------------|
| `phvm ini path` | Show the paths to `php.ini` and `conf.d` for the current PHP |
| `phvm ini open` | Open the current `php.ini` in an editor |
| `phvm ini list` | List enabled and disabled `conf.d` files |
| `phvm ini enable <name>` | Enable a `conf.d` file |
| `phvm ini disable <name>` | Disable a `conf.d` file |
| `phvm ini profile list` | List available ini profiles |
| `phvm ini profile save <name>` | Save the current `php.ini` and `conf.d` as a profile |
| `phvm ini profile use <name>` | Apply an ini profile to current PHP |
| `phvm config show` | Show defaults plus TOML settings |
| `phvm config show --effective` | Show settings after environment and explicit CLI overrides |
| `phvm config validate` | Validate TOML, environment and explicit CLI settings |

### Other Commands

| Command | Description |
|---------|-------------|
| `phvm doctor` | Check build dependencies for the current PHP version |
| `phvm doctor --php 8.4 --profile minimal --fix` | Prepare the selected build environment without building PHP |
| `phvm doctor --php 8.5.11 --profile common` | Check a specific PHP version and profile, even before installation |
| `phvm composer install [--php <version-or-alias>] [--version X.Y.Z]` | Install the newest compatible or an exact Composer release for one PHP |
| `phvm composer update [--php <version-or-alias>]` | Verify and atomically update Composer for one PHP |
| `phvm composer enable`, `phvm composer disable` | Create or remove the Composer launcher of one PHP |
| `phvm cache show` | Show cache directories |
| `phvm cache clear` | Clear all caches by default or with `--all`. Use one or more of `--downloads`, `--sources` and `--build` to select specific caches. Installed Composer is preserved. |
| `phvm init <shell>` | Print shell init script, including completion |
| `phvm version` | Print the phvm version |

## CLI automation

Results, reports, help and shell initialization scripts go to **stdout**.
Progress, warnings and errors go to **stderr**. Always check the exit status:
a diagnostic report such as `doctor` can contain results even when checks fail.

Human-readable reports use color accents: green for success/enabled/current,
yellow for warnings/disabled states and hints, red for failures, and cyan for
headings, versions and deferred checks. Automatic color is selected separately
for stdout and stderr, only when that stream is a terminal, configuration allows
color, `NO_COLOR` is unset/empty and `TERM` is not `dumb`.

Since v1.3.0, use `--color=auto|always|never` to choose the mode. `always` explicitly overrides
terminal/environment/configuration detection; `never` disables color. The
existing `--no-color` remains an alternative opt-out; do not combine it with
`--color`. `--no-color=false` enables automatic detection. Redirected output is
plain by default. Machine-oriented `current`, `which`, `version`, `config show`,
completion responses and generated shell scripts remain plain in every mode.

```bash
phvm doctor                       # Color accents in a terminal
phvm doctor --color=always         # Explicitly request ANSI colors
phvm --color=never ls
NO_COLOR=1 phvm doctor
```

| Exit code | Meaning |
|-----------|---------|
| `0` | Command completed successfully |
| `1` | Invalid arguments, an unknown command or subcommand, or a configuration, filesystem, network, build or editor error |
| `130` | Interrupted with Ctrl+C / SIGINT |
| `143` | Terminated with SIGTERM on Unix |

`current` checks that its PHP binary exists and is executable on Unix, or is a
Windows program. `which`
accepts one filename in the selected installation's `bin` directory, checks that
it is a regular executable, and prints its absolute path. Missing binaries,
unsafe paths and corrupt current/alias storage return errors.

```bash
php_bin="$(phvm which php)" || exit $?
"$php_bin" --version
```

Interrupting a build cancels its command context, stops its subprocesses, runs
transaction cleanup and releases the state lock so installation can be retried.
On Unix, build and probe tools run in a separate process group; cancellation
kills that group. Children that deliberately detach into another group are
outside this mechanism. On Windows, cancellation uses `taskkill /T /F` with a
bounded wait. Windows has a separate native subprocess test in CI; compilation
on Linux does not verify its runtime behavior or native PHP installation.

`ini open` accepts a quoted executable and arguments in `EDITOR` or `VISUAL`,
for example `EDITOR='code --wait'`. Unix editors keep the terminal's foreground
process group; cancellation stops the editor itself.

## Updating Composer

```bash
phvm composer install                 # Newest compatible release for current PHP
phvm composer install --php 5.6 --version 2.2.30
phvm composer update
phvm composer update --php 8.3
phvm composer update --php prod
```

`--php` selects an installed PHP version/alias; the default is current. Without
`--version`, phvm reads [Composer's official release channels](https://getcomposer.org/download/#download-channels) and selects
the newest release compatible with that PHP. For example, an old PHP 5.6 can
use Composer 2.2 LTS while PHP 8.3 uses the current stable branch. `--version`
accepts an exact `X.Y.Z` release and may intentionally select an older Composer;
the selected PHP must still run it successfully. PHP older than 5.3.2 is not
supported by [Composer 2](https://getcomposer.org/doc/00-intro.md#system-requirements). Phvm downloads the selected PHAR to a unique staging
file, checks its official SHA256, and runs the verified candidate's `--version`
with the selected PHP before replacing the active file atomically. The reported
version must match the requested or selected release. The shell launcher is never
passed to PHP as source. Version probes disable Composer
plugins, scripts, ANSI and interaction using [Composer's global options](https://getcomposer.org/doc/03-cli.md#global-options).

Successful output includes the before/after versions. An identical version is
reported as already up to date; a downgrade is rejected. A failed download,
checksum, PHP runtime/version check or cancellation preserves the active PHAR
and launchers, returns a nonzero CLI status and removes staging files.

Each PHP version has its own PHAR at
`$PHVM_DIR/tools/composer/<php-version>/composer.phar`. Its `bin/composer`
launcher runs that version's PHP with that PHAR. Updating PHP 8.3's Composer
does not change PHP 5.6's Composer. Working PHARs are outside cache cleanup.
`composer disable --php X` removes only X's launcher; its PHAR remains for a
later `composer enable --php X`.

### Composer storage and cache cleanup

Install, enable and update use permanent per-PHP storage. For compatibility,
`composer install --global` downloads a shared seed at
`$PHVM_DIR/tools/composer/composer.phar`; it is not the active PHAR for enabled
PHP versions. `composer enable --php X` copies and validates that seed when X
has no selected PHAR. If the seed is incompatible, install a compatible release
with `composer install --php X` instead.
`cache clear` and `cache clear --all` remove disposable download/source/build and
extension archive files. `cache clear --downloads` removes downloaded PHP files.
These commands preserve Composer. Composer still works after
the entire cache directory is removed once its installation uses the permanent
path.

Before clearing downloads, phvm migrates old shared and cached Composer PHARs
and standard managed launchers. It copies and checks the PHAR with each target
PHP before redirecting that version's launcher. An existing permanent shared
PHAR takes precedence over cached legacy bytes. Migration is repeatable; old
source bytes remain until cleanup succeeds. An incompatible PHP needs an
explicit `composer install --php X` to select a compatible release.

A migration error stops cleanup before deletion. An unrecognized custom launcher
that still references the legacy PHAR is preserved and diagnosed; use
`phvm composer enable --php <version>` to explicitly replace it, then retry
cleanup. Symlink storage/PHAR paths are rejected. Composer launchers quote paths
literally, including spaces, quotes, dollar signs and backticks.

Commands using managed PHP state wait for other operations in the same phvm
directory. This coordinates installation, removal, extension metadata changes,
Composer publication and cache cleanup. Long builds also hold this lock; Ctrl+C
cancels a command waiting for it. A waiting command says so. Version, help,
completion, `config`, `cache show`, remote listings and doctor do not wait for
the state lock.

Downloads use unique temporary files and serialize writers and cleanup for each
cache directory. A waiting download rechecks the cache after acquiring the lock.
PHP archives are checked against the expected SHA256 before publication and
before reuse; a damaged cached archive is downloaded again. Failed or cancelled
downloads preserve the previous published file. Lock files remain outside the
cleared cache parts so waiting commands continue to use the same lock.

## Download verification

| Component | Trust and checks before execution |
|-----------|----------------------------------|
| PHP source | Required SHA256 from release metadata; configured GPG verification uses the PHP keyring |
| Private OpenSSL/curl | Required SHA256 pinned in phvm's dependency catalog |
| PECL by default | HTTPS channel metadata, exact package/version, archive size, separately fetched file checksums and safe archive structure; phvm warns if the package publishes no checksums |
| PECL with `--sha256` | Required user-pinned archive digest and package/version/structure validation; exact cached releases can be used without channel metadata |
| phvm release binary | Required SHA256 from the selected GitHub release's `checksums.txt` |

Downloads are checked in staging and again before cache reuse. An invalid cache
is discarded and fetched once; failed replacements are not published. HTTP
retry settings still apply to transport failures. HTTPS redirects to HTTP are
rejected. An explicitly configured HTTP PHP mirror continues to use HTTP.

PECL's published file checksums use MD5. They detect disagreement between the
archive and channel metadata; they are **not a signature or a strong independent
trust anchor**. For a fixed digest obtained from a trusted source:

```bash
phvm ext install redis --version 6.0.0 \
  --sha256="${PECL_ARCHIVE_SHA256:?Set the trusted archive SHA256}"
```

Without a pin, installation stops if channel metadata is unavailable, invalid
or inconsistent. Archive checks reject missing/extra files, duplicate entries,
unsafe paths, links and special files. XML manifests are limited to 8 MiB;
archives to 100,000 entries and 1 GiB of decompressed data. Extension metadata
records the archive SHA256 and verification method. An observed digest from
an unpinned download does not become an independent trust anchor.

Private dependency markers record the exact version, source URL, archive digest,
configure command and build dependency fingerprints. Legacy or mismatched
markers trigger rebuilding before PHP compilation; doctor reports these
dependencies as deferred. Pinning source bytes does not update the supported
legacy library versions or attest to the publisher's security.

Release checksums and default PECL metadata rely on the corresponding HTTPS
publisher. Independent release signatures/provenance are not checked by the
bootstrap installers. Run `make test-installers` for isolated installer tests;
PowerShell cases require pwsh and also run in the Windows CI matrix.

## Build Profiles

When installing PHP, you can choose a build profile:

- **minimal** - Core PHP only, smallest footprint
- **common** - Common extensions (curl, json, mbstring, openssl, etc.)
- **full** - A broader set of bundled extensions

```bash
# Install with minimal profile
phvm install 8.3 --profile minimal

# Install a specific release with the full profile
phvm install 8.3.15 --profile full
```

Unknown profile names are errors. Built-in profile flags are adapted to the PHP
version; explicit flags using an obsolete spelling are rejected with an error.

### Configure arguments

The [Windows builder](#native-windows-builds) accepts simple feature switches.
On Unix use repeatable `--configure-flag` for one exact argument per option. Commas,
spaces and shell-looking text inside its value are retained as data:

```bash
phvm install 8.3 --configure-flag=--without-curl --configure-flag=--without-openssl
phvm ext install redis --configure-flag=--enable-redis
phvm doctor --php 8.3 --profile common --configure-flag=--without-curl
phvm config show --effective --configure-flag='CFLAGS=-O0 -g'
```

Legacy `--configure` accepts a quoted argument string, for example
`--configure='--with-sdk="/path with space" --without-curl'`. Phvm parses quotes
and escapes without invoking a shell. `$HOME`, backticks and `$()` are not
expanded. Use `--name=value` for an option value; empty arguments, dangling
words and unfinished quotes are errors. If both forms are used, repeatable
flags override the legacy string. The last occurrence of the same option wins.

PHP flag priority is **dependency defaults → profile → config/env → explicit
CLI**. A bare enabled library option uses its private dependency prefix when
needed by old PHP. Explicit disabling or a supplied prefix takes priority.
`minimal` does not implicitly enable OpenSSL/cURL. cURL can still require
OpenSSL as a build dependency while PHP's OpenSSL extension is disabled.
An explicit external OpenSSL prefix combined with private cURL is rejected;
also choose a cURL prefix or disable cURL in that case.

PHP and PECL installation check explicit options against the selected source's
`configure --help`. `doctor` applies the same PHP flag plan and known version
rules without downloading source. Managed install/ini paths, the selected PECL
php-config and PHP CLI cannot be overridden. Metadata stores the actual argv
and selected build environment passed to configure for PHP and extensions.

## php.ini Profiles

Switch between development and production configurations:

```bash
# Apply development settings while preserving conf.d
phvm ini profile use development

# Apply production settings while preserving conf.d
phvm ini profile use production

# Save current php.ini and all conf.d as an exact snapshot
phvm ini profile save project

# Restore it and keep the last three managed backups
phvm ini profile use project --backup-keep 3
```

Saved profiles are **snapshots of `php.ini` and the entire `conf.d` directory**.
Saving the same name replaces its previous contents, including removed files.
Applying a snapshot removes configuration files absent from it. Paths into the
PHP version where a snapshot was saved are replaced with paths of the current
version. If that version lacks an enabled extension, the command names it and
changes nothing. Other files in
the PHP `etc` directory, such as FPM configuration, remain unchanged. Enabled
and disabled counterparts cannot coexist in a valid profile.

Built-in development/production profiles change only `php.ini` and keep its `extension_dir`. Saving your own
snapshot under either name deliberately replaces that default. Legacy profiles
without `profile.json` use snapshot semantics when they contain `conf.d`, and
php.ini-only semantics otherwise. New snapshots record their mode explicitly.

Profile application prepares and validates a temporary configuration using
current PHP before publication, then checks the final path. Syntax/startup
errors stop application. Returned copy/publication errors restore the previous
configuration; rollback errors retain the temporary previous copy for repair.
Exact recorded extension ini/module mappings have their enabled metadata updated.
Libraries and ownership records are retained.

Backups are enabled by default and use unique `etc.backup-<time>-<id>` directories
inside the PHP version. Each includes the old configuration and available version
metadata. `--backup-keep` accepts 1–100, defaults to 5, and prunes only completed
managed backups after a successful apply. `--backup=false` creates no backup.
Legacy `etc.backup` and unrecognized backup directories are preserved. A pruning
failure is reported and may temporarily leave more backups than the limit.

Operations use the shared state lock. Directory publication uses two renames;
direct readers can observe the short interval between them. This profile workflow
does not promise automatic recovery from process death or power loss. Saving
validates file structure; PHP startup validation runs when applying the profile.

## Directory Structure

```
~/.phvm/
├── bin/                    # phvm binary
├── versions/
│   └── php/
│       ├── 8.3.15/        # Installed PHP version
│       └── 8.2.27/
├── current -> versions/php/8.3.15  # Active version symlink
├── alias/
│   └── default            # Alias files
├── deps/                   # Private OpenSSL and curl for PHP 8.0 and older
├── cache/
│   └── downloads/         # Downloaded tarballs
├── tools/
│   └── composer/
│       ├── 8.3.15/composer.phar  # Composer selected for PHP 8.3.15
│       └── 8.2.27/composer.phar  # Independent Composer for PHP 8.2.27
├── config/
│   └── phvm.toml          # phvm configuration
└── logs/                   # Build logs
```

## Configuration

Create `~/.phvm/config/phvm.toml` (or `$PHVM_DIR/config/phvm.toml`). Omitted
settings use the defaults shown below, except this example chooses four jobs
and adds `--enable-cgi`:

```toml
[general]
default_profile = "common"
parallel_jobs = 4
color = true

[remote]
mirror = "https://www.php.net"
user_agent = "phvm/1.0.0"
timeout = 60
retries = 3

[verify]
sha256 = true
gpg = true
gpg_fallback_sha256 = true

[build]
default_flags = ["--enable-cgi"]
```

The precedence is **explicit CLI flags → nonempty environment variables →
TOML → built-in defaults**. An omitted flag does not replace a configured value;
explicit `0` and `false` do. `--phvm-dir` takes precedence over `PHVM_DIR`.
All supplied TOML and environment values must be valid, even when a CLI flag
would override them. Unknown keys/tables, wrong types, invalid values and read
errors stop the command with a nonzero exit code. A missing file uses defaults.
`version` and `--help` remain available for diagnosis.

The old `config/config.toml` location is detected when `phvm.toml` is absent and
reported as an error. Move the file to `config/phvm.toml` and convert old
top-level `default_profile`, `jobs`, `verify_gpg` and `[configure].flags` to the
nested schema above. There is no silent fallback for a broken configuration.

| Setting | CLI override | Valid values / behavior |
|---------|--------------|-------------------------|
| `general.default_profile` | `install --profile`, `doctor --profile` | `minimal`, `common`, `full`; default PHP build profile |
| `general.parallel_jobs` | `install --jobs`, `ext install --jobs` | Nonnegative integer; `0` selects memory-aware automatic jobs; an explicit positive value has priority |
| `general.color` | `--color`, `--no-color[=false]` | Boolean controlling automatic colors. Both `--color=always` and `--color=never` override this setting. |
| `remote.mirror` | `--mirror` | Absolute HTTP(S) base URL without query/fragment; PHP API and source downloads |
| `remote.user_agent` | `--user-agent` | Nonempty, single-line HTTP User-Agent |
| `remote.timeout` | `--timeout` | Integer seconds, 1–86400, without any data from the server. A slow download may take longer |
| `remote.retries` | `--retries` | Integer, 0–10; retries after the initial HTTP attempt. Interrupted downloads continue from the same place when the server allows it |
| `verify.sha256` | None | Must be `true`; SHA256 is mandatory |
| `verify.gpg` | `--gpg`, `install --skip-gpg` | Boolean; PHP signature verification |
| `verify.gpg_fallback_sha256` | `--gpg-fallback-sha256` | Boolean; permit unavailable GPG verification only after successful SHA256 |
| `build.default_flags` | `install/doctor --configure-flag`, legacy `--configure` | Array of complete, single-line PHP configure arguments |

For automatic jobs (`0`), phvm uses available memory as well as CPU count:
it reserves 1 GiB and allows roughly one job per additional 2 GiB. PHP is
also capped at half the logical CPUs; PECL is capped at two jobs. If available
memory cannot be measured, automatic builds use one job. A positive `--jobs`
overrides this heuristic, including when it exceeds the memory-based value.
Memory can change during a build, so this is a starting estimate rather than
a process memory limit.

Environment variables are listed below. `PHVM_CONFIGURE_FLAGS` replaces the
TOML flags array; explicit `--configure`/`--configure-flag` arguments are merged
over it, replacing conflicting options. These settings
do not supply configure arguments to PECL extensions.

```bash
phvm config validate
phvm config show
PHVM_JOBS=2 phvm config show --effective
phvm config show --effective --profile minimal --jobs 0 --gpg=false
PHVM_CONFIGURE_FLAGS='["--with-pdo-mysql"]' phvm install 8.3 --jobs 2
phvm install 8.3 --skip-gpg
```

`config show` prints defaults plus file settings without environment/CLI
overrides; `--effective` includes them. `config show --effective` and
`config validate` accept `--profile`, `--jobs`, `--configure-flag` and legacy
`--configure` to inspect PHP
installation overrides. Displayed URL credentials are redacted.

`--skip-gpg` disables only GPG; SHA256 remains mandatory. `--skip-verify` is a
deprecated alias with the same behavior. Use one of `--gpg`, `--skip-gpg` or
`--skip-verify` per command; combining them is an error. Invalid or revoked
signatures always fail when GPG is enabled, including with fallback enabled.

## Building from Source

### Prerequisites

- Go 1.27.5 or later (the required version is declared in `go.mod`)
- Git

### Build

```bash
git clone https://github.com/hightemp/phvm.git
cd phvm
make deps
make build
```

### Install

```bash
# Install to GOBIN
make install

# Or install to ~/.phvm/bin
make install-local
```

### Development

```bash
# Run tests
make test

# Run linter
make lint

# Format code
make fmt
```

### Lifecycle scenarios

```bash
# Deterministic HTTP, build-tool and failure fixtures
make test-scenarios

# Real PHP with synthetic PHAR and compiled module fixtures
make test-runtime-scenarios

# Official Composer and PECL redis: download, build, load and uninstall
make test-native-scenarios
```

The native scenarios need Linux, network access, PHP with Phar, matching
`php-config`/`phpize`, `cc`, `make` and `autoconf`. They borrow the existing SDK
and use temporary installation roots. CI provisions the SDK on its runner and
executes all three profiles on every PR and push. Ordinary `make test` runs the
offline regressions and can skip tests whose native prerequisites are absent.

The scenario runner rejects a skipped or missing required test, including
skipped subtests. It writes the results, states and proof levels to
`reports/scenarios-<profile>-<platform>.json`, with the original Go test events
beside it in `.jsonl`. See the [scenario matrix](docs/scenario-matrix.md) for
coverage, platform limits and the separate opt-in PHP source build.

### Security checks

```bash
# Known vulnerabilities in dependencies and the Go standard library
make govulncheck

# Potential security issues in application source code
make gosec

# Run both checks
make security
```

The tools run through `go run` with versions pinned in `scripts/tool_versions.json`:
govulncheck `v1.8.0`, gosec `v2.31.0`, and golangci-lint `v2.14.0`.
Release checks also pin GoReleaser `v2.18.2` and actionlint `v1.7.12`.
No separate global installation is required. The first run downloads the
tools and their dependencies to the Go module cache.

`make gosec` remains strict and returns a nonzero status for any findings.
CI and release preflight use `make security-baseline`: the full report is kept
in `reports/gosec.json`, while new findings block the command. The reviewed
`.gosec-baseline.json` lists the remaining reviewed findings; it does not
declare them fixed. Identity includes rule, file, code, severity and confidence.
Moving source line numbers alone does not add an exception. Missing or invalid
scanner reports and analysis errors fail the check. Refreshing the baseline
requires an explicit review and is never performed by CI.

CI tests run on the minimum Go version declared in `go.mod` and current stable
Go. Release packaging uses `go.mod` and the same pinned tools as local preflight.

Integrity checks stop installation on a SHA256 mismatch, malformed Composer
checksum, or invalid/revoked GPG signature. Composer is downloaded to a unique
staging file and published only after verification; failures preserve the
previous PHAR. Concurrent failed downloads cannot change a verified PHAR.

PHP signatures use a fresh keyring from
`https://www.php.net/distributions/php-keyring.gpg`, independently of the source
mirror, in an isolated GPG home. Personal keys and configuration are not used.
With `verify.gpg_fallback_sha256 = true`, an unavailable GPG tool, missing
signature, unavailable keyring, or a release signed with a key that the PHP keyring
no longer contains (PHP 7.0, 5.6 and older) can fall back to successful SHA256
verification. phvm prints a warning in these cases. An invalid signature always stops installation. Set the fallback option to
`false` to require GPG; setting `verify.gpg = false` explicitly disables it.
Installation metadata records the actual verification result, skip reason and
signing fingerprint.

Managed version paths require a complete `X.Y.Z` version (optional `v` or `php-`
prefixes are normalized). Alias/profile names use portable ASCII letters,
digits, dots, underscores and hyphens; traversal, reserved device names and
leading/trailing dots are rejected. Managed directories and installation
configuration paths cannot be redirected through symlinks. The `current` link
must point to a registered installation. HTTP diagnostics remove URL userinfo
and redact token/password/key/signature parameters throughout error chains and
the application logger.

### Release

Before publishing, edit `VERSION` to contain a single `X.Y.Z` version without
the `v` prefix. Choose a version whose `vX.Y.Z` tag is unused both locally and
on `origin`. Local builds also use this version for `phvm version`.

```bash
# Publish the version in VERSION
make release
```

Run checks without creating a commit/tag or publishing:

```bash
make release-check
```

This runs version/source checks, dependency verification, vet, lint, race tests,
govulncheck, the gosec baseline, installer/release/checker regressions,
required deterministic lifecycle scenarios,
actionlint, GoReleaser schema validation, and snapshot packaging. The snapshot
uses `VERSION` even before its tag exists. All five archives must match installer
filenames, SHA256, executable format/architecture and embedded Go version flags;
the host binary is extracted and its `version` command executed. Checks also
require LICENSE/README and reject links, duplicates and unsafe archive paths.
Build artifacts stay in ignored `dist/`, reports in ignored `reports/`.

`make release` previews all included changes and runs this preflight before
staging. Failure creates no commit/tag and preserves the existing index. Source,
index, HEAD and VERSION changes during preflight require retrying the checks.
After success, it stages all non-ignored changes, creates a `chore: release vX.Y.Z`
commit and an annotated `vX.Y.Z` tag, then pushes the current branch and tag to
`origin` atomically. The tag push triggers `.github/workflows/release.yml`.
That workflow validates tag/committed VERSION, repeats preflight and runs archive
smoke on Linux/macOS/Windows before its publication job. Foreign binaries receive
build metadata checks locally; CI executes the matching native target on each OS.
Publication uses pinned GoReleaser to rebuild from the checked tag; snapshot
artifacts are validation outputs rather than the final uploaded bytes.
Existing local or remote tags are rejected before committing. If the push
fails, the local commit and tag remain, and the command prints how to retry.
Update `VERSION` before each new release.

Test the automation using temporary local Git repositories:

```bash
make test-release
make test-installers
make test-checks
```

## PHP Build Requirements

For the current PHP version, run

```bash
phvm doctor
```

For a new build, pass the target version and profile.

```bash
phvm doctor --php 8.5.11 --profile common
phvm doctor --php 8.5 --profile minimal
phvm doctor --php 8.5.11 --profile common --configure="--without-curl"
```

By default, `phvm doctor` checks the **current** PHP selected in the effective
`PHVM_DIR` (`--phvm-dir` takes precedence). `--php current` selects it explicitly.
A missing, broken or unsafe current produces exit code 1 with instructions to
use `phvm use <version>` or pass `--php X.Y[.Z]`; it never falls back to another
version or a default alias. Checking current does not switch it.

For an installed `X.Y.Z`, doctor also checks the files needed by `ext install`. On
Unix it runs `phpize` and `php-config` of that version and looks for the headers.
On Windows it builds and loads a small test module, if the PHP SDK is in the download
cache; `--fix` puts it there. Failures return exit code 1.

`--php` also accepts an uninstalled `X.Y` branch or `X.Y.Z` release without
contacting php.net. An explicit version overrides current, including when no
current is set. A branch checks that branch's
requirements; use a full release to inspect its existing private dependency
directory. The profile and configure flags follow the configuration precedence
above. `minimal` disables default extensions; enabling an extension through
`--configure` adds its dependencies to the check. `common` requires its selected
curl/OpenSSL/zlib/XML/mbstring/bzip2/readline/SQLite/iconv libraries; `full` also
checks GD, ICU/C++, GMP, gettext, PostgreSQL, sodium, XSL and ZIP dependencies.

An unusable or missing required tool/library returns exit code **1**. Optional
tools produce warnings. Options whose libraries phvm does not know, such as
`--with-ldap`, are listed as `NOT CHECKED`. `install` runs the same checks after version resolution
and before downloading PHP source or building dependencies; an already installed
version is left alone unless `--force` is requested.

On Unix, doctor prints `CC`, its executable/symlink target, the linker reported by the
compiler, `CXX`, `PKG_CONFIG`, selected `.pc` paths, `PATH`, compiler/linker flags
and pkg-config search variables. It uses the builder's merged configure flags
and environment, including existing private dependencies. Library checks compile
and link a small C program, including bzip2 (`BZ2_bzlibVersion`); they never run
the resulting program. A `.pc` file alone is not enough. Missing headers,
symbols, libraries and linker dependencies are reported as `UNUSABLE` with the
compiler error. Toolchain conflicts receive a selection/flags hint; they are
excluded from the automatic missing-package command.

The version checks follow PHP's configure requirements. Examples include libcurl
7.29.0 for PHP 8.3 and 7.61.0 for PHP 8.4+, libxml 2.9.4/OpenSSL 1.1.1/zlib 1.2.11
for PHP 8.4+, SQLite 3.7.17 and ICU 57.1 for PHP 8.5. Known unsupported libzip
versions 1.3.1 and 1.7.0 are rejected. Sources: [PHP cURL requirements](https://www.php.net/manual/en/curl.requirements.php),
[PHP 8.3 configure macros](https://github.com/php/php-src/blob/PHP-8.3/build/php.m4),
[PHP 8.3 cURL configure](https://github.com/php/php-src/blob/PHP-8.3/ext/curl/config.m4),
[PHP 8.5 configure macros](https://github.com/php/php-src/blob/PHP-8.5/build/php.m4),
[ZIP configure](https://github.com/php/php-src/blob/PHP-8.5/ext/zip/config.m4).

Explicit library `*_CFLAGS`/`*_LIBS` pairs (for example `CURL_CFLAGS` and
`CURL_LIBS`) are honored as PHP configure does: the link probe uses them and
reports that pkg-config version metadata was bypassed. For older PHP releases,
not-yet-built private OpenSSL/curl are shown as **DEFERRED**; PHP configure checks
them after phvm builds them. Doctor does not build or download those libraries.
PHP 8.0 and older are patched during the build to work with current ICU, libxml2
and GMP packages.

The examples below target PHP 8.3. For `common`,
run the first command for your platform. For `full`, run both commands.
Check the result with `phvm doctor --php 8.3 --profile common` or
`phvm doctor --php 8.3 --profile full`. Adjust the version and flags to match
your build.

PHP 8.0 and older also need Perl when phvm builds the private OpenSSL, as in
`common` and `full`. Install `perl-core` on Fedora/RHEL and `perl` on other Linux systems.

### Preparing build dependencies

The CLI syntax is shared across Linux, macOS and Windows. A plain `doctor`
checks the selected target without installing packages. The two opt-in flags
below allow system changes. Use either the separate preparation step or the
combined installation:

```sh
phvm doctor --php 8.4 --profile minimal
phvm doctor --php 8.4 --profile minimal --fix
phvm install 8.4 --profile minimal

# Alternatively, prepare and build in one command
phvm install 8.4 --profile minimal --install-deps
```

On Linux, package installation uses apt-get, dnf, yum, pacman, zypper or apk for
known distributions and invokes sudo when needed. On RHEL, Oracle Linux, Rocky and
AlmaLinux, phvm enables EPEL and CodeReady Builder if packages are missing. On macOS, install the Xcode
Command Line Tools and Homebrew first. The flags install known required
packages and repeat the checks. Toolchain conflicts may still require
manual correction. Private dependencies stay under phvm's control.

### Native Windows builds

After [installing phvm](#installation) for Windows x64 and
[initializing PowerShell](#shell-setup), run:

```powershell
phvm doctor --php 8.4 --profile minimal
phvm install 8.4 --profile minimal --install-deps
phvm use 8.4
php -v
php --ini
```

The Windows build targets x64 non-thread-safe CLI releases. PHP 7.0
through 8.6 are supported, and `--install-deps` installs the matching compiler:

| PHP | Compiler | Installed with |
| --- | --- | --- |
| 7.0, 7.1 | VC++ 2015 (vc14) | VS 2017 Build Tools |
| 7.2–7.4 | VC++ 2017 (vc15) | VS 2017 Build Tools |
| 8.0–8.3 | VS 2019 (vs16) | VS 2019 Build Tools |
| 8.4, 8.5 | VS 2022 (vs17) | VS 2022 Build Tools |
| 8.6 | VS 2026 (vs18) | VS 2026 Build Tools |

Branches before 8.3 no longer receive security fixes from PHP, and their pinned
libraries, such as OpenSSL 1.0.2 and 1.1.1, are equally old. The [PHP toolchain matrix](https://wiki.php.net/internals/windows/php-windows-builder)
describes the compiler requirements.

- `doctor` uses vswhere and a compile/link probe. `--fix` or `--install-deps`
  can install Visual Studio C++ Build Tools, ATL and the Windows SDK, or add
  missing components to the selected installation. PowerShell checks Microsoft's
  Authenticode signature before launching the installer. Approve the UAC prompt
  if requested. If Windows requires a restart, restart manually and retry.
- phvm downloads the [PHP SDK](https://github.com/php/php-sdk-binary-tools)
  and library archives to `cache\downloads`. It checks the SHA256 pins in
  [winbuild](internal/winbuild/plan.go) and [packages.lock](internal/winbuild/packages.lock)
  before extraction. `doctor --fix` can populate this cache in advance.
  The normal PHP source checksum and GPG policy still apply to the
  `.tar.gz` source release. The Windows builder never fetches a prebuilt PHP runtime.
- The installation root and `TEMP` may contain spaces and non-ASCII characters.
  When `TEMP` is unsuitable for the PHP SDK, phvm builds in a private directory
  under `ProgramData`. A non-ASCII installation root needs Windows 10 1903 or
  newer. The number of jobs depends on free memory. Use
  `--jobs 2` to select two MSVC compilation workers. `minimal` builds the CLI,
  `common` adds modules including OpenSSL, curl, mbstring and SQLite, and
  `full` also requests GD, intl, ZIP and additional database drivers.
  Unix-specific features such as FPM and pcntl are unavailable. Use simple
  switches such as `--configure-flag=--enable-bcmath`. Custom toolchain paths
  and shell expressions are rejected. phvm stops before compilation if PHP
  does not know a switch or leaves a requested module disabled.
- phvm adds the version's `etc` directory to the Windows ini search path in
  the extracted source tree. It builds with MSVC and nmake, stages `bin\php.exe`,
  the runtime DLLs, `ext`, `etc\php.ini`, `etc\conf.d` and `SDK\phpize.bat`,
  then verifies the CLI and module API before and after publication.
  `use` creates a local directory junction. Close running PHP processes before
  removing or replacing a version. `uninstall` leaves a busy version intact.
- `ext install` uses `SDK\phpize.bat` of the selected version. `composer install`
  creates `bin\composer.bat` for cmd and PowerShell.
- To refresh the library pins, run `python3 scripts/update_windows_deps.py`,
  review the diff and rebuild the affected branches.

### Ubuntu/Debian

```bash
# common
sudo apt-get install -y \
    build-essential autoconf bison re2c pkg-config tar xz-utils \
    libxml2-dev libsqlite3-dev libcurl4-openssl-dev libonig-dev \
    libssl-dev zlib1g-dev libbz2-dev libreadline-dev

# Additional packages for full
sudo apt-get install -y \
    libpng-dev libicu-dev libgmp-dev gettext libpq-dev \
    libsodium-dev libxslt1-dev libzip-dev
```

### macOS

Use the Xcode Command Line Tools for the compiler and `make`.

```bash
# common
brew install autoconf bison re2c pkgconf libxml2 sqlite curl oniguruma \
    openssl@3 zlib bzip2 readline libiconv

# Additional packages for full
brew install libpng icu4c gmp gettext libpq libsodium libxslt libzip
```

If `doctor` cannot find a [keg-only Homebrew dependency](https://docs.brew.sh/How-to-Build-Software-Outside-Homebrew-with-Homebrew-keg-only-Dependencies),
use `brew --prefix <formula>` to locate it. Add its `lib/pkgconfig` directory
to `PKG_CONFIG_PATH` or supply its include and library paths through `CPPFLAGS`
and `LDFLAGS`. Use the same environment for `doctor` and `install`.

### Fedora/RHEL

```bash
# common
sudo dnf install -y \
    gcc make autoconf bison re2c pkgconf-pkg-config tar xz \
    libxml2-devel sqlite-devel libcurl-devel oniguruma-devel \
    openssl-devel zlib-devel bzip2-devel readline-devel

# Additional packages for full
sudo dnf install -y \
    gcc-c++ libpng-devel libicu-devel gmp-devel gettext-devel \
    libpq-devel libsodium-devel libxslt-devel libzip-devel
```

Package availability depends on your release and enabled repositories.
On Fedora releases using zlib-ng, the compatible development package is
[`zlib-ng-compat-devel`](https://packages.fedoraproject.org/pkgs/zlib-ng/zlib-ng-compat-devel/).

### Optional GD features

The `full` profile enables GD. For [JPEG or FreeType support in PHP 8.3](https://github.com/php/php-src/blob/PHP-8.3/ext/gd/config.m4),
install the corresponding package and pass the same flag to `doctor` and
`install`.

| Additional flag | Ubuntu/Debian | macOS (Homebrew) | Fedora/RHEL |
|-----------------|---------------|------------------|-------------|
| `--configure-flag=--with-jpeg` | `libjpeg-dev` | `jpeg-turbo` | `libjpeg-turbo-devel` |
| `--configure-flag=--with-freetype` | `libfreetype-dev` | `freetype` | `freetype-devel` |

## Environment Variables

| Variable | Description | Default |
|----------|-------------|---------|
| `PHVM_DIR` | phvm installation directory | `$XDG_DATA_HOME/phvm` or `~/.phvm`, see [Installation](#installation) |
| `PHVM_VERSION` | Version to install (installer) | `latest` |
| `PHVM_PROFILE` | `general.default_profile` | `common` |
| `PHVM_JOBS` | `general.parallel_jobs` | `0` (builder default) |
| `PHVM_COLOR` | `general.color` | `true` |
| `PHVM_MIRROR` | `remote.mirror` | `https://www.php.net` |
| `PHVM_USER_AGENT` | `remote.user_agent` | `phvm/1.0.0` |
| `PHVM_TIMEOUT` | `remote.timeout`, seconds without data | `60` |
| `PHVM_RETRIES` | `remote.retries` | `3` |
| `PHVM_GPG` | `verify.gpg` | `true` |
| `PHVM_GPG_FALLBACK_SHA256` | `verify.gpg_fallback_sha256` | `true` |
| `PHVM_CONFIGURE_FLAGS` | `build.default_flags`, JSON array of strings | `[]` |

Empty configuration environment variables are treated as unset. Use `true` or
`false` for booleans (`1`/`0` and Go boolean spellings are also accepted).

## Troubleshooting

### Build fails with missing dependencies

Run `phvm doctor --php 8.5.11 --profile common` with the version and profile
you intend to build. Install missing dependencies using your package manager.
When an existing library is `UNUSABLE`, inspect the reported compiler, linker,
`.pc` file and flags before installing packages again. The command does not change
your shell or system configuration.

On a failed build, phvm prints the failing stage, one relevant error, a likely
cause and the path to `~/.phvm/logs/install-<version>.log` (or `$PHVM_DIR/logs`).
The terminal output stays short even if `make` emits hundreds of repeated linker
errors. The file retains the complete build-tool output, including private
dependency builds; when `configure` fails, its `config.log` is appended there
so the compiler/linker detail is available in one place. The install log is
created with owner-only permissions and redacts URL credentials, labelled
tokens/passwords and known sensitive environment values. The original
source-generated `config.log` may still contain raw values, so review it before
sharing. If the install log cannot be opened safely, the error says it is
unavailable instead of pointing to a nonexistent full log.

Before extracting PHP or PECL sources, phvm checks the free space on the
temporary/build filesystem and the installation filesystem using the verified
archive size plus a safety allowance; forced PHP reinstalls also account for
the existing installation's files. It checks the installation filesystem
again immediately before publishing PHP or an extension. An insufficient-space
error reports the phase, filesystem path and estimated required/available MiB.
This estimate cannot guarantee that another process will not consume space
while compilation runs.

### libcurl is reported by pkg-config but PHP cannot link it

`configure: error: The libcurl check failed` can occur when an old
`/usr/local/lib/pkgconfig/libcurl.pc` remains after its library was removed.
Having the curl command or a runtime `libcurl.so.4` does not supply the headers
and `libcurl.so` linker file required for a build.

On Ubuntu/Debian, install the development package:

```bash
sudo apt-get install libcurl4-openssl-dev
```

If Homebrew tools or stale `/usr/local` metadata interfere with system
dependencies, select the system tools and pkg-config directories for this
command. For Ubuntu/Debian on amd64:

```bash
PATH="/usr/bin:/bin:$PATH" \
PKG_CONFIG_PATH= \
PKG_CONFIG_LIBDIR="/usr/lib/x86_64-linux-gnu/pkgconfig:/usr/lib/pkgconfig:/usr/share/pkgconfig" \
phvm install 8.5.11 --jobs 2
```

Use the same environment with `phvm doctor --php 8.5.11` to check dependencies
before building. On other architectures, replace `x86_64-linux-gnu` with the system's
multiarch directory name (`cc -print-multiarch`).

### Permission denied errors

Ensure `~/.phvm` is owned by your user:

```bash
sudo chown -R $USER:$USER ~/.phvm
```

### PHP not found after installation

Make sure you've added the shell init script to your profile and restarted your shell.

### Extension installation fails

PECL builds require `phpize`, `php-config` and development headers matching
the PHP version selected by `--php` or the current version if omitted. Run
`phvm doctor --php X.Y.Z` with the full version to check them.

- **"no release of ... supports PHP ..."** means that the newest release does not
  declare support for your PHP yet. Use `--version` to try a release anyway.
- The range is the package author's statement. If the selected release does not
  compile, choose an older one with `--version`. System libraries are not part of
  the selection: install the development packages named in the build log.
- A failed build or test load leaves the installed extension and its configuration
  unchanged. The log is in `~/.phvm/logs/ext-<name>-<php version>.log`.

### PHP "does not start" in `phvm use`

`use` runs the selected PHP before switching. The usual cause is a system library
that was upgraded or removed after the build. Rebuild with
`phvm install <version> --force`.

## Contributing

Contributions are welcome! Please feel free to submit a Pull Request.

## License

MIT License - see [LICENSE](LICENSE) for details.

## Acknowledgments

- Inspired by [nvm](https://github.com/nvm-sh/nvm) for Node.js
- PHP source from [php.net](https://www.php.net/)
- Extensions from [PECL](https://pecl.php.net/)
