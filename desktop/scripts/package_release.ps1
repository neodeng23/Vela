<#
.SYNOPSIS
Builds the Windows x64 release package for Vela on the local machine.

.DESCRIPTION
Validates the build outputs of the repository this script lives in, assembles
dist\Vela-<version>-windows-x64\, writes package-manifest.json, creates the
release zip, writes dist\latest.json and dist\SHA256SUMS.txt, and verifies the
result by re-reading what was written.

The script NEVER uploads or publishes anything. It checks the local git tag
v<Version> against HEAD and only prints the follow-up gh commands / GitHub Web
UI steps when the tag exists and points at HEAD; otherwise it prints a warning
with safe manual steps. It never runs git push or gh.

Parameters (all optional):
  -Version    Semver X.Y.Z; default: the semver part of desktop/pubspec.yaml.
              Must equal the pubspec version.
  -NotesFile  Release notes file; default: docs\release-notes\v<Version>.md.
  -OutDir     Output directory; default: <repo root>\dist.
Relative -NotesFile / -OutDir paths are resolved against the repository root,
so the script can be invoked from any current directory.

The script is ASCII-only on purpose so Windows PowerShell 5.1 can read it
without a BOM; generated JSON/text files are always written as UTF-8 without
BOM through [System.IO.File]::WriteAllText(..., UTF8Encoding($false)).
#>
[CmdletBinding()]
param(
    [string]$Version,
    [string]$NotesFile,
    [string]$OutDir,
    [string]$AndroidApk
)

$ErrorActionPreference = 'Stop'

# ---------------------------------------------------------------------------
# Constants / helpers
# ---------------------------------------------------------------------------

$script:Utf8NoBom = New-Object System.Text.UTF8Encoding($false)
$script:Utf8Strict = New-Object System.Text.UTF8Encoding($false, $true)

$script:OutputsTouched = $false
$script:StageDir = $null
$script:ZipPath = $null
$script:LatestPath = $null
$script:SumsPath = $null
$script:OutDirFull = $null

$script:RepoSlug = 'neodeng23/Vela'
$script:RepoUrl = 'https://github.com/neodeng23/Vela'
$script:MaxZipBytes = [long](512 * 1024 * 1024)
$script:MaxInstalledBytes = [long](2 * 1024 * 1024 * 1024)
$script:MaxNotesBytes = 32 * 1024

function Write-Step {
    param([string]$Message)
    Write-Host ''
    Write-Host ("==> " + $Message)
}

function Write-Info {
    param([string]$Message)
    Write-Host ("    " + $Message)
}

function Write-Warn {
    param([string]$Message)
    Write-Host ("WARN: " + $Message) -ForegroundColor Yellow
}

function Get-Sha256Hex {
    param([string]$Path)
    $sha = [System.Security.Cryptography.SHA256]::Create()
    $stream = [System.IO.File]::OpenRead($Path)
    try {
        $hash = $sha.ComputeHash($stream)
        return ([System.BitConverter]::ToString($hash).Replace('-', '').ToLowerInvariant())
    }
    finally {
        $stream.Dispose()
        $sha.Dispose()
    }
}

function Get-StreamSha256Hex {
    param([System.IO.Stream]$Stream)
    $sha = [System.Security.Cryptography.SHA256]::Create()
    try {
        $hash = $sha.ComputeHash($Stream)
        return ([System.BitConverter]::ToString($hash).Replace('-', '').ToLowerInvariant())
    }
    finally {
        $sha.Dispose()
    }
}

function Assert-NoUtf8Bom {
    param([string]$Path)
    $bytes = [System.IO.File]::ReadAllBytes($Path)
    if ($bytes.Length -ge 3 -and $bytes[0] -eq 0xEF -and $bytes[1] -eq 0xBB -and $bytes[2] -eq 0xBF) {
        throw ("File starts with a UTF-8 BOM but must be UTF-8 without BOM: {0}" -f $Path)
    }
}

function Write-Utf8NoBom {
    param([string]$Path, [string]$Text)
    [System.IO.File]::WriteAllText($Path, $Text, $script:Utf8NoBom)
}

function Resolve-RepoRelativePath {
    param([string]$RepoRoot, [string]$Value, [string]$ParameterName)
    $candidate = $Value
    if (-not [System.IO.Path]::IsPathRooted($candidate)) {
        $candidate = [System.IO.Path]::Combine($RepoRoot, $candidate)
    }
    try {
        return [System.IO.Path]::GetFullPath($candidate)
    }
    catch {
        throw ("{0} is not a valid path: '{1}' ({2})" -f $ParameterName, $Value, $_.Exception.Message)
    }
}

