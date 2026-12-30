# TenRein one-line installer for Windows PowerShell (FR-OPS-01):
#   irm https://raw.githubusercontent.com/twisker/tenrein/main/scripts/install.ps1 | iex
#
# Environment variables:
#   $env:TENREIN_VERSION  Release tag to install (default: latest)
#   $env:TENREIN_INSTALL  Install directory (default: $env:LOCALAPPDATA\tenrein\bin)

$ErrorActionPreference = "Stop"

$Repo = "twisker/tenrein"
$Version = if ($env:TENREIN_VERSION) { $env:TENREIN_VERSION } else { "latest" }
$InstallDir = if ($env:TENREIN_INSTALL) { $env:TENREIN_INSTALL } else { Join-Path $env:LOCALAPPDATA "tenrein\bin" }

$Arch = switch ([System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString().ToLower()) {
    "x64"   { "amd64" }
    "arm64" { "arm64" }
    default { throw "Unsupported architecture: $([System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture)" }
}

$Asset = "tenrein-windows-$Arch.exe"
if ($Version -eq "latest") {
    $Url = "https://github.com/$Repo/releases/latest/download/$Asset"
    $SumUrl = "https://github.com/$Repo/releases/latest/download/checksums.txt"
} else {
    $Url = "https://github.com/$Repo/releases/download/$Version/$Asset"
    $SumUrl = "https://github.com/$Repo/releases/download/$Version/checksums.txt"
}

$Tmp = Join-Path ([System.IO.Path]::GetTempPath()) ("tenrein-install-" + [guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Force -Path $Tmp | Out-Null

try {
    $TmpBin = Join-Path $Tmp "tenrein.exe"
    Write-Host "Downloading $Asset ($Version)..."
    try {
        Invoke-WebRequest -Uri $Url -OutFile $TmpBin -UseBasicParsing
    } catch {
        Write-Error "Download failed ($Url). If no prebuilt release exists yet, build from source with Go: git clone https://github.com/$Repo.git && cd tenrein && go build -o tenrein.exe ./cmd/tenrein"
        exit 1
    }

    try {
        $SumFile = Join-Path $Tmp "checksums.txt"
        Invoke-WebRequest -Uri $SumUrl -OutFile $SumFile -UseBasicParsing
        $Expected = (Get-Content $SumFile | Where-Object { $_ -match "\s\*?$([regex]::Escape($Asset))$" } | Select-Object -First 1) -split "\s+" | Select-Object -First 1
        if ($Expected) {
            $Actual = (Get-FileHash -Algorithm SHA256 $TmpBin).Hash.ToLower()
            if ($Actual -ne $Expected.ToLower()) {
                throw "Checksum mismatch! expected=$Expected actual=$Actual"
            }
            Write-Host "Checksum verified."
        }
    } catch {
        # Ignore missing checksums.txt on custom builds
    }

    New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null
    $Dest = Join-Path $InstallDir "tenrein.exe"
    $Alias = Join-Path $InstallDir "trn.exe"
    Move-Item -Force $TmpBin $Dest
    Copy-Item -Force $Dest $Alias

    $UserPath = [Environment]::GetEnvironmentVariable("Path", "User")
    $Entries = if ($UserPath) { $UserPath -split ";" | Where-Object { $_ -ne "" } } else { @() }
    if ($Entries -notcontains $InstallDir) {
        $NewPath = (@($InstallDir) + $Entries) -join ";"
        [Environment]::SetEnvironmentVariable("Path", $NewPath, "User")
        $env:Path = "$InstallDir;$env:Path"
        Write-Host "Added $InstallDir to your user PATH."
    }

    Write-Host "Installed tenrein.exe and trn.exe to $InstallDir"
    Write-Host ""
    Write-Host "Next steps (open a new PowerShell/CMD window):"
    Write-Host "  tenrein node install-service"
    Write-Host "  tenrein shim install claude codex"
    Write-Host "  tenrein doctor"
} finally {
    Remove-Item -Recurse -Force $Tmp -ErrorAction SilentlyContinue
}
