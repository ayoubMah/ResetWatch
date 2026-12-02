[CmdletBinding()]
param(
    [ValidatePattern('^\d+\.\d+\.\d+$')]
    [string]$Version = '0.1.0'
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$release = Join-Path $root "dist/v$Version"
$staging = Join-Path $release ".build-$PID"
$targets = @(
    @{ OS = 'windows'; Arch = 'amd64' },
    @{ OS = 'windows'; Arch = 'arm64' },
    @{ OS = 'linux'; Arch = 'amd64' },
    @{ OS = 'linux'; Arch = 'arm64' },
    @{ OS = 'darwin'; Arch = 'amd64' },
    @{ OS = 'darwin'; Arch = 'arm64' }
)

$oldOS, $oldArch, $oldCGO = $env:GOOS, $env:GOARCH, $env:CGO_ENABLED
$hashes = @()
New-Item -ItemType Directory -Force -Path $staging | Out-Null
Push-Location $root
try {
    $env:CGO_ENABLED = '0'
    foreach ($target in $targets) {
        $env:GOOS, $env:GOARCH = $target.OS, $target.Arch
        $program = if ($target.OS -eq 'windows') { 'resetwatch.exe' } else { 'resetwatch' }
        $binary = Join-Path $staging $program
        $filename = 'resetwatch_v{0}_{1}_{2}.zip' -f $Version, $target.OS, $target.Arch
        $archive = Join-Path $release $filename

        go build -trimpath -ldflags "-s -w -X main.version=$Version" -o $binary ./cmd/resetwatch
        if ($LASTEXITCODE -ne 0) {
            throw "Build failed for $($target.OS)/$($target.Arch)."
        }
        Compress-Archive -LiteralPath $binary, (Join-Path $root 'LICENSE') -DestinationPath $archive -Force
        $hash = (Get-FileHash -LiteralPath $archive -Algorithm SHA256).Hash.ToLowerInvariant()
        $hashes += "$hash  $filename"
        Remove-Item -LiteralPath $binary
        Write-Output $filename
    }
    $newline = [char]10
    [IO.File]::WriteAllText((Join-Path $release 'SHA256SUMS'), ($hashes -join $newline) + $newline, [Text.Encoding]::ASCII)
    Write-Output "Release files and SHA256SUMS are in $release"
} finally {
    Pop-Location
    $env:GOOS, $env:GOARCH, $env:CGO_ENABLED = $oldOS, $oldArch, $oldCGO
    foreach ($name in @('resetwatch', 'resetwatch.exe')) {
        $binary = Join-Path $staging $name
        if (Test-Path -LiteralPath $binary -PathType Leaf) {
            Remove-Item -LiteralPath $binary
        }
    }
    if (!(Get-ChildItem -LiteralPath $staging -Force)) {
        Remove-Item -LiteralPath $staging
    }
}