function Assert-OutputChild {
    param([string]$OutDirFull, [string]$Target, [string]$ExpectedLeaf)
    $outPrefix = $OutDirFull.TrimEnd('\') + '\'
    $full = [System.IO.Path]::GetFullPath($Target)
    if (-not $full.StartsWith($outPrefix, [System.StringComparison]::OrdinalIgnoreCase)) {
        throw ("Refusing to touch a path outside the output directory: {0}" -f $full)
    }
    $parent = [System.IO.Path]::GetDirectoryName($full).TrimEnd('\') + '\'
    if (-not [string]::Equals($parent, $outPrefix, [System.StringComparison]::OrdinalIgnoreCase)) {
        throw ("Refusing to touch a path that is not directly inside the output directory: {0}" -f $full)
    }
    if (-not [string]::Equals([System.IO.Path]::GetFileName($full), $ExpectedLeaf, [System.StringComparison]::Ordinal)) {
        throw ("Refusing to touch an unexpected target: {0}" -f $full)
    }
}

function Remove-PathSafely {
    param([string]$Target, [string]$Label)
    if (-not (Test-Path -LiteralPath $Target)) {
        return
    }
    $item = Get-Item -LiteralPath $Target -Force
    if (($item.Attributes -band [System.IO.FileAttributes]::ReparsePoint) -ne 0) {
        throw ("Refusing to remove {0} because it is a reparse point / symlink: {1}" -f $Label, $Target)
    }
    Remove-Item -LiteralPath $Target -Recurse -Force
}

function Invoke-CaptureProcess {
    param([string]$FilePath, [string]$Arguments, [int]$TimeoutMs = 30000)
    $psi = New-Object System.Diagnostics.ProcessStartInfo
    $psi.FileName = $FilePath
    $psi.Arguments = $Arguments
    $psi.UseShellExecute = $false
    $psi.RedirectStandardOutput = $true
    $psi.RedirectStandardError = $true
    $psi.CreateNoWindow = $true
    $psi.WorkingDirectory = [System.IO.Path]::GetDirectoryName($FilePath)
    $proc = New-Object System.Diagnostics.Process
    $proc.StartInfo = $psi
    try {
        if (-not $proc.Start()) {
            throw ("could not start process: {0}" -f $FilePath)
        }
        $stdoutTask = $proc.StandardOutput.ReadToEndAsync()
        $stderrTask = $proc.StandardError.ReadToEndAsync()
        if (-not $proc.WaitForExit($TimeoutMs)) {
            try { $proc.Kill() } catch { }
            throw ("process did not exit within {0} ms: {1} {2}" -f $TimeoutMs, $FilePath, $Arguments)
        }
        $proc.WaitForExit()
        return [pscustomobject]@{
            ExitCode = $proc.ExitCode
            StdOut   = $stdoutTask.Result
            StdErr   = $stderrTask.Result
        }
    }
    finally {
        $proc.Dispose()
    }
}

function Invoke-GitQuery {
    param([string]$GitExe, [string]$RepoRoot, [string]$Arguments, [int]$TimeoutMs = 15000)
    # Invoke-CaptureProcess sets the child working directory to the executable's
    # own directory, so pass -C <repo root> to git explicitly.
    return Invoke-CaptureProcess -FilePath $GitExe -Arguments ('-C "' + $RepoRoot + '" ' + $Arguments) -TimeoutMs $TimeoutMs
}

function Get-ReleaseTagCheck {
    param([string]$RepoRoot, [string]$Tag)
    # Read-only local git inspection; never throws and never contacts a remote.
    # State: verified | missing | mismatch | unverified.
    $result = [pscustomobject]@{
        State      = 'unverified'
        Detail     = ''
        TagCommit  = ''
        HeadCommit = ''
        TagKind    = ''
        Dirty      = @()
    }
    $gitExe = $null
    try {
        $gitCmd = @(Get-Command git -CommandType Application -ErrorAction SilentlyContinue)
        if ($gitCmd.Count -gt 0) { $gitExe = [string]$gitCmd[0].Path }
    }
    catch {
        $gitExe = $null
    }
    if ([string]::IsNullOrWhiteSpace($gitExe)) {
        $result.Detail = 'git was not found on PATH'
        return $result
    }
    try {
        $headRun = Invoke-GitQuery -GitExe $gitExe -RepoRoot $RepoRoot -Arguments 'rev-parse --verify HEAD'
        $headOut = if ($null -eq $headRun.StdOut) { '' } else { $headRun.StdOut.Trim() }
        if ($headRun.ExitCode -ne 0 -or $headOut -notmatch '^[0-9a-fA-F]{40,64}$') {
            $result.Detail = ("could not resolve HEAD ('git rev-parse --verify HEAD' exit code {0})" -f $headRun.ExitCode)
            return $result
        }
        $result.HeadCommit = $headOut

        $statusRun = Invoke-GitQuery -GitExe $gitExe -RepoRoot $RepoRoot -Arguments 'status --porcelain'
        if ($statusRun.ExitCode -eq 0 -and $null -ne $statusRun.StdOut) {
            $result.Dirty = @($statusRun.StdOut -split "`r?`n" | Where-Object { -not [string]::IsNullOrWhiteSpace($_) })
        }

        $tagRef = 'refs/tags/' + $Tag
        $tagRun = Invoke-GitQuery -GitExe $gitExe -RepoRoot $RepoRoot -Arguments ('rev-parse -q --verify "' + $tagRef + '"')
        $tagOut = if ($null -eq $tagRun.StdOut) { '' } else { $tagRun.StdOut.Trim() }
        if ($tagRun.ExitCode -ne 0 -or [string]::IsNullOrWhiteSpace($tagOut)) {
            $result.State = 'missing'
            return $result
        }
        $commitRun = Invoke-GitQuery -GitExe $gitExe -RepoRoot $RepoRoot -Arguments ('rev-parse -q --verify "' + $tagRef + '^{commit}"')
        $commitOut = if ($null -eq $commitRun.StdOut) { '' } else { $commitRun.StdOut.Trim() }
        if ($commitRun.ExitCode -ne 0 -or $commitOut -notmatch '^[0-9a-fA-F]{40,64}$') {
            $result.Detail = ("tag {0} exists but does not resolve to a commit" -f $Tag)
            return $result
        }
        $result.TagCommit = $commitOut
        $kindRun = Invoke-GitQuery -GitExe $gitExe -RepoRoot $RepoRoot -Arguments ('cat-file -t "' + $tagRef + '"')
        $kindOut = if ($null -eq $kindRun.StdOut) { '' } else { $kindRun.StdOut.Trim() }
        if ($kindRun.ExitCode -eq 0) { $result.TagKind = $kindOut }
        if ([string]::Equals($commitOut, $headOut, [System.StringComparison]::OrdinalIgnoreCase)) {
            $result.State = 'verified'
        }
        else {
            $result.State = 'mismatch'
        }
        return $result
    }
    catch {
        $result.State = 'unverified'
        $result.Detail = $_.Exception.Message
        return $result
    }
}

# ---------------------------------------------------------------------------
# Main
# ---------------------------------------------------------------------------

try {
    $repoRoot = [System.IO.Path]::GetFullPath([System.IO.Path]::Combine($PSScriptRoot, '..', '..'))
    $script:RepoRoot = $repoRoot
    Write-Step ("Vela release packaging (repo: {0})" -f $repoRoot)

    $pubspecPath = [System.IO.Path]::Combine($repoRoot, 'desktop', 'pubspec.yaml')
    $releaseDir = [System.IO.Path]::Combine($repoRoot, 'desktop', 'build', 'windows', 'x64', 'runner', 'Release')
    $binDir = [System.IO.Path]::Combine($repoRoot, 'bin')
    $cmakePath = [System.IO.Path]::Combine($repoRoot, 'desktop', 'windows', 'vela_libmpv.cmake')
    $readmePath = [System.IO.Path]::Combine($repoRoot, 'README.md')
    $serverExe = [System.IO.Path]::Combine($binDir, 'vela-server.exe')
    $updaterExe = [System.IO.Path]::Combine($binDir, 'vela-updater.exe')

    # --- 1. Version from pubspec -------------------------------------------------
    if (-not (Test-Path -LiteralPath $pubspecPath -PathType Leaf)) {
        throw ("desktop/pubspec.yaml not found: {0}" -f $pubspecPath)
    }
    $pubspecText = [System.IO.File]::ReadAllText($pubspecPath, $script:Utf8Strict)
    $pubVersionMatch = [regex]::Match($pubspecText, '(?m)^\s*version:\s*([^\s#]+)')
    if (-not $pubVersionMatch.Success) {
        throw ("Could not read the 'version:' field from desktop/pubspec.yaml: {0}" -f $pubspecPath)
    }
    $pubVersionRaw = $pubVersionMatch.Groups[1].Value.Trim()
    $versionParts = [regex]::Match($pubVersionRaw, '^(\d+)\.(\d+)\.(\d+)\+(\d+)$')
    if (-not $versionParts.Success) {
        throw ("desktop/pubspec.yaml version '{0}' must look like X.Y.Z+N (for example 0.0.2+2)." -f $pubVersionRaw)
    }
    $pubVersion = "{0}.{1}.{2}" -f $versionParts.Groups[1].Value, $versionParts.Groups[2].Value, $versionParts.Groups[3].Value
    [long]$buildNumber = 0
    if (-not [long]::TryParse($versionParts.Groups[4].Value, [ref]$buildNumber) -or $buildNumber -lt 0 -or $buildNumber -gt [int]::MaxValue) {
        throw ("desktop/pubspec.yaml build number is not a valid non-negative 32-bit integer: '{0}'" -f $pubVersionRaw)
    }
    $build = [int]$buildNumber

    if ([string]::IsNullOrWhiteSpace($Version)) {
        $Version = $pubVersion
    }
    else {
        $Version = $Version.Trim()
    }
    if ($Version -notmatch '^\d+\.\d+\.\d+$') {
        throw ("-Version must be a semver X.Y.Z without a leading 'v' (got '{0}')." -f $Version)
    }
    if (-not [string]::Equals($Version, $pubVersion, [System.StringComparison]::Ordinal)) {
        throw ("Version mismatch: -Version is '{0}' but desktop/pubspec.yaml says '{1}' (semver '{2}'). Bump pubspec.yaml and rebuild first." -f $Version, $pubVersionRaw, $pubVersion)
    }
    Write-Info ("version {0} (build {1}) from desktop/pubspec.yaml" -f $Version, $build)

    $sectionTag = 'v' + $Version
    $stageName = 'Vela-{0}-windows-x64' -f $Version
    $zipName = $stageName + '.zip'
    $releaseUrl = '{0}/releases/tag/{1}' -f $script:RepoUrl, $sectionTag
    $downloadPrefix = '{0}/releases/download/{1}/' -f $script:RepoUrl, $sectionTag
    $assetUrl = $downloadPrefix + $zipName

    # --- 2. Release notes ---------------------------------------------------------
    if ([string]::IsNullOrWhiteSpace($NotesFile)) {
        $NotesFile = 'docs\release-notes\{0}.md' -f $sectionTag
    }
    $notesFull = Resolve-RepoRelativePath -RepoRoot $repoRoot -Value $NotesFile -ParameterName '-NotesFile'
    if (-not (Test-Path -LiteralPath $notesFull -PathType Leaf)) {
        throw ("Release notes file not found: {0}. Create it or pass -NotesFile <path>." -f $notesFull)
    }
    try {
        $notesText = [System.IO.File]::ReadAllText($notesFull, $script:Utf8Strict)
    }
    catch {
        throw ("Release notes file is not valid UTF-8: {0} ({1})" -f $notesFull, $_.Exception.Message)
    }
    if ([string]::IsNullOrWhiteSpace($notesText)) {
        throw ("Release notes file is empty: {0}" -f $notesFull)
    }
    $notesBytes = [System.Text.Encoding]::UTF8.GetByteCount($notesText)
    if ($notesBytes -gt $script:MaxNotesBytes) {
        throw ("Release notes are {0} bytes in UTF-8, which exceeds the {1}-byte (32 KiB) limit enforced by the client." -f $notesBytes, $script:MaxNotesBytes)
    }
    Write-Info ("notes: {0} ({1} bytes UTF-8)" -f $notesFull, $notesBytes)

    # --- Output directory ---------------------------------------------------------
    if ([string]::IsNullOrWhiteSpace($OutDir)) {
        $OutDir = 'dist'
    }
    $outFull = Resolve-RepoRelativePath -RepoRoot $repoRoot -Value $OutDir -ParameterName '-OutDir'
    $script:OutDirFull = $outFull
    $releaseFull = [System.IO.Path]::GetFullPath($releaseDir).TrimEnd('\')
    if ([string]::Equals($outFull, $releaseFull, [System.StringComparison]::OrdinalIgnoreCase) -or
        $outFull.StartsWith($releaseFull + '\', [System.StringComparison]::OrdinalIgnoreCase)) {
        throw ("-OutDir must not be inside the Flutter Release directory ({0}); got {1}." -f $releaseFull, $outFull)
    }
    if (Test-Path -LiteralPath $outFull -PathType Leaf) {
        throw ("Output path exists and is a file, not a directory: {0}" -f $outFull)
    }

    # --- 3. Validate build inputs (read-only; dist is untouched on failure here) --
    Write-Step 'Validating build inputs'
    if (-not (Test-Path -LiteralPath $releaseDir -PathType Container)) {
        throw ("Flutter Release directory not found: {0}. Run 'flutter build windows --release' first." -f $releaseDir)
    }
    if (-not (Test-Path -LiteralPath $readmePath -PathType Leaf)) {
        throw ("Repository README.md not found: {0}" -f $readmePath)
    }

    $releaseRequired = @('vela.exe', 'data\app.so', 'data\icudtl.dat', 'libmpv-2.dll', 'flutter_windows.dll')
    foreach ($rel in $releaseRequired) {
        $full = [System.IO.Path]::Combine($releaseDir, $rel)
        if (-not (Test-Path -LiteralPath $full -PathType Leaf)) {
            throw ("Required file is missing from the Flutter Release output: {0} (looked for {1}). Rebuild with 'flutter build windows --release'." -f $rel, $full)
        }
    }
    $releasePlugins = @(Get-ChildItem -LiteralPath $releaseDir -File -Force | Where-Object { $_.Name -like '*_plugin.dll' })
    if ($releasePlugins.Count -lt 1) {
        throw ("No *_plugin.dll found in {0}; the Flutter Windows build output looks incomplete." -f $releaseDir)
    }

    # A used/dev Release directory can contain vela-data (user data). Never
    # package it and never silently drop it: fail with an actionable error.
    $releaseVelaData = [System.IO.Path]::Combine($releaseDir, 'vela-data')
    if (Test-Path -LiteralPath $releaseVelaData) {
        throw ("Refusing to package: the Flutter Release directory contains 'vela-data' ({0}). That is user data from running the app in place; remove it from Release (keep your copy elsewhere) and run the script again." -f $releaseVelaData)
    }
    # Top-level bin\ is a user-supplied PATH helper directory (like ffmpeg.exe /
    # ffprobe.exe): the updater protects it, so it must never be packaged.
    # Having it in Release is not an error; it is excluded and warned about.
    $releaseExcluded = @('bin', 'ffmpeg.exe', 'ffprobe.exe', 'package-manifest.json', 'README.md')
    foreach ($name in @('ffmpeg.exe', 'ffprobe.exe')) {
        $candidate = [System.IO.Path]::Combine($releaseDir, $name)
        if (Test-Path -LiteralPath $candidate) {
            Write-Warn ("{0} exists in Release and will NOT be copied into the package (ffmpeg/ffprobe are supplied by the user, not bundled)." -f $name)
        }
    }
    $releaseBinDir = [System.IO.Path]::Combine($releaseDir, 'bin')
    if (Test-Path -LiteralPath $releaseBinDir) {
        Write-Warn ("top-level 'bin' exists in Release ({0}) and will NOT be copied into the package (bin\ is a user-supplied PATH helper directory protected by the updater, not bundled)." -f $releaseBinDir)
    }

    # vela.exe version resource: ProductVersion must be X.Y.Z+N; FileVersion may
    # be that same string or the numeric X.Y.Z.N form.
    $velaExe = [System.IO.Path]::Combine($releaseDir, 'vela.exe')
    $versionInfo = [System.Diagnostics.FileVersionInfo]::GetVersionInfo($velaExe)
    $productVersion = if ($null -eq $versionInfo.ProductVersion) { '' } else { $versionInfo.ProductVersion.Trim() }
    $fileVersion = if ($null -eq $versionInfo.FileVersion) { '' } else { $versionInfo.FileVersion.Trim() }
    $expectedProductVersion = '{0}+{1}' -f $Version, $build
    $acceptedFileVersions = @($expectedProductVersion, ('{0}.{1}' -f $Version, $build))
    if (-not [string]::Equals($productVersion, $expectedProductVersion, [System.StringComparison]::Ordinal)) {
        throw ("vela.exe version mismatch: ProductVersion is '{0}', expected '{1}'. Rebuild the Flutter app from the current pubspec.yaml (version {2})." -f $productVersion, $expectedProductVersion, $pubVersionRaw)
    }
    if ($acceptedFileVersions -notcontains $fileVersion) {
        throw ("vela.exe version mismatch: FileVersion is '{0}', expected '{1}' or '{2}'." -f $fileVersion, $expectedProductVersion, $acceptedFileVersions[1])
    }
    Write-Info ("vela.exe: FileVersion={0}, ProductVersion={1}" -f $fileVersion, $productVersion)

    # vela-server.exe --version must print exactly "vela-server <Version>".
    if (-not (Test-Path -LiteralPath $serverExe -PathType Leaf)) {
        throw ("bin\vela-server.exe not found: {0}. Build it first: go build -ldflags `"-X main.version={1}`" -o bin\vela-server.exe .\server" -f $serverExe, $Version)
    }
    if (-not (Test-Path -LiteralPath $updaterExe -PathType Leaf)) {
        throw ("bin\vela-updater.exe not found: {0}. Build it first: go build -ldflags `"-s -w -H=windowsgui`" -o bin\vela-updater.exe .\updater" -f $updaterExe)
    }
    try {
        $serverRun = Invoke-CaptureProcess -FilePath $serverExe -Arguments '--version' -TimeoutMs 30000
    }
    catch {
        throw ("Failed to run 'bin\vela-server.exe --version': {0}" -f $_.Exception.Message)
    }
    $serverOut = ''
    if ($null -ne $serverRun.StdOut) { $serverOut = $serverRun.StdOut.Trim() }
    $serverErr = ''
    if ($null -ne $serverRun.StdErr) { $serverErr = $serverRun.StdErr.Trim() }
    $expectedServerVersion = 'vela-server {0}' -f $Version
    if ($serverRun.ExitCode -ne 0 -or -not [string]::Equals($serverOut, $expectedServerVersion, [System.StringComparison]::Ordinal)) {
        throw ("bin\vela-server.exe --version check failed: exit code {0}, output '{1}', stderr '{2}'; expected exit 0 and output '{3}'. Rebuild with -ldflags `"-X main.version={4}`"." -f $serverRun.ExitCode, $serverOut, $serverErr, $expectedServerVersion, $Version)
    }
    Write-Info ("bin\vela-server.exe --version => {0}" -f $serverOut)

    # Full libmpv: expected size and SHA-256 come straight from
    # desktop/windows/vela_libmpv.cmake. Both constants are required and are
    # verified against the actual Release\libmpv-2.dll; no duplicate constants
    # and no fallback live in this script.
    if (-not (Test-Path -LiteralPath $cmakePath -PathType Leaf)) {
        throw ("desktop\windows\vela_libmpv.cmake not found: {0}; cannot verify the full libmpv build." -f $cmakePath)
    }
    try {
        $cmakeText = [System.IO.File]::ReadAllText($cmakePath, $script:Utf8Strict)
    }
    catch {
        throw ("Could not read desktop\windows\vela_libmpv.cmake as UTF-8: {0}" -f $_.Exception.Message)
    }
    $shaConstMatches = [regex]::Matches($cmakeText, 'set\(\s*VELA_LIBMPV_DLL_SHA256\s+"([0-9a-fA-F]{64})"\s*\)')
    if ($shaConstMatches.Count -ne 1) {
        throw ("Could not parse VELA_LIBMPV_DLL_SHA256 from desktop\windows\vela_libmpv.cmake (expected exactly one set(VELA_LIBMPV_DLL_SHA256 `"<64 hex>`") line, found {0}). Fix the cmake constant; the script does not keep its own copy." -f $shaConstMatches.Count)
    }
    $expectedLibmpvSha = $shaConstMatches[0].Groups[1].Value.ToLowerInvariant()
    $sizeConstMatches = [regex]::Matches($cmakeText, 'set\(\s*VELA_LIBMPV_DLL_SIZE\s+([^\s\)]+)\s*\)')
    if ($sizeConstMatches.Count -ne 1) {
        throw ("Could not parse VELA_LIBMPV_DLL_SIZE from desktop\windows\vela_libmpv.cmake (expected exactly one set(VELA_LIBMPV_DLL_SIZE `"<bytes>`") line, found {0}). Add the expected full libmpv-2.dll size to the cmake file; the script does not keep its own copy." -f $sizeConstMatches.Count)
    }
    $rawLibmpvSize = $sizeConstMatches[0].Groups[1].Value.Trim('"')
    [long]$expectedLibmpvSize = 0
    if (-not [long]::TryParse($rawLibmpvSize, [System.Globalization.NumberStyles]::None, [System.Globalization.CultureInfo]::InvariantCulture, [ref]$expectedLibmpvSize) -or $expectedLibmpvSize -le 0) {
        throw ("VELA_LIBMPV_DLL_SIZE in desktop\windows\vela_libmpv.cmake is not a positive integer byte count: '{0}'." -f $rawLibmpvSize)
    }

    $libmpvPath = [System.IO.Path]::Combine($releaseDir, 'libmpv-2.dll')
    $libmpvFile = Get-Item -LiteralPath $libmpvPath -Force
    $libmpvSize = [long]$libmpvFile.Length
    $libmpvSha = Get-Sha256Hex $libmpvPath
    if (-not [string]::Equals($libmpvSha, $expectedLibmpvSha, [System.StringComparison]::Ordinal)) {
        throw ("libmpv-2.dll SHA-256 mismatch: actual {0} ({1} bytes), expected {2} from desktop\windows\vela_libmpv.cmake. Release is not using the full libmpv build (or the build is stale); see desktop\windows\LIBMPV.md." -f $libmpvSha, $libmpvSize, $expectedLibmpvSha)
    }
    if ($libmpvSize -ne $expectedLibmpvSize) {
        throw ("libmpv-2.dll size mismatch: actual {0} bytes, expected {1} from VELA_LIBMPV_DLL_SIZE in desktop\windows\vela_libmpv.cmake. Release is not using the full libmpv build (or the build is stale); see desktop\windows\LIBMPV.md." -f $libmpvSize, $expectedLibmpvSize)
    }
    Write-Info ("libmpv-2.dll: full build verified (size {0} bytes, SHA-256 {1})" -f $libmpvSize, $libmpvSha)

    # --- 4. Prepare output targets (first mutation of dist/) ---------------------
    Write-Step ("Preparing output directory {0}" -f $outFull)
    [void][System.IO.Directory]::CreateDirectory($outFull)
    $stageDir = [System.IO.Path]::Combine($outFull, $stageName)
    $zipPath = [System.IO.Path]::Combine($outFull, $zipName)
    $latestPath = [System.IO.Path]::Combine($outFull, 'latest.json')
    $sumsPath = [System.IO.Path]::Combine($outFull, 'SHA256SUMS.txt')
    $script:StageDir = $stageDir
    $script:ZipPath = $zipPath
    $script:LatestPath = $latestPath
    $script:SumsPath = $sumsPath

    Assert-OutputChild -OutDirFull $outFull -Target $stageDir -ExpectedLeaf $stageName
    Assert-OutputChild -OutDirFull $outFull -Target $zipPath -ExpectedLeaf $zipName
    Assert-OutputChild -OutDirFull $outFull -Target $latestPath -ExpectedLeaf 'latest.json'
    Assert-OutputChild -OutDirFull $outFull -Target $sumsPath -ExpectedLeaf 'SHA256SUMS.txt'

    $script:OutputsTouched = $true
    # Only the build directory / zip belonging to this version are removed.
    Remove-PathSafely -Target $stageDir -Label 'previous package directory'
    Remove-PathSafely -Target $zipPath -Label 'previous package zip'
    [void][System.IO.Directory]::CreateDirectory($stageDir)

    # --- 5. Assemble the package directory ---------------------------------------
    Write-Step ("Assembling {0}" -f $stageDir)
    $releaseRoot = [System.IO.Path]::GetFullPath($releaseDir).TrimEnd('\')
    $releaseFiles = @(Get-ChildItem -LiteralPath $releaseRoot -Recurse -Force -File)
    $copiedFromRelease = 0
    foreach ($file in $releaseFiles) {
        $rel = $file.FullName.Substring($releaseRoot.Length + 1)
        $top = $rel.Split('\')[0]
        if ($releaseExcluded -contains $top) { continue }
        $dest = [System.IO.Path]::Combine($stageDir, $rel)
        $destParent = [System.IO.Path]::GetDirectoryName($dest)
        if (-not [System.IO.Directory]::Exists($destParent)) {
            [void][System.IO.Directory]::CreateDirectory($destParent)
        }
        [System.IO.File]::Copy($file.FullName, $dest, $true)
        $copiedFromRelease++
    }
    Write-Info ("copied {0} files from Release (excluded top-level: vela-data, bin, ffmpeg.exe, ffprobe.exe, package-manifest.json, README.md)" -f $copiedFromRelease)

    [System.IO.File]::Copy($serverExe, [System.IO.Path]::Combine($stageDir, 'vela-server.exe'), $true)
    [System.IO.File]::Copy($updaterExe, [System.IO.Path]::Combine($stageDir, 'vela-updater.exe'), $true)
    [System.IO.File]::Copy($readmePath, [System.IO.Path]::Combine($stageDir, 'README.md'), $true)
    Write-Info 'copied bin\vela-server.exe, bin\vela-updater.exe and README.md'

    # Scan the assembled tree: nothing forbidden may ever reach the zip.
    $stageRoot = [System.IO.Path]::GetFullPath($stageDir).TrimEnd('\')
    $stageFiles = @(Get-ChildItem -LiteralPath $stageRoot -Recurse -Force -File)
    foreach ($entry in @(Get-ChildItem -LiteralPath $stageRoot -Force)) {
        if ($entry.Name -ieq 'vela-data') {
            throw ("Refusing to package: assembled output contains a top-level 'vela-data' entry ({0})." -f $entry.FullName)
        }
        if ($entry.Name -ieq 'bin') {
            throw ("Refusing to package: assembled output contains a top-level 'bin' entry ({0}). Top-level bin\ is reserved for user-supplied PATH helpers and is protected by the updater; it must not be bundled. Remove it from Release and run the script again." -f $entry.FullName)
        }
    }
    foreach ($file in $stageFiles) {
        $rel = $file.FullName.Substring($stageRoot.Length + 1).Replace('\', '/')
        $segs = $rel.Split('/')
        foreach ($seg in $segs) {
            if ($seg -ieq 'vela-data') {
                throw ("Refusing to package: assembled output contains a vela-data path: '{0}'." -f $rel)
            }
        }
        if ($segs[0] -ieq 'bin') {
            throw ("Refusing to package: assembled output contains a top-level 'bin' path: '{0}'. Top-level bin\ is reserved for user-supplied PATH helpers and is protected by the updater; it must not be bundled. Remove it from Release and run the script again." -f $rel)
        }
        $leaf = $segs[$segs.Length - 1]
        if ($leaf -ieq 'ffmpeg.exe' -or $leaf -ieq 'ffprobe.exe') {
            throw ("Refusing to package: assembled output contains '{0}'. ffmpeg.exe / ffprobe.exe must never be bundled (user-supplied files are protected by the updater, not shipped)." -f $rel)
        }
    }

    $requiredStage = @('vela.exe', 'vela-server.exe', 'vela-updater.exe', 'data\app.so', 'data\icudtl.dat', 'libmpv-2.dll', 'flutter_windows.dll', 'README.md')
    $missingStage = @()
    foreach ($rel in $requiredStage) {
        $full = [System.IO.Path]::Combine($stageRoot, $rel)
        if (-not (Test-Path -LiteralPath $full -PathType Leaf)) { $missingStage += $rel }
    }
    if ($missingStage.Count -gt 0) {
        throw ("Assembled package is missing required file(s): {0}" -f ($missingStage -join ', '))
    }
    $stagePlugins = @(Get-ChildItem -LiteralPath $stageRoot -File -Force | Where-Object { $_.Name -like '*_plugin.dll' })
    if ($stagePlugins.Count -lt 1) {
        throw 'Assembled package contains no *_plugin.dll; the Flutter build output looks incomplete.'
    }

    # --- 6. package-manifest.json ------------------------------------------------
    Write-Step 'Generating package-manifest.json'
    $manifestPath = [System.IO.Path]::Combine($stageRoot, 'package-manifest.json')
    $relList = New-Object System.Collections.Generic.List[string]
    foreach ($file in $stageFiles) {
        if ([string]::Equals($file.FullName, $manifestPath, [System.StringComparison]::OrdinalIgnoreCase)) { continue }
        $rel = $file.FullName.Substring($stageRoot.Length + 1).Replace('\', '/')
        $relList.Add($rel)
    }
    $relPaths = $relList.ToArray()
    [System.Array]::Sort($relPaths, [System.StringComparer]::Ordinal)

    $manifestEntries = New-Object System.Collections.ArrayList
    [long]$installedSize = 0
    foreach ($rel in $relPaths) {
        $full = [System.IO.Path]::Combine($stageRoot, $rel.Replace('/', '\'))
        $info = New-Object System.IO.FileInfo($full)
        $size = [long]$info.Length
        $sha = Get-Sha256Hex $full
        if ($size -lt 0) { throw ("Negative file size for '{0}'" -f $rel) }
        [void]$manifestEntries.Add([ordered]@{ path = $rel; size = $size; sha256 = $sha })
        $installedSize += $size
    }
    if ($manifestEntries.Count -lt 1) {
        throw 'Assembled package contains no files; refusing to build an empty manifest.'
    }
    if ($installedSize -le 0 -or $installedSize -gt $script:MaxInstalledBytes) {
        throw ("installed_size {0} is outside the accepted range (1..{1} bytes)." -f $installedSize, $script:MaxInstalledBytes)
    }

    $manifestObject = [ordered]@{
        schema_version = 1
        version        = $Version
        build          = $build
        files          = @($manifestEntries.ToArray())
        installed_size = [long]$installedSize
    }
    $manifestJson = $manifestObject | ConvertTo-Json -Depth 10
    Write-Utf8NoBom -Path $manifestPath -Text ($manifestJson + "`n")
    Write-Info ("manifest: {0} files, installed_size {1} bytes" -f $manifestEntries.Count, $installedSize)

    # --- 7. Zip (entries always '/', single top-level directory) -----------------
    Write-Step ("Creating {0}" -f $zipPath)
    Add-Type -AssemblyName System.IO.Compression
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $zipArchive = [System.IO.Compression.ZipFile]::Open($zipPath, [System.IO.Compression.ZipArchiveMode]::Create)
    try {
        # .NET Framework's ZipFile.CreateFromDirectory writes entry names with
        # '\' on Windows PowerShell 5.1, which the updater rejects. Build the
        # archive entry by entry with explicit '/' names instead.
        foreach ($rel in $relPaths) {
            $full = [System.IO.Path]::Combine($stageRoot, $rel.Replace('/', '\'))
            $entryName = $stageName + '/' + $rel
            [void][System.IO.Compression.ZipFileExtensions]::CreateEntryFromFile($zipArchive, $full, $entryName, [System.IO.Compression.CompressionLevel]::Optimal)
        }
        $manifestEntryName = $stageName + '/package-manifest.json'
        [void][System.IO.Compression.ZipFileExtensions]::CreateEntryFromFile($zipArchive, $manifestPath, $manifestEntryName, [System.IO.Compression.CompressionLevel]::Optimal)
    }
    finally {
        $zipArchive.Dispose()
    }

    $zipInfo = New-Object System.IO.FileInfo($zipPath)
    $zipSize = [long]$zipInfo.Length
    $zipSha = Get-Sha256Hex $zipPath
    if ($zipSize -le 0 -or $zipSize -gt $script:MaxZipBytes) {
        throw ("Zip size {0} is outside the accepted range (1..{1} bytes)." -f $zipSize, $script:MaxZipBytes)
    }
    if ($zipSha -cnotmatch '^[0-9a-f]{64}$') {
        throw ("Internal error: zip SHA-256 is not 64 lowercase hex characters: {0}" -f $zipSha)
    }
    Write-Info ("zip: {0} bytes, SHA-256 {1}" -f $zipSize, $zipSha)

    # --- 8. latest.json -----------------------------------------------------------
    Write-Step 'Writing latest.json'
    $builtAt = [System.DateTime]::UtcNow.ToString("yyyy-MM-dd'T'HH:mm:ss'Z'", [System.Globalization.CultureInfo]::InvariantCulture)
    $assets = [ordered]@{
        'windows-x64' = [ordered]@{
            name           = $zipName
            url            = $assetUrl
            size           = [long]$zipSize
            sha256         = $zipSha
            installed_size = [long]$installedSize
        }
    }
    # Optional Android APK (built by scripts/build-android.sh). The client
    # picks `android-arm64` when running as the Android shell; the manifest
    # parser requires no installed_size for it (the system installs the APK).
    if (-not [string]::IsNullOrWhiteSpace($AndroidApk)) {
        $apkFull = [System.IO.Path]::GetFullPath($AndroidApk)
        if (-not (Test-Path -LiteralPath $apkFull -PathType Leaf)) {
            throw ("Android APK not found: {0}" -f $apkFull)
        }
        $apkName = [System.IO.Path]::GetFileName($apkFull)
        $expectedApkName = 'Vela-{0}-android-arm64.apk' -f $Version
        if (-not [string]::Equals($apkName, $expectedApkName, [System.StringComparison]::Ordinal)) {
            throw ("Android APK must be named {0}, got {1}" -f $expectedApkName, $apkName)
        }
        $apkSize = (Get-Item -LiteralPath $apkFull).Length
        $apkSha = Get-Sha256Hex $apkFull
        $apkDest = [System.IO.Path]::Combine($outFull, $apkName)
        Assert-OutputChild -OutDirFull $outFull -Target $apkDest -ExpectedLeaf $apkName
        Copy-Item -LiteralPath $apkFull -Destination $apkDest -Force
        Write-Info ("apk: {0} bytes, SHA-256 {1}" -f $apkSize, $apkSha)
        $assets['android-arm64'] = [ordered]@{
            name   = $apkName
            url    = ($releaseUrl -replace '/tag/', '/download/') + '/' + $apkName
            size   = [long]$apkSize
            sha256 = $apkSha
        }
    }
    $latestObject = [ordered]@{
        schema_version = 1
        version        = $Version
        build          = $build
        tag            = $sectionTag
        built_at       = $builtAt
        release_url    = $releaseUrl
        notes          = $notesText
        assets         = $assets
    }
    $latestJson = $latestObject | ConvertTo-Json -Depth 10
    Write-Utf8NoBom -Path $latestPath -Text ($latestJson + "`n")
    Write-Info ("latest.json: tag {0}, built_at {1}" -f $sectionTag, $builtAt)

    # --- 9. Self-check the written outputs ---------------------------------------
    Write-Step 'Verifying outputs (re-reading latest.json, manifest and zip from disk)'

    # latest.json
    Assert-NoUtf8Bom -Path $latestPath
    $latestBytes = [System.IO.File]::ReadAllBytes($latestPath)
    $latestTextOnDisk = $script:Utf8Strict.GetString($latestBytes)
    $latestParsed = $latestTextOnDisk | ConvertFrom-Json
    if ($latestParsed.schema_version -ne 1) { throw ("Self-check: latest.json schema_version is '{0}', expected 1." -f $latestParsed.schema_version) }
    if (-not [string]::Equals([string]$latestParsed.version, $Version, [System.StringComparison]::Ordinal)) { throw ("Self-check: latest.json version is '{0}', expected '{1}'." -f $latestParsed.version, $Version) }
    if ($latestParsed.build -ne $build) { throw ("Self-check: latest.json build is '{0}', expected {1}." -f $latestParsed.build, $build) }
    if (-not [string]::Equals([string]$latestParsed.tag, $sectionTag, [System.StringComparison]::Ordinal)) { throw ("Self-check: latest.json tag is '{0}', expected '{1}'." -f $latestParsed.tag, $sectionTag) }
    if ([string]$latestParsed.built_at -notmatch '^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z$') { throw ("Self-check: latest.json built_at is not UTC RFC3339 (yyyy-MM-ddTHH:mm:ssZ): '{0}'." -f $latestParsed.built_at) }
    if (-not [string]::Equals([string]$latestParsed.built_at, $builtAt, [System.StringComparison]::Ordinal)) { throw ("Self-check: latest.json built_at is '{0}', expected '{1}'." -f $latestParsed.built_at, $builtAt) }
    if (-not [string]::Equals([string]$latestParsed.release_url, $releaseUrl, [System.StringComparison]::Ordinal)) { throw ("Self-check: latest.json release_url is '{0}', expected '{1}'." -f $latestParsed.release_url, $releaseUrl) }
    if (-not [string]::Equals([string]$latestParsed.notes, $notesText, [System.StringComparison]::Ordinal)) { throw 'Self-check: latest.json notes differ from the release notes file.' }
    if ([System.Text.Encoding]::UTF8.GetByteCount([string]$latestParsed.notes) -gt $script:MaxNotesBytes) { throw 'Self-check: latest.json notes exceed 32 KiB.' }
    if ($null -eq $latestParsed.assets) { throw 'Self-check: latest.json is missing assets.' }
    $latestAsset = $latestParsed.assets.'windows-x64'
    if ($null -eq $latestAsset) { throw "Self-check: latest.json is missing assets['windows-x64']." }
    if (-not [string]::Equals([string]$latestAsset.name, $zipName, [System.StringComparison]::Ordinal)) { throw ("Self-check: latest.json asset name is '{0}', expected '{1}'." -f $latestAsset.name, $zipName) }
    if (-not [string]::Equals([string]$latestAsset.url, $assetUrl, [System.StringComparison]::Ordinal)) { throw ("Self-check: latest.json asset url is '{0}', expected '{1}'." -f $latestAsset.url, $assetUrl) }
    if (-not ([string]$latestAsset.url).StartsWith($downloadPrefix, [System.StringComparison]::Ordinal) -or -not ([string]$latestAsset.url).EndsWith('/' + $zipName, [System.StringComparison]::Ordinal)) { throw 'Self-check: latest.json asset url is not pinned to the version download prefix and zip name.' }
    if (-not ($latestAsset.size -is [int] -or $latestAsset.size -is [long])) { throw 'Self-check: latest.json asset size is not an integer.' }
    if (-not ($latestAsset.installed_size -is [int] -or $latestAsset.installed_size -is [long])) { throw 'Self-check: latest.json asset installed_size is not an integer.' }
    if ([long]$latestAsset.size -ne $zipSize) { throw ("Self-check: latest.json size {0} != actual zip length {1}." -f $latestAsset.size, $zipSize) }
    $zipShaOnDisk = Get-Sha256Hex $zipPath
    if (-not [string]::Equals([string]$latestAsset.sha256, $zipShaOnDisk, [System.StringComparison]::Ordinal)) { throw ("Self-check: latest.json sha256 '{0}' != actual zip SHA-256 '{1}'." -f $latestAsset.sha256, $zipShaOnDisk) }
    if ([string]$latestAsset.sha256 -cnotmatch '^[0-9a-f]{64}$') { throw 'Self-check: latest.json sha256 is not 64 lowercase hex characters.' }
    if ([long]$latestAsset.installed_size -ne $installedSize) { throw ("Self-check: latest.json installed_size {0} != manifest installed_size {1}." -f $latestAsset.installed_size, $installedSize) }
    if (-not [string]::IsNullOrWhiteSpace($AndroidApk)) {
        $latestApk = $latestParsed.assets.'android-arm64'
        if ($null -eq $latestApk) { throw "Self-check: latest.json is missing assets['android-arm64'] although -AndroidApk was given." }
        if (-not [string]::Equals([string]$latestApk.name, $apkName, [System.StringComparison]::Ordinal)) { throw ("Self-check: latest.json apk name is '{0}', expected '{1}'." -f $latestApk.name, $apkName) }
        if ([long]$latestApk.size -ne $apkSize) { throw ("Self-check: latest.json apk size {0} != actual apk length {1}." -f $latestApk.size, $apkSize) }
        $apkShaOnDisk = Get-Sha256Hex $apkDest
        if (-not [string]::Equals([string]$latestApk.sha256, $apkShaOnDisk, [System.StringComparison]::Ordinal)) { throw ("Self-check: latest.json apk sha256 '{0}' != actual apk SHA-256 '{1}'." -f $latestApk.sha256, $apkShaOnDisk) }
        if ($null -ne $latestApk.installed_size) { throw "Self-check: android-arm64 asset must not carry installed_size (the system installs the APK)." }
    }

    # manifest on disk
    Assert-NoUtf8Bom -Path $manifestPath
    $manifestBytes = [System.IO.File]::ReadAllBytes($manifestPath)
    $manifestTextOnDisk = $script:Utf8Strict.GetString($manifestBytes)
    $manifestParsed = $manifestTextOnDisk | ConvertFrom-Json
    if ($manifestParsed.schema_version -ne 1) { throw ("Self-check: package-manifest.json schema_version is '{0}', expected 1." -f $manifestParsed.schema_version) }
    if (-not [string]::Equals([string]$manifestParsed.version, $Version, [System.StringComparison]::Ordinal)) { throw ("Self-check: package-manifest.json version is '{0}', expected '{1}'." -f $manifestParsed.version, $Version) }
    if ($manifestParsed.build -ne $build) { throw ("Self-check: package-manifest.json build is '{0}', expected {1}." -f $manifestParsed.build, $build) }
    if ($null -eq $manifestParsed.files) { throw 'Self-check: package-manifest.json has no files array.' }
    $manifestFileItems = @($manifestParsed.files)
    $manifestMap = New-Object 'System.Collections.Generic.Dictionary[string,object]' ([System.StringComparer]::OrdinalIgnoreCase)
    $manifestOrdSet = New-Object 'System.Collections.Generic.HashSet[string]' ([System.StringComparer]::Ordinal)
    [long]$manifestSizeSum = 0
    foreach ($item in $manifestFileItems) {
        if ($null -eq $item.path) { throw 'Self-check: a package-manifest.json file entry has no path.' }
        $mp = [string]$item.path
        if ([string]::IsNullOrEmpty($mp) -or $mp.Contains('\') -or $mp.StartsWith('/') -or $mp.Contains(':')) { throw ("Self-check: invalid manifest path '{0}'." -f $mp) }
        $msegs = $mp.Split('/')
        foreach ($seg in $msegs) {
            if ($seg.Length -eq 0 -or $seg -eq '.' -or $seg -eq '..') { throw ("Self-check: invalid manifest path '{0}'." -f $mp) }
            if ($seg -ieq 'vela-data') { throw ("Self-check: manifest lists forbidden vela-data path '{0}'." -f $mp) }
        }
        if ($msegs[0] -ieq 'bin') { throw ("Self-check: manifest lists forbidden top-level bin path '{0}'. Top-level bin\ is protected by the updater and must not be bundled; remove it from Release and run the script again." -f $mp) }
        $mleaf = $msegs[$msegs.Length - 1]
        if ($mleaf -ieq 'ffmpeg.exe' -or $mleaf -ieq 'ffprobe.exe') { throw ("Self-check: manifest lists forbidden executable '{0}'." -f $mp) }
        if ($mp -ieq 'package-manifest.json') { throw 'Self-check: package-manifest.json must not list itself.' }
        if (-not ($item.size -is [int] -or $item.size -is [long])) { throw ("Self-check: manifest size for '{0}' is not an integer." -f $mp) }
        if ([long]$item.size -lt 0) { throw ("Self-check: manifest size for '{0}' is negative." -f $mp) }
        if (-not [string]::Equals([string]$item.sha256, ([string]$item.sha256).ToLowerInvariant(), [System.StringComparison]::Ordinal) -or ([string]$item.sha256) -cnotmatch '^[0-9a-f]{64}$') { throw ("Self-check: manifest sha256 for '{0}' is not 64 lowercase hex characters." -f $mp) }
        if ($manifestMap.ContainsKey($mp)) { throw ("Self-check: duplicate manifest path (case-insensitive): '{0}'." -f $mp) }
        $manifestMap.Add($mp, [pscustomobject]@{ Size = [long]$item.size; Sha256 = [string]$item.sha256 })
        [void]$manifestOrdSet.Add($mp)
        $manifestSizeSum += [long]$item.size
    }
    if ($manifestSizeSum -ne $installedSize) { throw ("Self-check: manifest file sizes sum to {0}, but installed_size is {1}." -f $manifestSizeSum, $installedSize) }
    if ([long]$manifestParsed.installed_size -ne $installedSize) { throw ("Self-check: package-manifest.json installed_size is '{0}', expected {1}." -f $manifestParsed.installed_size, $installedSize) }
    if ($manifestMap.Count -ne $manifestFileItems.Count) { throw 'Self-check: package-manifest.json contains duplicate file entries.' }

    $requiredRel = @('vela.exe', 'vela-server.exe', 'vela-updater.exe', 'data/app.so', 'data/icudtl.dat', 'libmpv-2.dll', 'flutter_windows.dll', 'README.md')
    foreach ($rel in $requiredRel) {
        if (-not $manifestMap.ContainsKey($rel)) { throw ("Self-check: package-manifest.json does not list required file '{0}'." -f $rel) }
    }
    $pluginFiles = @($manifestFileItems | Where-Object { ([string]$_.path) -match '(^|/)[^/]*_plugin\.dll$' })
    if ($pluginFiles.Count -lt 1) { throw 'Self-check: package-manifest.json lists no *_plugin.dll files.' }

    $manifestSha = Get-Sha256Hex $manifestPath
    $manifestSize = [long](New-Object System.IO.FileInfo($manifestPath)).Length

    # reopen the zip and verify top-level directory, manifest location, file set and hashes
    $archive = [System.IO.Compression.ZipFile]::OpenRead($zipPath)
    try {
        $zipSeenNames = New-Object 'System.Collections.Generic.HashSet[string]' ([System.StringComparer]::OrdinalIgnoreCase)
        $zipFiles = New-Object 'System.Collections.Generic.Dictionary[string,object]' ([System.StringComparer]::OrdinalIgnoreCase)
        $zipOrdSet = New-Object 'System.Collections.Generic.HashSet[string]' ([System.StringComparer]::Ordinal)
        $topLevel = New-Object 'System.Collections.Generic.HashSet[string]' ([System.StringComparer]::OrdinalIgnoreCase)
        foreach ($entry in $archive.Entries) {
            $name = $entry.FullName
            if ([string]::IsNullOrEmpty($name)) { throw 'Self-check: zip contains an entry with an empty name.' }
            if ($name.Contains('\')) { throw ("Self-check: zip entry uses a backslash separator: '{0}' (entries must use '/')." -f $name) }
            if ($name.StartsWith('/') -or $name.Contains(':')) { throw ("Self-check: zip entry has an absolute/drive path: '{0}'." -f $name) }
            $isDir = $name.EndsWith('/')
            $trimmed = if ($isDir) { $name.TrimEnd('/') } else { $name }
            if ($trimmed.Length -eq 0) { throw ("Self-check: zip entry has an empty name: '{0}'." -f $name) }
            $segs = $trimmed.Split('/')
            foreach ($seg in $segs) {
                if ($seg.Length -eq 0 -or $seg -eq '.' -or $seg -eq '..') { throw ("Self-check: zip entry has an unsafe path: '{0}'." -f $name) }
                if ($seg -ieq 'vela-data') { throw ("Self-check: zip contains forbidden vela-data entry: '{0}'." -f $name) }
            }
            [void]$topLevel.Add($segs[0])
            if (-not [string]::Equals($segs[0], $stageName, [System.StringComparison]::Ordinal)) {
                throw ("Self-check: zip entry is outside the single top-level directory '{0}/': '{1}'." -f $stageName, $name)
            }
            if ($segs.Length -ge 2 -and $segs[1] -ieq 'bin') {
                throw ("Self-check: zip contains forbidden top-level bin entry: '{0}'. Top-level bin\ is protected by the updater and must not be bundled; remove it from Release and run the script again." -f $name)
            }
            if (-not $zipSeenNames.Add($name)) { throw ("Self-check: zip contains a duplicate entry: '{0}'." -f $name) }
            if ($isDir) { continue }
            $leaf = $segs[$segs.Length - 1]
            if ($leaf -ieq 'ffmpeg.exe' -or $leaf -ieq 'ffprobe.exe') { throw ("Self-check: zip contains forbidden executable: '{0}'." -f $name) }
            $prefix = $stageName + '/'
            if (-not $name.StartsWith($prefix, [System.StringComparison]::Ordinal) -or $name.Length -le $prefix.Length) {
                throw ("Self-check: zip file entry is not inside '{0}/': '{1}'." -f $stageName, $name)
            }
            $rel = $name.Substring($prefix.Length)
            $stream = $entry.Open()
            try {
                $entrySha = Get-StreamSha256Hex -Stream $stream
            }
            finally {
                $stream.Dispose()
            }
            if ($zipFiles.ContainsKey($rel)) { throw ("Self-check: zip contains duplicate file entry (case-insensitive): '{0}'." -f $rel) }
            $zipFiles.Add($rel, [pscustomobject]@{ Size = [long]$entry.Length; Sha256 = $entrySha })
            # The manifest itself is checked separately below; the payload set
            # comparison is against the files listed in the manifest.
            if ($rel -ine 'package-manifest.json') { [void]$zipOrdSet.Add($rel) }
        }
    }
    finally {
        $archive.Dispose()
    }
    if ($topLevel.Count -ne 1 -or -not $topLevel.Contains($stageName)) {
        throw ("Self-check: zip must contain exactly one top-level directory '{0}/' (found: {1})." -f $stageName, (($topLevel | Sort-Object) -join ', '))
    }
    if (-not $zipFiles.ContainsKey('package-manifest.json')) {
        throw ("Self-check: package-manifest.json is not at the package root inside the zip (expected '{0}/package-manifest.json')." -f $stageName)
    }
    $zipManifestInfo = $zipFiles['package-manifest.json']
    if ($zipManifestInfo.Size -ne $manifestSize -or -not [string]::Equals($zipManifestInfo.Sha256, $manifestSha, [System.StringComparison]::Ordinal)) {
        throw 'Self-check: package-manifest.json inside the zip differs from the generated manifest on disk.'
    }
    if ($zipFiles.Count -ne ($manifestMap.Count + 1)) {
        throw ("Self-check: zip contains {0} regular files, expected {1} (manifest lists {2} + package-manifest.json)." -f $zipFiles.Count, ($manifestMap.Count + 1), $manifestMap.Count)
    }
    if ($zipOrdSet.Count -ne $manifestOrdSet.Count) {
        throw ("Self-check: zip file set ({0}) differs from manifest file set ({1})." -f $zipOrdSet.Count, $manifestOrdSet.Count)
    }
    foreach ($rel in $zipOrdSet) {
        if (-not $manifestOrdSet.Contains($rel)) { throw ("Self-check: zip contains a file not listed in the manifest: '{0}'." -f $rel) }
    }
    foreach ($rel in $manifestOrdSet) {
        if (-not $zipOrdSet.Contains($rel)) { throw ("Self-check: manifest lists a file missing from the zip: '{0}'." -f $rel) }
    }
    foreach ($rel in $zipFiles.Keys) {
        if ($rel -ieq 'package-manifest.json') { continue }
        $zf = $zipFiles[$rel]
        $mf = $manifestMap[$rel]
        if ($zf.Size -ne $mf.Size) { throw ("Self-check: zip entry '{0}' size {1} != manifest size {2}." -f $rel, $zf.Size, $mf.Size) }
        if (-not [string]::Equals($zf.Sha256, $mf.Sha256, [System.StringComparison]::Ordinal)) { throw ("Self-check: zip entry '{0}' SHA-256 {1} != manifest SHA-256 {2}." -f $rel, $zf.Sha256, $mf.Sha256) }
    }
    Write-Info ("zip: single top-level directory '{0}/' confirmed" -f $stageName)
    Write-Info ("zip: package-manifest.json at package root; {0} payload files match manifest size/SHA-256" -f $manifestMap.Count)
    Write-Info 'zip: no vela-data, top-level bin, ffmpeg.exe or ffprobe.exe entries'

    # --- 10. SHA256SUMS.txt (optional convenience for manual verification) -------
    $latestSha = Get-Sha256Hex $latestPath
    $sumsLines = @(
        ('{0}  {1}' -f $zipSha, $zipName),
        ('{0}  latest.json' -f $latestSha)
    )
    if (-not [string]::IsNullOrWhiteSpace($AndroidApk)) {
        $sumsLines += ('{0}  {1}' -f $apkSha, $apkName)
    }
    Write-Utf8NoBom -Path $sumsPath -Text (($sumsLines -join "`n") + "`n")
    Write-Info ("SHA256SUMS.txt written ({0})" -f $sumsPath)

    # --- 11. Summary and manual publish instructions -----------------------------
    # Verify the local tag against HEAD before printing any publish command. This
    # is read-only (no network, no git push, no gh); any failure degrades to a
    # warning so packaging still succeeds before tagging / for local validation.
    $tagCheck = Get-ReleaseTagCheck -RepoRoot $repoRoot -Tag $sectionTag
    $tagCommitShort = if ($tagCheck.TagCommit.Length -ge 12) { $tagCheck.TagCommit.Substring(0, 12) } else { $tagCheck.TagCommit }
    $headCommitShort = if ($tagCheck.HeadCommit.Length -ge 12) { $tagCheck.HeadCommit.Substring(0, 12) } else { $tagCheck.HeadCommit }
    $tagKindText = 'tag'
    if ($tagCheck.TagKind -eq 'tag') { $tagKindText = 'annotated tag' }
    elseif ($tagCheck.TagKind -eq 'commit') { $tagKindText = 'lightweight tag' }

    Write-Host ''
    Write-Host ("PASS: Vela {0} (build {1}) release package is ready." -f $Version, $build) -ForegroundColor Green
    Write-Host ("  package dir  : {0}" -f $stageDir)
    Write-Host ("  zip          : {0}  ({1} bytes)" -f $zipPath, $zipSize)
    Write-Host ("  zip SHA-256  : {0}" -f $zipSha)
    if (-not [string]::IsNullOrWhiteSpace($AndroidApk)) {
        Write-Host ("  apk          : {0}  ({1} bytes)" -f $apkDest, $apkSize)
        Write-Host ("  apk SHA-256  : {0}" -f $apkSha)
    }
    Write-Host ("  installed    : {0} bytes in {1} files (+ package-manifest.json)" -f $installedSize, $manifestMap.Count)
    Write-Host ("  latest.json  : {0}  (SHA-256 {1})" -f $latestPath, $latestSha)
    Write-Host ("  SHA256SUMS   : {0}" -f $sumsPath)
    Write-Host ("  tag          : {0}" -f $sectionTag)
    if ($tagCheck.State -eq 'verified') {
        Write-Host ("  tag check    : {0} -> {1} ({2}) == HEAD {3}" -f $sectionTag, $tagCommitShort, $tagKindText, $headCommitShort)
    }
    elseif ($tagCheck.State -eq 'missing') {
        Write-Host ("  tag check    : {0} is MISSING locally (HEAD {1})" -f $sectionTag, $headCommitShort)
    }
    elseif ($tagCheck.State -eq 'mismatch') {
        Write-Host ("  tag check    : {0} points at {1}, but HEAD is {2} (MISMATCH)" -f $sectionTag, $tagCommitShort, $headCommitShort)
    }
    else {
        Write-Host ("  tag check    : NOT VERIFIED ({0})" -f $tagCheck.Detail)
    }
    Write-Host ("  Release page : {0}" -f $releaseUrl)
    Write-Host ''
    $releaseTitle = if ([string]::IsNullOrWhiteSpace($AndroidApk)) { "Vela {0} (Windows x64)" -f $Version } else { "Vela {0}" -f $Version }
    # Single-quoted format strings: the double quotes are literal, so the
    # printed command line is copy-pasteable (a backtick here would be
    # printed verbatim, not treated as an escape).
    $uploadArgs = if ([string]::IsNullOrWhiteSpace($AndroidApk)) { '"{0}" "{1}"' -f $zipPath, $latestPath } else { '"{0}" "{1}" "{2}"' -f $zipPath, $latestPath, $apkDest }
    Write-Host 'Nothing was uploaded or published by this script. Next steps are manual:'
    Write-Host ''

    if ($tagCheck.Dirty.Count -gt 0) {
        Write-Warn 'the git working tree has uncommitted changes: HEAD is not exactly the tree this package was built from.'
        Write-Info 'This is informational only (packaging still succeeds). For a reproducible release, commit/stash the changes, rebuild, then tag that clean commit.'
        foreach ($dirtyLine in @($tagCheck.Dirty | Select-Object -First 10)) {
            Write-Info ("  " + $dirtyLine)
        }
        if ($tagCheck.Dirty.Count -gt 10) {
            Write-Info ("  ... and {0} more uncommitted path(s)" -f ($tagCheck.Dirty.Count - 10))
        }
        Write-Host ''
    }

    if ($tagCheck.State -eq 'verified') {
        Write-Info ("tag check: local tag {0} exists ({1}) and points at HEAD {2}." -f $sectionTag, $tagKindText, $headCommitShort)
        Write-Info 'tag check: origin was not contacted; step 1 pushes the tag and --verify-tag makes gh abort if the remote tag is missing.'
        Write-Host ''
        Write-Host '  # 1) Push the tag (it must point at the release commit; do not move it afterwards):'
        Write-Host ("  git push origin {0}" -f $sectionTag)
        Write-Host ''
        Write-Host '  # 2) If gh is available: create a DRAFT release, upload BOTH assets, verify, then publish:'
        Write-Host ("  gh release create {0} --verify-tag --draft --title `"{1}`" --notes-file `"{2}`"" -f $sectionTag, $releaseTitle, $notesFull)
        Write-Host ("  gh release upload {0} {1}" -f $sectionTag, $uploadArgs)
        Write-Host ("  gh release edit {0} --draft=false   # only after all assets are uploaded and checked" -f $sectionTag)
        Write-Host ''
        Write-Host '  # 3) If gh is not installed (this machine has no gh), use the GitHub Web UI instead:'
        Write-Host ("     - Open {0}/releases/new and choose the EXISTING tag {1} (already pushed in step 1); do not let GitHub create a new tag." -f $script:RepoUrl, $sectionTag)
        Write-Host ("     - Title: {0}; body: copy of {1}" -f $releaseTitle, $notesFull)
        $webUploadList = if ([string]::IsNullOrWhiteSpace($AndroidApk)) { '{0} and {1}' -f $zipPath, $latestPath } else { '{0}, {1} and {2}' -f $zipPath, $latestPath, $apkDest }
        Write-Host ("     - Upload assets: $webUploadList (same release; upload all before publishing).")
        Write-Host '     - Check asset names/sizes/digests and smoke-test the build, then publish the draft.'
        Write-Host ("     - Clients poll {0}/releases/latest/download/latest.json; it only moves when the release is published." -f $script:RepoUrl)
    }
    elseif ($tagCheck.State -eq 'missing') {
        Write-Warn ("local tag {0} is MISSING, so the ready-to-run publish commands were NOT printed." -f $sectionTag)
        Write-Warn 'Do NOT let gh or the GitHub Web UI create the tag from the default branch: it could point at the wrong (old) commit.'
        Write-Host ''
        Write-Host ("  Current HEAD is {0}. Safe steps, in order:" -f $tagCheck.HeadCommit)
        Write-Host '  1) Confirm HEAD is the release commit you built this package from, and that the working tree is clean:'
        Write-Host '     git rev-parse HEAD'
        Write-Host '  2) Create the tag on that commit, verify its target, then push it explicitly:'
        Write-Host ("     git tag -a {0} -m `"{0}`"   # tags HEAD; only after step 1 confirms it" -f $sectionTag)
        Write-Host ("     git rev-parse `"{0}^{{commit}}`"   # must print {1}, same as HEAD" -f $sectionTag, $tagCheck.HeadCommit)
        Write-Host ("     git push origin {0}" -f $sectionTag)
        Write-Host '  3) Only after the tag exists on origin at the release commit, publish with --verify-tag:'
        Write-Host ("     gh release create {0} --verify-tag --draft --title `"{1}`" --notes-file `"{2}`"" -f $sectionTag, $releaseTitle, $notesFull)
        Write-Host ("     gh release upload {0} {1}" -f $sectionTag, $uploadArgs)
        Write-Host ("     gh release edit {0} --draft=false" -f $sectionTag)
        Write-Host ("     Or use the GitHub Web UI against the EXISTING tag {0} (after it is pushed); never let GitHub create a new tag." -f $sectionTag)
    }
    elseif ($tagCheck.State -eq 'mismatch') {
        Write-Warn ("local tag {0} points at commit {1}, but HEAD is {2}; the tag does NOT identify the commit this package was built from." -f $sectionTag, $tagCheck.TagCommit, $tagCheck.HeadCommit)
        Write-Warn 'Ready-to-run publish commands were NOT printed. Do not push or move an existing tag blindly, and do NOT let gh/GitHub create the tag from the default branch.'
        Write-Host ''
        Write-Host '  Safe steps:'
        Write-Host '  1) Decide which commit is the intended release commit and compare it with the tag target:'
        Write-Host '     git rev-parse HEAD'
        Write-Host ("     git rev-parse `"{0}^{{commit}}`"" -f $sectionTag)
        Write-Host '  2) If the tag is local-only and wrong, delete it, recreate it on the intended release commit, verify its target, then push:'
        Write-Host ("     git tag -d {0}" -f $sectionTag)
        Write-Host ("     git tag -a {0} -m `"{0}`" <release-commit>" -f $sectionTag)
        Write-Host ("     git rev-parse `"{0}^{{commit}}`"   # must print <release-commit>" -f $sectionTag)
        Write-Host ("     git push origin {0}   # only after the recreated tag points at <release-commit>" -f $sectionTag)
        Write-Host '  3) If the tag was already pushed, do NOT force-move it: either rebuild from the tagged commit and publish that, or bump the version and tag the new commit.'
        Write-Host ("  4) Publish only after the tag is on origin at the release commit: 'gh release create {0} --verify-tag ...' or the GitHub Web UI against the EXISTING tag; never let gh/GitHub create the tag." -f $sectionTag)
    }
    else {
        Write-Warn ("local tag {0} could not be verified ({1}), so the ready-to-run publish commands were NOT printed." -f $sectionTag, $tagCheck.Detail)
        Write-Warn 'Do NOT let gh or the GitHub Web UI create the tag from the default branch: it could point at the wrong (old) commit.'
        Write-Host ''
        Write-Host '  Safe steps, in order (run from the repository root):'
        Write-Host '  1) Confirm HEAD is the release commit you built this package from, and that the working tree is clean:'
        Write-Host '     git rev-parse HEAD'
        Write-Host '  2) Create the tag on that commit, verify its target, then push it explicitly:'
        Write-Host ("     git tag -a {0} -m `"{0}`"   # tags HEAD; only after step 1 confirms it" -f $sectionTag)
        Write-Host ("     git rev-parse `"{0}^{{commit}}`"   # must print the same commit as HEAD" -f $sectionTag)
        Write-Host ("     git push origin {0}" -f $sectionTag)
        Write-Host ("  3) Only after the tag exists on origin at the release commit, publish with --verify-tag or the GitHub Web UI against the EXISTING tag {0}:" -f $sectionTag)
        Write-Host ("     gh release create {0} --verify-tag --draft --title `"{1}`" --notes-file `"{2}`"" -f $sectionTag, $releaseTitle, $notesFull)
        Write-Host ("     gh release upload {0} {1}" -f $sectionTag, $uploadArgs)
        Write-Host ("     gh release edit {0} --draft=false" -f $sectionTag)
    }
    Write-Host ''
    Write-Host '  Never overwrite already-published assets. latest.json and the zip must belong to the same release.'
    Write-Host ''
}
catch {
    if ($script:OutputsTouched) {
        $cleanup = @($script:StageDir, $script:ZipPath, $script:LatestPath, $script:SumsPath)
        foreach ($target in $cleanup) {
            if ($null -eq $target) { continue }
            if (Test-Path -LiteralPath $target) {
                try {
                    Remove-Item -LiteralPath $target -Recurse -Force -ErrorAction Stop
                }
                catch {
                    [Console]::Error.WriteLine(("WARN: could not clean up {0}: {1}" -f $target, $_.Exception.Message))
                }
            }
        }
        [Console]::Error.WriteLine(("NOTE: partial outputs of this failed run were removed from '{0}' so no half-built release is left behind." -f $script:OutDirFull))
    }
    [Console]::Error.WriteLine(("ERROR: " + $_.Exception.Message))
    exit 1
}

exit 0
