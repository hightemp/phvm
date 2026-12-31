# The only elevated process is Microsoft's signed bootstrapper. All decisions
# about components and install paths come from the toolchain, never php-src.
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
# phvm can inherit PowerShell 7's module path even though this child runs
# Windows PowerShell. Use its own built-in cmdlets for signature verification.
$env:PSModulePath = "$PSHOME\Modules"
$major = [int]$env:PHVM_VS_MAJOR
if ($major -notin 15,16,17,18) { throw 'Unsupported Visual Studio channel' }
$vswhere = Join-Path ${env:ProgramFiles(x86)} 'Microsoft Visual Studio\Installer\vswhere.exe'
$range = "[$major,$($major+1))"
$instance = $null
if (Test-Path -LiteralPath $vswhere) {
    $instance = & $vswhere -products '*' -version $range -latest -property installationPath
}
$setup = $env:PHVM_VS_SETUP
$signature = Get-AuthenticodeSignature -LiteralPath $setup
if ($signature.Status -ne 'Valid' -or $signature.SignerCertificate.Subject -notmatch '^CN=Microsoft Corporation,') {
    throw 'Build Tools Authenticode verification failed'
}
$components = @($env:PHVM_VS_COMPONENTS -split ' ')
if (-not $components -or $components -notmatch '^[A-Za-z0-9.]+$') { throw 'Invalid Visual Studio component list' }
$arguments = @('--wait', '--norestart', '--nocache', '--quiet')
if ($instance) {
    $arguments = @('modify', '--installPath', ('"' + $instance + '"')) + $arguments
}
foreach ($component in $components) { $arguments += @('--add', "Microsoft.VisualStudio.Component.$component") }
$installer = Start-Process -FilePath $setup -ArgumentList $arguments -Verb RunAs -Wait -PassThru
if ($installer.ExitCode -eq 3010) { throw 'Restart Windows to finish installing Visual Studio Build Tools, then retry phvm' }
if ($installer.ExitCode -ne 0) { throw "Visual Studio Build Tools installer failed ($($installer.ExitCode))" }
