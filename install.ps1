# yaah installer for Windows
#   iwr -useb https://raw.githubusercontent.com/goatherdai/yaah/main/install.ps1 | iex
#
# Installs the yaah CLI and, by default, the yaah desktop app (preview) from
# the same GitHub release, checking each download against checksums.txt.
# CLI only:
#   $env:YAAH_NO_DESKTOP = 1; iwr -useb https://raw.githubusercontent.com/goatherdai/yaah/main/install.ps1 | iex

$ErrorActionPreference = "Stop"

$Repo = "goatherdai/yaah"
$ReleaseBase = "https://github.com/${Repo}/releases/latest/download"

function Get-ReleaseFile($Name, $OutFile) {
    try {
        Invoke-WebRequest -Uri "$ReleaseBase/$Name" -OutFile $OutFile -UseBasicParsing
    } catch {
        Write-Error "download failed for ${Name}: is it uploaded to the release?"
        exit 1
    }
}

# Fail unless the file's SHA-256 is the one checksums.txt lists for the
# asset. The checksums travel with the release, so this catches corrupt and
# truncated downloads, not a tampered release.
function Assert-Checksum($File, $Name, $Checksums) {
    $Expected = $Checksums |
        ForEach-Object {
            $Parts = $_ -split '\s+'
            if ($Parts.Count -ge 2 -and $Parts[1] -eq $Name) { $Parts[0] }
        } |
        Select-Object -First 1
    if (-not $Expected) {
        Write-Error "no checksum for $Name in the release's checksums.txt"
        exit 1
    }
    $Actual = (Get-FileHash -Algorithm SHA256 $File).Hash.ToLower()
    if ($Actual -ne $Expected.ToLower()) {
        Write-Error "checksum mismatch for ${Name}: expected $Expected, got $Actual"
        exit 1
    }
}

$Arch = $env:PROCESSOR_ARCHITECTURE
if ($Arch -eq "AMD64")     { $GoArch = "amd64" }
elseif ($Arch -eq "ARM64") { $GoArch = "arm64" }
else {
    Write-Error "unsupported architecture: $Arch"
    exit 1
}

$Tmp = [System.IO.Path]::GetTempPath()

$ChecksumsFile = Join-Path $Tmp "yaah-checksums.txt"
Get-ReleaseFile "checksums.txt" $ChecksumsFile
$Checksums = Get-Content $ChecksumsFile

$Binary = "yaah-windows-${GoArch}.exe"
$DownloadUrl = "$ReleaseBase/$Binary"

Write-Host "  ==> downloading yaah for windows/$GoArch..." -ForegroundColor Green
Write-Host "  $DownloadUrl"

$TmpFile = Join-Path $Tmp "yaah.exe"
Get-ReleaseFile $Binary $TmpFile
Assert-Checksum $TmpFile $Binary $Checksums

$InstallDir = Join-Path $env:LOCALAPPDATA "yaah"
New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null
$Dest = Join-Path $InstallDir "yaah.exe"

# Clean up leftover .old binary from a previous update.
$OldDest = Join-Path $InstallDir "yaah.old.exe"
if (Test-Path $OldDest) {
    Remove-Item -Force $OldDest
}

Move-Item -Force $TmpFile $Dest

Write-Host "  installed yaah to $Dest" -ForegroundColor Green

