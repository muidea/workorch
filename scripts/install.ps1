[CmdletBinding()]
param(
    [string]$Version = $env:WORKORCH_VERSION,
    [string]$InstallDir = $(if ($env:WORKORCH_INSTALL_DIR) { $env:WORKORCH_INSTALL_DIR } else { Join-Path $env:LOCALAPPDATA "Programs\workorch" }),
    [string]$FromDir = "",
    [string]$Repo = $(if ($env:WORKORCH_REPO) { $env:WORKORCH_REPO } else { "muidea/workorch" }),
    [switch]$Check,
    [switch]$Force,
    [switch]$Uninstall
)

$ErrorActionPreference = "Stop"

# Ensure TLS 1.2 for Windows PowerShell 5.1 when talking to GitHub.
try {
    [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
} catch {
}

function Write-Log([string]$Message) {
    Write-Host "[workorch] $Message"
}

function Normalize-Tag([string]$Tag) {
    $t = $Tag.Trim()
    if ($t -and $t.StartsWith("refs/tags/")) {
        $t = $t.Substring("refs/tags/".Length)
    }
    if ($t -and -not $t.StartsWith("v")) {
        $t = "v$t"
    }
    return $t
}

function Strip-V([string]$Tag) {
    if ($null -eq $Tag) { return "" }
    return $Tag.TrimStart('v')
}

function Get-Arch {
    $arch = $null
    try {
        $arch = [System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString().ToUpperInvariant()
    } catch {
        $arch = $env:PROCESSOR_ARCHITECTURE.ToUpperInvariant()
    }
    switch ($arch) {
        "X64"   { return "amd64" }
        "AMD64" { return "amd64" }
        "ARM64" { return "arm64" }
        default { throw "Unsupported Windows architecture: $arch (supported: amd64, arm64)" }
    }
}

function Get-InstalledVersion([string]$BinPath) {
    if (-not (Test-Path -LiteralPath $BinPath)) {
        return ""
    }
    try {
        $out = & $BinPath --version 2>$null
        if ($out) {
            $parts = ($out | Select-Object -First 1).ToString().Trim().Split(" ", [StringSplitOptions]::RemoveEmptyEntries)
            if ($parts.Length -ge 2) {
                return $parts[1]
            }
        }
    } catch {
    }
    return ""
}

function Resolve-LatestVersion([string]$Arch, [string]$FromDirPath, [string]$RepoName) {
    if ($FromDirPath) {
        $sumsPath = Join-Path $FromDirPath "SHA256SUMS"
        if (-not (Test-Path -LiteralPath $sumsPath)) {
            throw "SHA256SUMS not found in $FromDirPath"
        }
        $suffix = "_windows_${Arch}.zip"
        $versions = @()
        foreach ($line in Get-Content -LiteralPath $sumsPath) {
            $parts = $line.Trim().Split(" ", [StringSplitOptions]::RemoveEmptyEntries)
            if ($parts.Length -lt 2) { continue }
            $name = $parts[-1].TrimStart('*')
            if ($name.StartsWith("workorch_") -and $name.EndsWith($suffix)) {
                $ver = $name.Substring("workorch_".Length, $name.Length - "workorch_".Length - $suffix.Length)
                $versions += $ver
            }
        }
        if ($versions.Count -eq 0) {
            throw "No archive for windows/${Arch} found in $sumsPath"
        }
        return ($versions | Sort-Object {
            $clean = ($_.TrimStart('v') -split '-', 2)[0]
            try { [version]$clean } catch { [version]"0.0.0" }
        }, { $_ } | Select-Object -Last 1)
    }

    $headers = @{ "User-Agent" = "workorch-installer" }
    if ($env:GITHUB_TOKEN) {
        $headers["Authorization"] = "Bearer $($env:GITHUB_TOKEN)"
    }
    $apiUrl = "https://api.github.com/repos/$RepoName/releases/latest"
    try {
        $resp = Invoke-RestMethod -Uri $apiUrl -Headers $headers -UseBasicParsing
        if ($resp.tag_name) {
            return (Normalize-Tag $resp.tag_name)
        }
    } catch {
        # Fallback to redirect target when API is rate-limited.
    }

    try {
        $req = [System.Net.HttpWebRequest]::Create("https://github.com/$RepoName/releases/latest")
        $req.AllowAutoRedirect = $false
        $req.UserAgent = "workorch-installer"
        $resp = $req.GetResponse()
        $loc = $resp.Headers["Location"]
        $resp.Close()
        if ($loc -and $loc -match "/releases/tag/([^/?#]+)") {
            return (Normalize-Tag $Matches[1])
        }
    } catch {
        try {
            $loc = $_.Exception.Response.Headers["Location"]
            if ($loc -and $loc -match "/releases/tag/([^/?#]+)") {
                return (Normalize-Tag $Matches[1])
            }
        } catch {
        }
    }

    throw "Failed to resolve latest release tag for $RepoName; pass -Version <vX.Y.Z> explicitly."
}

function Add-ToUserPath([string]$Dir) {
    $currentPath = [Environment]::GetEnvironmentVariable("Path", "User")
    $segments = @()
    if ($currentPath) {
        $segments = $currentPath.Split(";", [StringSplitOptions]::RemoveEmptyEntries)
    }
    $normDir = $Dir.TrimEnd('\')
    foreach ($s in $segments) {
        if ($s.TrimEnd('\') -ieq $normDir) {
            return
        }
    }
    $newPath = if ($currentPath) { "$currentPath;$Dir" } else { $Dir }
    [Environment]::SetEnvironmentVariable("Path", $newPath, "User")
    Write-Log "added $Dir to user PATH (restart your terminal to take effect)."
}

$targetBin = Join-Path $InstallDir "workorch.exe"

if ($Uninstall) {
    if (Test-Path -LiteralPath $targetBin) {
        Remove-Item -LiteralPath $targetBin -Force
        Write-Log "removed $targetBin"
    } else {
        Write-Log "nothing to remove ($targetBin not found)"
    }
    return
}

$arch = Get-Arch
$targetVersion = if ($Version) { Normalize-Tag $Version } else { Resolve-LatestVersion $arch $FromDir $Repo }

$installedBin = $targetBin
if ($Check -and -not (Test-Path -LiteralPath $installedBin)) {
    $cmd = Get-Command workorch -ErrorAction SilentlyContinue
    if ($cmd) {
        $installedBin = $cmd.Source
    }
}

$installedRaw = Get-InstalledVersion $installedBin
$targetNorm = Strip-V $targetVersion
$installedNorm = Strip-V $installedRaw

if ($Check) {
    if (-not $installedRaw) {
        Write-Log "workorch is not installed (latest/target: $targetVersion)."
        Write-Log "install with: irm https://raw.githubusercontent.com/$Repo/master/scripts/install.ps1 | iex"
        return
    }
    if ($installedNorm -eq $targetNorm) {
        Write-Log "workorch $installedRaw at $installedBin is up to date."
        return
    }
    Write-Log "update available: $installedRaw -> $targetVersion (at $installedBin)"
    Write-Log "upgrade with: `$env:WORKORCH_VERSION='$targetVersion'; irm https://raw.githubusercontent.com/$Repo/master/scripts/install.ps1 | iex"
    return
}

if ($installedRaw -and ($installedNorm -eq $targetNorm) -and -not $Force) {
    Write-Log "workorch $targetVersion is already installed at $targetBin (up to date)."
    return
}

if ($installedRaw -and ($installedNorm -eq $targetNorm)) {
    Write-Log "reinstalling workorch $targetVersion for windows/${arch}..."
} elseif ($installedRaw) {
    Write-Log "upgrading workorch ($installedRaw -> $targetVersion) for windows/${arch}..."
} else {
    Write-Log "installing workorch $targetVersion for windows/${arch}..."
}

$archive = "workorch_${targetVersion}_windows_${arch}.zip"
$tmpDir = Join-Path ([System.IO.Path]::GetTempPath()) ("workorch-install-" + [Guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $tmpDir | Out-Null

try {
    $archivePath = Join-Path $tmpDir $archive
    $sumsPath = Join-Path $tmpDir "SHA256SUMS"

    if ($FromDir) {
        $srcArchive = Join-Path $FromDir $archive
        $srcSums = Join-Path $FromDir "SHA256SUMS"
        if (-not (Test-Path -LiteralPath $srcArchive)) { throw "Archive not found: $srcArchive" }
        if (-not (Test-Path -LiteralPath $srcSums)) { throw "Checksum file not found: $srcSums" }
        Copy-Item -LiteralPath $srcArchive -Destination $archivePath
        Copy-Item -LiteralPath $srcSums -Destination $sumsPath
    } else {
        $baseUrl = "https://github.com/$Repo/releases/download/$targetVersion"
        Invoke-WebRequest -Uri "$baseUrl/$archive" -OutFile $archivePath -UseBasicParsing
        Invoke-WebRequest -Uri "$baseUrl/SHA256SUMS" -OutFile $sumsPath -UseBasicParsing
    }

    $expectedSum = $null
    foreach ($line in Get-Content -LiteralPath $sumsPath) {
        $parts = $line.Trim().Split(" ", [StringSplitOptions]::RemoveEmptyEntries)
        if ($parts.Length -ge 2 -and ($parts[-1].TrimStart('*') -eq $archive)) {
            $expectedSum = $parts[0].ToLowerInvariant()
            break
        }
    }
    if (-not $expectedSum) {
        throw "No checksum entry found for $archive in SHA256SUMS"
    }
    $actualSum = (Get-FileHash -LiteralPath $archivePath -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($expectedSum -ne $actualSum) {
        throw "SHA-256 mismatch for ${archive}: expected $expectedSum, got $actualSum"
    }
    Write-Log "verified SHA-256 checksum for $archive"

    $extractDir = Join-Path $tmpDir "extract"
    Expand-Archive -LiteralPath $archivePath -DestinationPath $extractDir -Force
    $extractedBin = Join-Path $extractDir "workorch.exe"
    if (-not (Test-Path -LiteralPath $extractedBin)) {
        throw "Extracted archive does not contain 'workorch.exe'"
    }

    New-Item -ItemType Directory -Path $InstallDir -Force | Out-Null
    $staged = Join-Path $InstallDir ("workorch.tmp." + $PID + ".exe")
    Copy-Item -LiteralPath $extractedBin -Destination $staged -Force
    Move-Item -LiteralPath $staged -Destination $targetBin -Force

    $verifyOut = & $targetBin --version 2>$null
    if (-not $verifyOut) {
        throw "Installed binary failed to execute: $targetBin --version"
    }
    Write-Log "installed: $verifyOut -> $targetBin"
    Add-ToUserPath $InstallDir
} finally {
    if (Test-Path -LiteralPath $tmpDir) {
        Remove-Item -LiteralPath $tmpDir -Recurse -Force -ErrorAction SilentlyContinue
    }
}
