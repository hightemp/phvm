import hashlib
import io
import os
from pathlib import Path
import shutil
import subprocess
import tarfile
import tempfile
import unittest
import zipfile
import warnings
import sys


REPO = Path(__file__).resolve().parents[2]


class InstallerIntegrityTests(unittest.TestCase):
    def check_installer(self, powershell, case, downloader="curl"):
        with tempfile.TemporaryDirectory(prefix="phvm-installer-test-") as directory:
            root = Path(directory)
            phvm = root / ("phvm's directory" if powershell else "phvm")
            binary = phvm / "bin" / ("phvm.exe" if powershell else "phvm")
            binary.parent.mkdir(parents=True)
            binary.write_bytes(b"previous binary")
            binary.chmod(0o755)
            asset = "phvm_1.2.3_windows_amd64.zip" if powershell else "phvm_1.2.3_linux_amd64.tar.gz"
            archive = root / asset
            if powershell:
                with zipfile.ZipFile(archive, "w") as out:
                    out.writestr("phvm.exe", b"new binary")
                    if case == "duplicate binary":
                        with warnings.catch_warnings():
                            warnings.simplefilter("ignore", UserWarning)
                            out.writestr("phvm.exe", b"different binary")
            else:
                with tarfile.open(archive, "w:gz") as out:
                    info = tarfile.TarInfo("phvm")
                    info.mode = 0o755
                    info.size = len(b"new binary")
                    if case == "symlink binary":
                        info.type = tarfile.SYMTYPE
                        info.linkname = str(root / "outside")
                        info.size = 0
                    out.addfile(info, io.BytesIO(b"new binary"))
                    if case == "duplicate binary": out.addfile(info, io.BytesIO(b"new binary"))
            digest = hashlib.sha256(archive.read_bytes()).hexdigest()
            if case == "bad hash": digest = "a" * 64
            if case == "invalid hash": digest = "wrong"
            filename = asset if case != "missing entry" else "other-" + asset
            if case == "invalid filename": filename = "**" + asset
            content = f"{digest}  {filename}\n"
            if case == "duplicate checksum": content += content
            if case == "truncated": archive.write_bytes(archive.read_bytes()[:20])
            checksums = root / "checksums.txt"
            checksums.write_text(content)
            env = dict(os.environ, PHVM_DIR=str(phvm), PHVM_VERSION="v1.2.3", PHVM_FIXTURE_ARCHIVE=str(archive), PHVM_FIXTURE_CHECKSUMS=str(checksums), PHVM_FIXTURE_CASE=case)
            trace = root / "requests"
            env["PHVM_FIXTURE_REQUESTS"] = str(trace)
            if case == "latest": env["PHVM_VERSION"] = "latest"
            if powershell:
                runner = root / "test.ps1"
                runner.write_text("""
function Invoke-WebRequest {
    [CmdletBinding()]
    param($Uri, $OutFile, [switch]$UseBasicParsing, $MaximumRedirection, [switch]$PassThru)
    if ($MaximumRedirection -ne 0) { throw 'automatic redirects enabled' }
    $case = $env:PHVM_FIXTURE_CASE
    if ($case -in @('https redirect', 'http redirect', 'redirect loop')) {
        Add-Content -LiteralPath $env:PHVM_FIXTURE_REQUESTS -Value $Uri
        if ($Uri.Host -eq 'github.com' -or $case -eq 'redirect loop') {
            # Windows PowerShell 5.1 reports an error and returns the redirect.
            Write-Error -ErrorId MaximumRedirectExceeded -Message 'Maximum redirects exceeded'
            $scheme = if ($case -eq 'http redirect') { 'http' } else { 'https' }
            $target = $scheme + '://cdn.fixture.test' + $Uri.AbsolutePath
            return [pscustomobject]@{StatusCode=302;Headers=@{Location=$target}}
        }
    }
    $file = if ($Uri.ToString().EndsWith('checksums.txt')) { $env:PHVM_FIXTURE_CHECKSUMS } else { $env:PHVM_FIXTURE_ARCHIVE }
    if ($Uri.ToString().EndsWith('checksums.txt') -and $env:PHVM_FIXTURE_CASE -eq 'failed checksum download') { throw 'download failed' }
    Copy-Item -LiteralPath $file -Destination $OutFile
    return [pscustomobject]@{StatusCode=200;Headers=@{}}
}
. $args[0]
Install-Phvm
""")
                cmd = [shutil.which("pwsh"), "-NoProfile", "-File", str(runner), str(REPO / "scripts/install.ps1")]
            else:
                tools = root / "tools"
                tools.mkdir()
                curl = tools / "curl"
                curl.write_text("""#!/usr/bin/env python3
import os, pathlib, shutil, sys
args=sys.argv[1:]
url=next(arg for arg in args if arg.startswith('https://'))
dest=args[args.index('-o')+1]
checks=url.endswith('/checksums.txt')
if checks and os.environ['PHVM_FIXTURE_CASE']=='failed checksum download': sys.exit(22)
shutil.copyfile(os.environ['PHVM_FIXTURE_CHECKSUMS' if checks else 'PHVM_FIXTURE_ARCHIVE'],dest)
""")
                curl.chmod(0o755)
                uname = tools / "uname"
                uname.write_text("#!/bin/sh\nif [ \"$1\" = -s ]; then echo Linux; else echo x86_64; fi\n")
                uname.chmod(0o755)
                env["PATH"] = str(tools) + os.pathsep + env["PATH"]
                if downloader == "wget":
                    curl.unlink()
                    # This PATH genuinely contains no curl, without changing the host.
                    for tool in ["mkdir", "mktemp", "rm", "tar", "gzip", "chmod", "mv", "awk", "tr", "grep", "sed", "sha256sum", "basename"]:
                        location = shutil.which(tool)
                        if not location: self.skipTest(f"fixture needs {tool}")
                        (tools / tool).symlink_to(location)
                    (tools / "python3").symlink_to(sys.executable)
                    wget = tools / "wget"
                    wget.write_text("""#!/usr/bin/env python3
import os, pathlib, shutil, sys
args=sys.argv[1:]
if '--max-redirect=0' not in args or '--server-response' not in args: sys.exit(99)
url=args[-1]
dest=args[args.index('-O')+1]
case=os.environ['PHVM_FIXTURE_CASE']
with open(os.environ['PHVM_FIXTURE_REQUESTS'],'a') as trace: trace.write(url+'\\n')
if case=='redirect loop' or (case in ('https redirect','http redirect','relative redirect') and 'github.com/' in url):
    location=url if case=='redirect loop' else ('http://evil.invalid/archive' if case=='http redirect' else ('/resolved/'+url.rsplit('/',1)[-1] if case=='relative redirect' and '/resolved/' not in url else 'https://cdn.fixture.test/'+url.rsplit('/',1)[-1]))
    print('  HTTP/1.1 302 Found\\n  Location: '+location, file=sys.stderr)
    sys.exit(8)
checks=url.endswith('/checksums.txt')
if checks and case=='failed checksum download': sys.exit(8)
print('  HTTP/1.1 200 OK',file=sys.stderr)
if url.endswith('/latest'): pathlib.Path(dest).write_text('{"tag_name": "v1.2.3"}\\n')
else: shutil.copyfile(os.environ['PHVM_FIXTURE_CHECKSUMS' if checks else 'PHVM_FIXTURE_ARCHIVE'],dest)
""")
                    wget.chmod(0o755)
                    env["PATH"] = str(tools)
                cmd = ["bash", str(REPO / "scripts/install.sh")]
                if downloader == "wget": cmd[0] = shutil.which("bash")
            result = subprocess.run(cmd, env=env, capture_output=True, text=True, encoding="utf-8", errors="replace", timeout=20)
            if case in ("valid", "latest", "https redirect", "relative redirect"):
                self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
                self.assertEqual(binary.read_bytes(), b"new binary")
                if powershell:
                    exe = str(binary).replace("'", "''")
                    directory = str(phvm).replace("'", "''")
                    self.assertIn(f"Invoke-Expression (& '{exe}' --phvm-dir '{directory}' init powershell | Out-String)", result.stdout)
            else:
                self.assertNotEqual(result.returncode, 0, result.stdout + result.stderr)
                self.assertEqual(binary.read_bytes(), b"previous binary", "untrusted archive changed active binary")
            if downloader == "wget" or (powershell and "redirect" in case):
                requests = trace.read_text().splitlines() if trace.exists() else []
                self.assertTrue(requests, "wget fallback was not used")
                self.assertTrue(all(url.startswith('https://') for url in requests), requests)
                if case == "http redirect": self.assertEqual(len(requests), 1)
                if case == "redirect loop": self.assertLessEqual(len(requests), 10)

    def run_bash(self, root, **settings):
        tools = root / "tools"
        tools.mkdir(exist_ok=True)
        fixture = root / "archive.tar.gz"
        with tarfile.open(fixture, "w:gz") as out:
            info = tarfile.TarInfo("phvm")
            info.mode, info.size = 0o755, len(b"new binary")
            out.addfile(info, io.BytesIO(b"new binary"))
        (root / "sums").write_text(f"{hashlib.sha256(fixture.read_bytes()).hexdigest()}  phvm_1.2.3_linux_amd64.tar.gz\n")
        (tools / "curl").write_text(f"""#!/bin/sh
while [ $# -gt 0 ]; do case $1 in -o) out=$2;; https://*) url=$1;; esac; shift; done
case $url in *checksums.txt) cp '{root}/sums' "$out";; *) cp '{fixture}' "$out";; esac
""")
        (tools / "uname").write_text("#!/bin/sh\n[ \"$1\" = -s ] && echo Linux || echo x86_64\n")
        for tool in tools.iterdir(): tool.chmod(0o755)
        env = {k: v for k, v in os.environ.items() if k not in ("PHVM_DIR", "XDG_DATA_HOME", "SHELL")}
        env.update(HOME=str(root / "home"), PHVM_VERSION="v1.2.3", PATH=str(tools) + os.pathsep + os.environ["PATH"], **settings)
        return subprocess.run(["bash", str(REPO / "scripts/install.sh")], env=env, cwd=root, capture_output=True, text=True, timeout=20)

    def test_bash_installer_selects_and_prints_root(self):
        if os.name == "nt": self.skipTest("Bash fixture runs on Unix")
        for existing, settings, want in [
            ([], {}, "home/.phvm"),
            ([], {"XDG_DATA_HOME": "{root}/data dir"}, "data dir/phvm"),
            (["home/.phvm"], {"XDG_DATA_HOME": "{root}/data"}, "home/.phvm"),
            (["home/.phvm", "data/phvm"], {"XDG_DATA_HOME": "{root}/data"}, "data/phvm"),
            ([], {"XDG_DATA_HOME": "relative"}, "home/.phvm"),
            ([], {"XDG_DATA_HOME": "{root}/data", "PHVM_DIR": "{root}/it's mine"}, "it's mine"),
            ([], {"PHVM_DIR": "local"}, "local"),
        ]:
            with self.subTest(settings=settings, existing=existing), tempfile.TemporaryDirectory(prefix="phvm-installer-root-") as directory:
                root = Path(directory).resolve()
                (root / "home").mkdir()
                (root / "home/.bashrc").touch()
                for name in existing: (root / name).mkdir(parents=True)
                result = self.run_bash(root, SHELL="/bin/bash", **{k: v.replace("{root}", str(root)) for k, v in settings.items()})
                self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
                binary = root / want / "bin/phvm"
                self.assertTrue(binary.is_file(), result.stdout)
                # The printed line must survive spaces and quotes.
                binary.write_text("#!/bin/sh\nprintf 'ROOT=\"%s\"; ARGS=\"%s\"' \"$2\" \"$*\"\n")
                line = next(line for line in result.stdout.splitlines() if "eval" in line)
                check = subprocess.run(["bash", "-c", line + '; printf "%s|%s" "$ROOT" "$ARGS"'], capture_output=True, text=True, timeout=10, cwd="/")
                self.assertEqual(check.stdout, f"{root / want}|--phvm-dir {root / want} init bash", check.stderr)

    def test_busybox_wget_asks_for_curl(self):
        if os.name == "nt": self.skipTest("Bash fixture runs on Unix")
        with tempfile.TemporaryDirectory(prefix="phvm-installer-busybox-") as directory:
            tools = Path(directory)
            for tool in ["grep", "rm"]: (tools / tool).symlink_to(shutil.which(tool))
            (tools / "wget").write_text("#!/bin/sh\necho 'BusyBox v1.37.0 multi-call binary.' >&2\nexit 1\n")
            (tools / "wget").chmod(0o755)
            result = subprocess.run([shutil.which("bash"), str(REPO / "scripts/install.sh")], env={"HOME": directory, "PATH": directory}, capture_output=True, text=True, timeout=20)
            self.assertNotEqual(result.returncode, 0)
            self.assertIn("install curl", result.stderr)

    def test_bash_installer_checks_before_publication(self):
        if os.name == "nt": self.skipTest("Bash fixture runs on Unix")
        for case in ["valid", "bad hash", "invalid hash", "missing entry", "invalid filename", "duplicate checksum", "failed checksum download", "truncated", "duplicate binary", "symlink binary"]:
            with self.subTest(case=case): self.check_installer(False, case)

    def test_powershell_installer_checks_before_publication(self):
        if not shutil.which("pwsh"): self.skipTest("PowerShell is unavailable; native CI runs this fixture")
        for case in ["valid", "bad hash", "invalid hash", "missing entry", "invalid filename", "duplicate checksum", "failed checksum download", "truncated", "duplicate binary", "https redirect", "http redirect", "redirect loop"]:
            with self.subTest(case=case): self.check_installer(True, case)

    def test_powershell_installer_uses_x64_on_arm(self):
        if not shutil.which("pwsh"): self.skipTest("PowerShell is unavailable; native CI runs this fixture")
        script = str(REPO / "scripts/install.ps1").replace("'", "''")
        for arch in ("X64", "Arm64"):
            with self.subTest(arch=arch):
                command = f"$ErrorActionPreference = 'Stop'; . '{script}'; 'platform=' + (Get-Platform '{arch}')"
                result = subprocess.run([shutil.which("pwsh"), "-NoProfile", "-Command", command], capture_output=True, text=True, timeout=60)
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertIn("platform=windows_amd64", result.stdout.splitlines())

    def test_wget_fallback_without_curl(self):
        if os.name == "nt": self.skipTest("Bash fixture runs on Unix")
        for case in ["valid", "latest", "bad hash", "invalid hash", "missing entry", "duplicate checksum", "failed checksum download", "truncated", "duplicate binary", "symlink binary", "https redirect", "relative redirect", "http redirect", "redirect loop"]:
            with self.subTest(case=case): self.check_installer(False, case, "wget")


if __name__ == "__main__":
    unittest.main()
