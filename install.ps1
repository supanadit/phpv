param(
    [string]$Version = "",
    [switch]$FromLocal,
    [switch]$SkipBuild
)

$ErrorActionPreference = "Stop"

$PhpvRoot = if ($env:PHPV_ROOT) { $env:PHPV_ROOT } else { Join-Path $env:USERPROFILE ".phpv" }
$BinDir = Join-Path $PhpvRoot "bin"
$TargetExe = Join-Path $BinDir "phpv.exe"

New-Item -ItemType Directory -Force -Path $BinDir | Out-Null

if (-not $SkipBuild) {
    if ($FromLocal -or ((Test-Path ".\app\main.go") -and [string]::IsNullOrWhiteSpace($Version))) {
        Write-Host "==> Building phpv.exe from local source..."
        & go build -o $TargetExe ./app/main.go
        if ($LASTEXITCODE -ne 0) { throw "go build failed" }
        Write-Host "✓ Built and installed $TargetExe"
    } else {
        $Arch = if ([Environment]::Is64BitOperatingSystem) { "amd64" } else { "386" }
        if ($env:PROCESSOR_ARCHITECTURE -eq "ARM64") { $Arch = "arm64" }

        if ([string]::IsNullOrWhiteSpace($Version)) {
            Write-Host "==> Fetching latest phpv release..."
            $Release = Invoke-RestMethod -Uri "https://api.github.com/repos/supanadit/phpv/releases/latest"
            $Tag = $Release.tag_name
        } else {
            $Tag = $Version
        }

        $DownloadUrl = "https://github.com/supanadit/phpv/releases/download/$Tag/phpv-$Tag-windows-$Arch.exe"
        Write-Host "==> Downloading phpv $Tag ($Arch)..."
        Invoke-WebRequest -Uri $DownloadUrl -OutFile $TargetExe
        Write-Host "✓ Installed phpv $Tag to $TargetExe"
    }
}

$UserPath = [Environment]::GetEnvironmentVariable("Path", "User")
if (-not $UserPath) { $UserPath = "" }
$PathParts = $UserPath -split ";" | Where-Object { $_ -ne "" }
if ($PathParts -notcontains $BinDir) {
    $NewPath = ($PathParts + $BinDir) -join ";"
    [Environment]::SetEnvironmentVariable("Path", $NewPath, "User")
    $env:PATH = "$BinDir;$env:PATH"
    Write-Host "✓ Added $BinDir to user PATH"
}

$ProfileCandidates = @()
if ($PROFILE) { $ProfileCandidates += $PROFILE }
$ProfileCandidates += (Join-Path $env:USERPROFILE "Documents\PowerShell\Microsoft.PowerShell_profile.ps1")
$ProfileCandidates += (Join-Path $env:USERPROFILE "Documents\WindowsPowerShell\Microsoft.PowerShell_profile.ps1")

$SeenProfiles = @{}
$InitSnippet = @'

# PHPV - PHP Version Manager
if (Get-Command phpv -ErrorAction SilentlyContinue) {
    phpv init pwsh | Out-String | Invoke-Expression
}
'@

foreach ($Prof in $ProfileCandidates) {
    if (-not $Prof) { continue }
    $Key = $Prof.ToLowerInvariant()
    if ($SeenProfiles.ContainsKey($Key)) { continue }
    $SeenProfiles[$Key] = $true

    $ProfDir = Split-Path -Parent $Prof
    if (-not (Test-Path $ProfDir)) {
        New-Item -ItemType Directory -Force -Path $ProfDir | Out-Null
    }
    if (-not (Test-Path $Prof)) {
        New-Item -ItemType File -Force -Path $Prof | Out-Null
    }
    $Content = Get-Content -Raw -Path $Prof -ErrorAction SilentlyContinue
    if ($Content -and $Content.Contains("phpv init")) {
        Write-Host "✓ Shell integration already configured in $Prof"
    } else {
        Add-Content -Path $Prof -Value $InitSnippet
        Write-Host "✓ Added shell integration to $Prof"
    }
}

Write-Host ""
Write-Host "Next steps:"
Write-Host "  1. Open a new terminal tab (or run: phpv init pwsh | Out-String | Invoke-Expression)"
Write-Host "  2. Install PHP: phpv install 8.4"
Write-Host "  3. Switch versions: phpv use 8.4"
