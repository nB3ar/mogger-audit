# Only the hosted runner exercises the real Windows installation paths.
param([string]$LocalCompiler)

$ErrorActionPreference = 'Stop'
$dist = Join-Path $PSScriptRoot '..\dist'
$manifest = Get-Content -LiteralPath (Join-Path $dist 'latest.json') -Raw | ConvertFrom-Json
if ($LocalCompiler) {
    $id = 'MoggerTest-' + [guid]::NewGuid().ToString('N')
    $setup = Join-Path $dist "$id.exe"
    $app = Join-Path $env:LOCALAPPDATA $id
    $link = Join-Path $app 'Mogger Companion.lnk'
    $registration = "HKCU:\Software\$id\Uninstall"
    $run = "HKCU:\Software\$id\Run"
    & $LocalCompiler /V2 /WX "/DVERSION=$($manifest.version)" "/DLOCAL_TEST_ID=$id" "$PSScriptRoot\setup.nsi"
    if ($LASTEXITCODE -ne 0 -or !(Test-Path -LiteralPath $setup)) { throw 'Test installer build failed' }
} else {
    if ($env:GITHUB_ACTIONS -ne 'true' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted') {
        throw 'Testing the real installation paths requires a GitHub-hosted runner. For local testing, see Test Setup in RELEASING.md.'
    }
    $setup = Join-Path $dist 'MoggerCompanion-Setup.exe'
    $app = Join-Path $env:LOCALAPPDATA 'MoggerAudit'
    $link = Join-Path ([Environment]::GetFolderPath('Programs')) 'Mogger Companion.lnk'
    $registration = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\MoggerAudit'
    $run = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run'
}
$exe = Join-Path $app 'MoggerAudit.exe'
$uninstaller = Join-Path $app 'Uninstall.exe'

function Get-MoggerStartup {
    (Get-ItemProperty -LiteralPath $run -Name MoggerAudit -ErrorAction SilentlyContinue).MoggerAudit
}
function Invoke-MoggerSetup([string]$Path) {
    $process = Start-Process -FilePath $Path -ArgumentList '/S' -Wait -PassThru -WindowStyle Hidden
    if ($process.ExitCode -ne 0) { throw "$Path returned $($process.ExitCode)" }
}

if ((Test-Path -LiteralPath $app) -or (Test-Path -LiteralPath $link) -or
    (Test-Path -LiteralPath $registration) -or (Get-MoggerStartup)) {
    throw 'Existing install detected. Refusing to modify it.'
}

Invoke-MoggerSetup $setup
if ((Get-FileHash -LiteralPath $exe).Hash -ne $manifest.sha256) { throw 'Wrong EXE in Setup' }
foreach ($path in @((Join-Path $dist 'MoggerCompanion-Setup.exe'), $exe)) {
    $info = (Get-Item -LiteralPath $path).VersionInfo
    $fileVersion = $info.FileMajorPart, $info.FileMinorPart, $info.FileBuildPart, $info.FilePrivatePart -join '.'
    $productVersion = $info.ProductMajorPart, $info.ProductMinorPart, $info.ProductBuildPart, $info.ProductPrivatePart -join '.'
    $expected = $manifest.version + '.0'
    if ($info.FileVersion -ne $manifest.version -or $info.ProductVersion -ne $manifest.version -or
        $fileVersion -ne $expected -or $productVersion -ne $expected) {
        throw "Windows version metadata for $path does not match release $($manifest.version)"
    }
}
if (Get-MoggerStartup) { throw 'Fresh install enabled startup' }
if (Test-Path -LiteralPath "$app\config.json") { throw 'Setup created sync settings' }
if (!(Test-Path -LiteralPath $link)) { throw 'Missing Start menu shortcut' }
$entry = Get-ItemProperty -LiteralPath $registration
if ($entry.DisplayVersion -ne $manifest.version -or $entry.InstallLocation -ne $app -or
    $entry.UninstallString -ne ('"' + $uninstaller + '"')) { throw 'Incorrect Installed apps entry' }

# Simulate an existing user who chose startup and has a pending queue.
$startup = '"' + $exe + '"'
if (!(Test-Path -LiteralPath $run)) { New-Item -Path $run | Out-Null }
Set-ItemProperty -LiteralPath $run -Name MoggerAudit -Value $startup
Set-Content -LiteralPath "$app\state.json" -Value 'keep pending records' -NoNewline
Invoke-MoggerSetup $setup
if ((Get-MoggerStartup) -ne $startup) { throw 'Upgrade lost startup choice' }

Invoke-MoggerSetup $uninstaller
foreach ($path in @($exe, $uninstaller, $link, $registration)) {
    if (Test-Path -LiteralPath $path) { throw "Uninstall left $path" }
}
if (Get-MoggerStartup) { throw 'Uninstall left startup entry' }
if ((Get-Content -LiteralPath "$app\state.json" -Raw) -ne 'keep pending records') {
    throw 'Setup or uninstall changed queued data'
}
if ($LocalCompiler) {
    Remove-Item -LiteralPath "$app\state.json"
    [IO.Directory]::Delete($app)
    [Microsoft.Win32.Registry]::CurrentUser.DeleteSubKey("Software\$id\Run")
    [Microsoft.Win32.Registry]::CurrentUser.DeleteSubKey("Software\$id")
    Remove-Item -LiteralPath $setup
}
Write-Host 'Install, version metadata, upgrade, startup preference, uninstall and data retention passed.'
