# TenRein one-click installer for Windows PowerShell (FR-OPS-01):
#   irm https://raw.githubusercontent.com/twisker/tenrein/main/scripts/install.ps1 | iex
#
# Environment variables:
#   $env:TENREIN_VERSION     Release tag to install (default: latest)
#   $env:TENREIN_INSTALL     Install directory (default: $env:LOCALAPPDATA\tenrein\bin)
#   $env:TENREIN_MESH        Set to "1" to also install & configure EasyTier
#   $env:TENREIN_CONTROLLER  Set to "1" to initialize as multi-machine controller
#   $env:TENREIN_NO_SETUP    Set to "1" to skip automatic `tenrein setup --yes`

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
$HelperAsset = "tenrein-gui-helper-windows-$Arch.exe"
$BaseUrl = if ($Version -eq "latest") { "https://github.com/$Repo/releases/latest/download" } else { "https://github.com/$Repo/releases/download/$Version" }
$Url = "$BaseUrl/$Asset"
$SumUrl = "$BaseUrl/checksums.txt"

$Tmp = Join-Path ([System.IO.Path]::GetTempPath()) ("tenrein-install-" + [guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Force -Path $Tmp | Out-Null

try {
    $TmpBin = Join-Path $Tmp "tenrein.exe"
    $TmpHelper = Join-Path $Tmp "tenrein-gui-helper.exe"
    Write-Host "Downloading $Asset ($Version)..."
    $Downloaded = $false
    try {
        Invoke-WebRequest -Uri $Url -OutFile $TmpBin -UseBasicParsing
        $Downloaded = $true
    } catch {
        if ((Get-Command go -ErrorAction SilentlyContinue) -and (Get-Command git -ErrorAction SilentlyContinue)) {
            Write-Host "Prebuilt release not found; Go detected — building from source..."
            git clone --depth 1 "https://github.com/$Repo.git" (Join-Path $Tmp "src")
            Push-Location (Join-Path $Tmp "src")
            $env:CGO_ENABLED = "0"
            go build -trimpath -o $TmpBin ./cmd/tenrein
            Pop-Location
        } else {
            Write-Error "Download failed ($Url) and Go is not installed. See https://github.com/$Repo/releases"
            exit 1
        }
    }

    if ($Downloaded) {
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
        } catch { }
        try { Invoke-WebRequest -Uri "$BaseUrl/$HelperAsset" -OutFile $TmpHelper -UseBasicParsing } catch { }
    }

    New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null
    $Dest = Join-Path $InstallDir "tenrein.exe"
    $Alias = Join-Path $InstallDir "trn.exe"
    Move-Item -Force $TmpBin $Dest
    Copy-Item -Force $Dest $Alias
    if (Test-Path $TmpHelper) {
        Move-Item -Force $TmpHelper (Join-Path $InstallDir "tenrein-gui-helper.exe")
        Write-Host "Installed tenrein.exe, trn.exe, and tenrein-gui-helper.exe to $InstallDir"
    } else {
        Write-Host "Installed tenrein.exe and trn.exe to $InstallDir"
    }

    $UserPath = [Environment]::GetEnvironmentVariable("Path", "User")
    $Entries = if ($UserPath) { $UserPath -split ";" | Where-Object { $_ -ne "" } } else { @() }
    if ($Entries -notcontains $InstallDir) {
        $NewPath = (@($InstallDir) + $Entries) -join ";"
        [Environment]::SetEnvironmentVariable("Path", $NewPath, "User")
        $env:Path = "$InstallDir;$env:Path"
        Write-Host "Added $InstallDir to your user PATH."
    }

    if ($env:TENREIN_NO_SETUP -ne "1") {
        Write-Host ""
        Write-Host "Running zero-config auto-setup (detecting harnesses, installing shims/hooks/service)..."
        $SetupArgs = @("setup", "--yes")
        if ($env:TENREIN_MESH -eq "1") { $SetupArgs += "--mesh" }
        if ($env:TENREIN_CONTROLLER -eq "1") { $SetupArgs += "--controller" }
        & $Dest @SetupArgs
    }
} finally {
    Remove-Item -Recurse -Force $Tmp -ErrorAction SilentlyContinue
}