# --- desktop app ---
$DesktopDest = $null
if ($env:YAAH_NO_DESKTOP -eq "1") {
    Write-Host "  YAAH_NO_DESKTOP=1: skipping the desktop app." -ForegroundColor Yellow
} else {
    $DesktopBinary = "yaah-desktop-windows-${GoArch}.exe"
    $DesktopTmp = Join-Path $Tmp "yaah-desktop.exe"
    Write-Host "  ==> downloading the yaah desktop app for windows/$GoArch..." -ForegroundColor Green
    $HaveDesktop = $true
    try {
        Invoke-WebRequest -Uri "$ReleaseBase/$DesktopBinary" -OutFile $DesktopTmp -UseBasicParsing
    } catch {
        $HaveDesktop = $false
        Write-Host -ForegroundColor Yellow "  WARN  this release has no desktop build for windows/$GoArch; installed the CLI only."
    }
    if ($HaveDesktop) {
        Assert-Checksum $DesktopTmp $DesktopBinary $Checksums
        $DesktopDest = Join-Path $InstallDir "yaah-desktop.exe"
        Move-Item -Force $DesktopTmp $DesktopDest
        $IconTmp = Join-Path $Tmp "yaah-desktop.ico"
        Get-ReleaseFile "yaah-desktop.ico" $IconTmp
        Assert-Checksum $IconTmp "yaah-desktop.ico" $Checksums
        $IconDest = Join-Path $InstallDir "yaah-desktop.ico"
        Move-Item -Force $IconTmp $IconDest
        Write-Host "  installed yaah-desktop to $DesktopDest" -ForegroundColor Green
        # Start Menu entry, so the app is reachable without a terminal.
        try {
            $Programs = [Environment]::GetFolderPath("Programs")
            $Shell = New-Object -ComObject WScript.Shell
            $Shortcut = $Shell.CreateShortcut((Join-Path $Programs "yaah.lnk"))
            $Shortcut.TargetPath = $DesktopDest
            $Shortcut.IconLocation = "${IconDest},0"
            $Shortcut.Save()
            Write-Host "  Start Menu entry: yaah" -ForegroundColor Green
        } catch {
            Write-Host -ForegroundColor Yellow "  WARN  could not create a Start Menu entry; start the desktop with: $DesktopDest"
        }
    }
}

# Check if install directory is in PATH and offer to add it.
$UserPath = [Environment]::GetEnvironmentVariable("Path", "User")
if ($UserPath -notlike "*$InstallDir*") {
    Write-Host -ForegroundColor Yellow "  WARN  $InstallDir is not in your user PATH."
    Write-Host -ForegroundColor Yellow "         yaah won't be available from the terminal unless you add it."

    $Choice = Read-Host "  Add $InstallDir to your user PATH? [Y/n]"
    if ($Choice -eq '' -or $Choice -eq 'y' -or $Choice -eq 'Y') {
        $NewPath = $UserPath
        if ($NewPath -and (-not $NewPath.EndsWith(';'))) {
            $NewPath += ';'
        }
        $NewPath += $InstallDir
        [Environment]::SetEnvironmentVariable("Path", $NewPath, "User")
        [Environment]::SetEnvironmentVariable("Path", $NewPath, "Process")
        Write-Host -ForegroundColor Green "  Added $InstallDir to your user PATH."
        Write-Host -ForegroundColor Green "  Restart your terminal for the change to take effect."
    } else {
        Write-Host -ForegroundColor Yellow "  To add it later, run:"
        Write-Host -ForegroundColor Yellow '    [Environment]::SetEnvironmentVariable("Path", [Environment]::GetEnvironmentVariable("Path", "User") + ";' + "$InstallDir" + '", "User")'
    }
}

Write-Host ""
& $Dest version 2>$null || $true

if (-not (Test-Path "$env:USERPROFILE\.yaah\config.yaml")) {
    Write-Host "  ==> scaffolding config at ~/.yaah/config.yaml..." -ForegroundColor Green
    & $Dest config edit 2>$null || $true
}

Write-Host ""
Write-Host "  yaah is installed. Next steps:"
Write-Host "    yaah doctor           # check your setup"
Write-Host '    yaah config edit       # add your API key'
Write-Host "    yaah                  # start the REPL"
Write-Host '    yaah "your prompt"    # one-shot'
if ($DesktopDest) {
    Write-Host "    yaah-desktop          # desktop app (also in the Start Menu)"
}
Write-Host ""
if ($DesktopDest) {
    Write-Host "  Re-run this installer to update the desktop app; yaah update covers the CLI only."
}
