# Rehearse the release from a working copy. No tag, production key or publication.
param(
    [string]$Version,
    [switch]$SkipInstall
)
$ErrorActionPreference = 'Stop'
if ($env:OS -ne 'Windows_NT' -or ![Environment]::Is64BitProcess) {
    throw 'Use 64-bit PowerShell on Windows.'
}

function Resolve-BuildTool($Name, $Fallback) {
    $tool = Get-Command $Name -CommandType Application -ErrorAction SilentlyContinue
    if ($tool) { return $tool.Source }
    if (Test-Path -LiteralPath $Fallback -PathType Leaf) { return $Fallback }
    throw "Install $Name or add it to PATH. See RELEASING.md."
}

$nsis = Resolve-BuildTool 'makensis.exe' "$env:TEMP\mogger-nsis-tools\nsis-3.11\makensis.exe"
$windres = Resolve-BuildTool 'windres.exe' "$env:TEMP\mogger-windres\mingw64\bin\windres.exe"
$bash = Join-Path $env:ProgramFiles 'Git\bin\bash.exe'
if (!(Test-Path -LiteralPath $bash)) {
    $bash = Join-Path (Get-Command git.exe).Source '..\..\bin\bash.exe'
    $bash = [IO.Path]::GetFullPath($bash)
}
if (!$Version) {
    $match = Select-String -LiteralPath "$PSScriptRoot\core.go" -Pattern '^\s*Version\s*=\s*"([^"]+)"'
    $Version = $match.Matches[0].Groups[1].Value
}
if ($Version -notmatch '^[0-9]+\.[0-9]+\.[0-9]+$') { throw 'Use a version such as 2.7.9.' }

$root = [IO.Path]::GetFullPath([IO.Path]::GetTempPath())
$stage = Join-Path $root ('mogger-release-' + [guid]::NewGuid().ToString('N'))
$previousWindres = $env:MOGGER_WINDOWS_WINDRES
Push-Location $PSScriptRoot
try {
    Write-Host "Testing local release $Version"
    go test -count=1 ./...
    if ($LASTEXITCODE -ne 0) { throw 'Go tests failed' }

    # Work on copies so stamping a different version cannot modify the checkout.
    New-Item -ItemType Directory -Path $stage | Out-Null
    Copy-Item -Path *.go,go.mod,README.md,PRIVACY.md -Destination $stage
    Copy-Item -LiteralPath res,installer,updsig -Recurse -Destination $stage
    go build -o "$stage\moggersign.exe" ./cmd/moggersign
    if ($LASTEXITCODE -ne 0) { throw 'Could not build the signing tool' }
    Set-Location -LiteralPath $stage
    New-Item -ItemType Directory -Path dist | Out-Null
    $env:MOGGER_WINDOWS_WINDRES = $windres.Replace('\','/')
    $script = Join-Path $stage 'res\set-version.sh'
    [IO.File]::WriteAllText($script, [IO.File]::ReadAllText($script).Replace("`r`n","`n"))
    & $bash res/set-version.sh $Version
    if ($LASTEXITCODE -ne 0) { throw 'Resource stamping failed' }

    .\moggersign.exe keygen | Out-Null
    if ($LASTEXITCODE -ne 0) { throw 'Test key generation failed' }
    $pub = (Get-Content -Raw -LiteralPath mogger-update-public-key.txt).Trim()
    $flags = "-s -w -H=windowsgui -X main.Version=$Version -X main.UpdateRepo=local-test/mogger-audit -X main.UpdatePublicKey=$pub -X main.DefaultAPIURL=https://mogger.invalid"
    $exe = 'dist\MoggerAudit.exe'
    go build -trimpath -ldflags $flags -o $exe .
    if ($LASTEXITCODE -ne 0) { throw 'App build failed' }

    .\moggersign.exe sign -key mogger-update-private-key.txt -version $Version -notes 'Local test' -out dist\latest.json -url "https://mogger.invalid/v$Version/MoggerAudit.exe" $exe
    if ($LASTEXITCODE -ne 0) { throw 'Signing failed' }
    .\moggersign.exe verify -pub $pub dist\latest.json $exe
    if ($LASTEXITCODE -ne 0) { throw 'Signature verification failed' }

    & $nsis /V2 /WX "/DVERSION=$Version" installer\setup.nsi
    if ($LASTEXITCODE -ne 0) { throw 'Installer build failed' }
    $setup = 'dist\MoggerCompanion-Setup.exe'
    foreach ($file in @($exe, $setup)) {
        $info = (Get-Item -LiteralPath $file).VersionInfo
        if ($info.FileVersion -ne $Version -or $info.ProductVersion -ne $Version) {
            throw "Incorrect version in $file"
        }
    }
    $zip = "dist\MoggerAudit-$Version.zip"
    Compress-Archive -LiteralPath $setup,README.md,PRIVACY.md -DestinationPath $zip
    Expand-Archive -LiteralPath $zip -DestinationPath extracted
    foreach ($file in @($setup, 'README.md', 'PRIVACY.md')) {
        $copy = Join-Path 'extracted' (Split-Path -Leaf $file)
        if ((Get-FileHash $copy).Hash -ne (Get-FileHash $file).Hash) { throw "ZIP mismatch for $file" }
    }
    Write-Host 'App, installer and ZIP verified.'
    if (!$SkipInstall) {
        & .\installer\test.ps1 -LocalCompiler $nsis
    }
    Write-Host 'Local release test passed. Nothing was published.'
} finally {
    Pop-Location
    $env:MOGGER_WINDOWS_WINDRES = $previousWindres
    if (Test-Path -LiteralPath $stage) {
        $resolved = (Resolve-Path -LiteralPath $stage).Path
        if ($resolved -ne $stage -or [IO.Path]::GetDirectoryName($resolved) -ne $root.TrimEnd('\') -or
            [IO.Path]::GetFileName($resolved) -notmatch '^mogger-release-[a-f0-9]{32}$') {
            throw "Unexpected temporary directory $resolved"
        }
        Remove-Item -LiteralPath $resolved -Recurse -Force
    }
}
