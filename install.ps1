# qr-clip installer (Windows)
#
#   .\install.ps1              # install both  (qr-send + qr-recv)
#   .\install.ps1 receiver     # just qr-recv
#   .\install.ps1 sender       # just qr-send
#
# Copies the prebuilt .exe from dist\ to %LOCALAPPDATA%\Programs\qr-clip and
# adds that folder to your user PATH. No toolchain, no internet.

param([string]$target = "both")

$ErrorActionPreference = "Stop"
$here    = Split-Path -Parent $MyInvocation.MyCommand.Path
$destDir = Join-Path $env:LOCALAPPDATA "Programs\qr-clip"

$arch = switch ($env:PROCESSOR_ARCHITECTURE) {
    "AMD64" { "amd64" }
    "ARM64" { "arm64" }
    default { "amd64" }
}

New-Item -ItemType Directory -Force -Path $destDir | Out-Null

function Install-One($name) {
    $src = Join-Path $here "dist\$name.windows-$arch.exe"
    if (-not (Test-Path $src)) {
        Write-Error "missing $src — run 'make dist' on a build machine and copy dist\ here"
    }
    Copy-Item $src (Join-Path $destDir "$name.exe") -Force
    Write-Host "[+] $destDir\$name.exe"
}

switch ($target) {
    "sender"   { Install-One "qr-send" }
    "receiver" { Install-One "qr-recv" }
    "both"     { Install-One "qr-send"; Install-One "qr-recv" }
    default    { Write-Error "usage: install.ps1 [sender|receiver|both]" }
}

$userPath = [Environment]::GetEnvironmentVariable("Path", "User")
if ($userPath -notlike "*$destDir*") {
    [Environment]::SetEnvironmentVariable("Path", "$userPath;$destDir", "User")
    Write-Host "[+] added $destDir to your user PATH (restart the shell)"
}

Write-Host ""
Write-Host "Send: drag files or folders onto qr-send.exe."
Write-Host "Receive: double-click qr-recv.exe once to choose a global hotkey."
if ($target -ne "sender") {
    Start-Process (Join-Path $destDir "qr-recv.exe") -ArgumentList "-setup"
}
