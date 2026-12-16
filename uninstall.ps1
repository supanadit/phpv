<#
.SYNOPSIS
    PHPV Uninstaller for Windows.

.DESCRIPTION
    Removes the PHPV_ROOT directory (default: %USERPROFILE%\.phpv), removes
    phpv's bin directory from the user PATH, and removes the phpv shell
    integration block from PowerShell profiles.

.EXAMPLE
    irm https://raw.githubusercontent.com/supanadit/phpv/main/uninstall.ps1 | iex

.EXAMPLE
    & ([scriptblock]::Create((irm https://raw.githubusercontent.com/supanadit/phpv/main/uninstall.ps1))) -Yes
#>
param(
    [Alias("y")]
    [switch]$Yes
)

$ErrorActionPreference = "Stop"

$PhpvUninstallerVersion = "1.0.0"

function Write-Info($Message)    { Write-Host "==> " -ForegroundColor Blue -NoNewline; Write-Host $Message }
function Write-Success($Message) { Write-Host "✓ " -ForegroundColor Green -NoNewline; Write-Host $Message }
function Write-Warn($Message)    { Write-Host "⚠ " -ForegroundColor Yellow -NoNewline; Write-Host $Message }

# Allow skipping the prompt when piped through `iex` (where params can't be passed).
if ($env:PHPV_UNINSTALL_YES -match '^(1|true|yes|y)$') { $Yes = $true }

$PhpvRoot = if ($env:PHPV_ROOT) { $env:PHPV_ROOT } else { Join-Path $env:USERPROFILE ".phpv" }
$BinDir = Join-Path $PhpvRoot "bin"

Write-Info "PHPV Uninstaller v$PhpvUninstallerVersion"
Write-Host ""
Write-Info "PHPV_ROOT: $PhpvRoot"

# --- Detect PowerShell profiles containing phpv integration -----------------
$ProfileCandidates = @()
if ($PROFILE) {
    $ProfileCandidates += $PROFILE
    foreach ($p in @("CurrentUserAllHosts", "CurrentUserCurrentHost")) {
        if ($PROFILE.PSObject.Properties[$p]) { $ProfileCandidates += $PROFILE.$p }
    }
}
$ProfileCandidates += (Join-Path $env:USERPROFILE "Documents\PowerShell\Microsoft.PowerShell_profile.ps1")
$ProfileCandidates += (Join-Path $env:USERPROFILE "Documents\PowerShell\profile.ps1")
$ProfileCandidates += (Join-Path $env:USERPROFILE "Documents\WindowsPowerShell\Microsoft.PowerShell_profile.ps1")
$ProfileCandidates += (Join-Path $env:USERPROFILE "Documents\WindowsPowerShell\profile.ps1")

$Profiles = @()
$Seen = @{}
foreach ($Prof in $ProfileCandidates) {
    if (-not $Prof) { continue }
    $Key = $Prof.ToLowerInvariant()
    if ($Seen.ContainsKey($Key)) { continue }
    $Seen[$Key] = $true
    if (-not (Test-Path -LiteralPath $Prof -PathType Leaf)) { continue }
    $Content = Get-Content -Raw -LiteralPath $Prof -ErrorAction SilentlyContinue
    if ($Content -and ($Content.Contains("phpv init") -or $Content.Contains("PHPV - PHP Version Manager"))) {
        $Profiles += $Prof
    }
}

# --- Detect PATH entry ------------------------------------------------------
$UserPath = [Environment]::GetEnvironmentVariable("Path", "User")
if (-not $UserPath) { $UserPath = "" }
$PathParts = @($UserPath -split ";" | Where-Object { $_ -ne "" })
$NormalizedBin = $BinDir.TrimEnd('\')
$HasPathEntry = @($PathParts | Where-Object { $_.TrimEnd('\') -ieq $NormalizedBin }).Count -gt 0

# --- Confirm ----------------------------------------------------------------
if (-not $Yes) {
    Write-Host ""
    Write-Host "This will uninstall phpv by:"
    Write-Host "  - Removing the PHPV_ROOT directory: $PhpvRoot"
    if ($HasPathEntry) {
        Write-Host "  - Removing $BinDir from your user PATH"
    }
    if ($Profiles.Count -gt 0) {
        Write-Host "  - Removing phpv initialization from the following PowerShell profiles:"
        foreach ($Prof in $Profiles) { Write-Host "      $Prof" }
    } else {
        Write-Host "  - No PowerShell profiles with phpv integration were found."
    }
    Write-Host ""
    $Answer = Read-Host "Are you sure you want to continue? [y/N]"
    if ($Answer -notmatch '^(y|yes)$') {
        Write-Host ""
        Write-Info "Uninstall cancelled."
        return
    }
}

Write-Host ""

# --- Remove shell integration ----------------------------------------------
foreach ($Prof in $Profiles) {
    Write-Info "Removing phpv shell integration from $Prof..."
    $Original = Get-Content -Raw -LiteralPath $Prof

    # Remove the block written by install.ps1:
    #   # PHPV - PHP Version Manager
    #   if (Get-Command phpv -ErrorAction SilentlyContinue) {
    #       phpv init pwsh | Out-String | Invoke-Expression
    #   }
    $BlockPattern = '(?ms)(\r?\n)?[ \t]*# PHPV - PHP Version Manager[ \t]*\r?\n[ \t]*if \(Get-Command phpv[^\r\n]*\r?\n[^\r\n]*phpv init[^\r\n]*\r?\n[ \t]*\}[ \t]*(\r?\n)?'
    $Updated = [regex]::Replace($Original, $BlockPattern, "")

    # Fallback: drop any remaining standalone lines referencing phpv init / the marker.
    $Lines = $Updated -split "\r?\n"
    $Lines = $Lines | Where-Object { $_ -notmatch 'phpv init' -and $_ -notmatch '^\s*# PHPV - PHP Version Manager' }
    $Updated = ($Lines -join [Environment]::NewLine)

    if ($Updated -ne $Original) {
        Set-Content -LiteralPath $Prof -Value $Updated -NoNewline
        Write-Success "Removed phpv shell integration from $Prof"
    }
}

# --- Remove PATH entry ------------------------------------------------------
if ($HasPathEntry) {
    $NewPath = ($PathParts | Where-Object { $_.TrimEnd('\') -ine $NormalizedBin }) -join ";"
    [Environment]::SetEnvironmentVariable("Path", $NewPath, "User")
    $env:PATH = (($env:PATH -split ";") | Where-Object { $_ -and $_.TrimEnd('\') -ine $NormalizedBin }) -join ";"
    Write-Success "Removed $BinDir from user PATH"
}

# --- Remove PHPV_ROOT -------------------------------------------------------
if (Test-Path -LiteralPath $PhpvRoot) {
    Write-Info "Removing phpv installation directory: $PhpvRoot..."
    try {
        Remove-Item -LiteralPath $PhpvRoot -Recurse -Force
        Write-Success "Removed $PhpvRoot"
    } catch {
        Write-Warn "Could not fully remove ${PhpvRoot}: $($_.Exception.Message)"
        Write-Warn "Close any terminals or programs using phpv/PHP and delete the folder manually."
    }
} else {
    Write-Warn "PHPV_ROOT directory not found: $PhpvRoot"
}

Write-Host ""
Write-Success "phpv has been uninstalled successfully."
Write-Info "Please open a new terminal for the changes to take effect."
