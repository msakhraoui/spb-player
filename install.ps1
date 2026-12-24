#Requires -Version 5.1
<#
.SYNOPSIS
  Install spb on Windows from the latest (or specified) GitHub release.

.EXAMPLE
  irm https://raw.githubusercontent.com/msakhraoui/spb-player/main/install.ps1 | iex

.EXAMPLE
  $env:VERSION = "v0.1.0"; .\install.ps1

.EXAMPLE
  powershell -ExecutionPolicy Bypass -File .\install.ps1
#>

$ErrorActionPreference = "Stop"

$Repo  = "msakhraoui/spb-player"
$Bin   = "spb"
$Version = if ($env:VERSION) { $env:VERSION } else { "latest" }

if ($env:INSTALL_DIR) {
    $InstallDir = $env:INSTALL_DIR
} else {
    $InstallDir = Join-Path $env:LOCALAPPDATA "Programs\spb"
}

# Ensure TLS 1.2 on older Windows PowerShell 5.1.
try {
    [Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
} catch {}

function Fail([string]$msg) {
    Write-Error $msg
    exit 1
}

function Detect-Arch {
    $arch = $env:PROCESSOR_ARCHITECTURE
    if (-not $arch) { $arch = $env:PROCESSOR_ARCHITEW6432 }
    switch ($arch.ToUpperInvariant()) {
        "AMD64" { return "amd64" }
        "ARM64" { return "arm64" }
        default { Fail "Unsupported architecture: $arch (Windows amd64/arm64 only)" }
    }
}

function Get-Url([string]$file) {
    if ($Version -eq "latest") {
        return "https://github.com/$Repo/releases/latest/download/$file"
    }
    return "https://github.com/$Repo/releases/download/$Version/$file"
}

function Download([string]$url, [string]$dest) {
    try {
        Invoke-WebRequest -Uri $url -OutFile $dest -UseBasicParsing
    } catch {
        Fail "Failed to download ${url}: $($_.Exception.Message)"
    }
}

$Arch  = Detect-Arch
$Asset = "${Bin}_windows_${Arch}.zip"
$Base  = if ($Version -eq "latest") {
    "https://github.com/$Repo/releases/latest/download"
} else {
    "https://github.com/$Repo/releases/download/$Version"
}

$ZipUrl  = "$Base/$Asset"
$SumsUrl = "$Base/checksums.txt"

$TmpDir = Join-Path ([System.IO.Path]::GetTempPath()) ("spb-install-" + [guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $TmpDir -Force | Out-Null

try {
    Write-Host "Installing $Bin (windows/$Arch) from $Base"

    $ZipPath  = Join-Path $TmpDir $Asset
    $SumsPath = Join-Path $TmpDir "checksums.txt"

    Download $ZipUrl  $ZipPath
    Download $SumsUrl $SumsPath

    # Verify SHA-256 checksum if present.
    $expected = $null
    foreach ($line in Get-Content $SumsPath) {
        $parts = ($line -replace "^\s+|\s+$", "") -split "\s+"
        if ($parts.Count -ge 2) {
            $name = $parts[1].TrimStart("*")
            if ($name -ieq $Asset) {
                $expected = $parts[0].ToLowerInvariant()
                break
            }
        }
    }

    if ($expected) {
        $actual = (Get-FileHash -Path $ZipPath -Algorithm SHA256).Hash.ToLowerInvariant()
        if ($actual -ne $expected) {
            Fail "Checksum mismatch for $Asset (expected $expected, got $actual)"
        }
    } else {
        Write-Warning "No checksum entry for $Asset; skipping verification."
    }

    $ExtractDir = Join-Path $TmpDir "extract"
    Expand-Archive -Path $ZipPath -DestinationPath $ExtractDir -Force

    $exe = Get-ChildItem -Path $ExtractDir -Recurse -Filter "$Bin.exe" -File | Select-Object -First 1
    if (-not $exe) {
        Fail "Could not find $Bin.exe inside $Asset"
    }

    New-Item -ItemType Directory -Path $InstallDir -Force | Out-Null
    $target = Join-Path $InstallDir "$Bin.exe"
    Copy-Item -Path $exe.FullName -Destination $target -Force

    Write-Host "Installed $target"

    # Add to user PATH if not already there.
    $userPath = [Environment]::GetEnvironmentVariable("Path", "User")
    if (-not $userPath) { $userPath = "" }
    $entries = $userPath -split ";" | Where-Object { $_ -ne "" }
    if ($entries -notcontains $InstallDir) {
        $newPath = ($entries + $InstallDir) -join ";"
        [Environment]::SetEnvironmentVariable("Path", $newPath, "User")
        Write-Host ""
        Write-Host "Added $InstallDir to your user PATH."
        Write-Host "Open a new terminal for 'spb' to be available."
    } else {
        Write-Host "$InstallDir is already on your user PATH."
    }

    # Also update current session PATH so 'spb' works immediately.
    if (($env:Path -split ";") -notcontains $InstallDir) {
        $env:Path = "$InstallDir;$env:Path"
    }

    # Dependency checks.
    if (-not (Get-Command mpv -ErrorAction SilentlyContinue)) {
        Write-Host ""
        Write-Host "mpv is required to play audio. Install with:"
        Write-Host "  winget install mpv"
        Write-Host "  (or: choco install mpv / scoop install mpv)"
    }

    if (-not (Get-Command yt-dlp -ErrorAction SilentlyContinue)) {
        Write-Host ""
        Write-Host "yt-dlp is recommended so mpv can play YouTube URLs:"
        Write-Host "  winget install yt-dlp"
        Write-Host "  (or: choco install yt-dlp / scoop install yt-dlp)"
    }

    Write-Host ""
    Write-Host "Run: spb"
}
finally {
    Remove-Item -Path $TmpDir -Recurse -Force -ErrorAction SilentlyContinue
}
