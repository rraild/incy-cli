# Run in PowerShell 7 from a clean checkout. Only the executable and
# checksum are published. Never include a local INCY data directory.
param(
    [Parameter(Mandatory)]
    [ValidatePattern('^v[0-9]+\.[0-9]+\.[0-9]+$')]
    [string]$Version
)
$ErrorActionPreference = 'Stop'
if (-not $IsWindows) { throw 'Build and test on Windows x64.' }
$PSNativeCommandUseErrorActionPreference = $true
$env:CGO_ENABLED = '0'
$env:GOOS = 'windows'
$env:GOARCH = 'amd64'
Push-Location (Split-Path -Parent $PSScriptRoot)
try {
    go mod verify
    go test -mod=readonly ./...
    go vet -mod=readonly ./...
    New-Item -ItemType Directory -Force -Path dist | Out-Null
    $exe = Join-Path (Get-Location) 'dist\incy-cli.exe'
    go build -mod=readonly -trimpath -buildvcs=false -ldflags "-s -w -X incy-cli/internal/cli.Version=$Version" -o $exe .
    if ((& $exe --version) -ne "incy-cli $Version") { throw 'Unexpected binary version.' }
    $hash = (Get-FileHash -LiteralPath $exe -Algorithm SHA256).Hash.ToLowerInvariant()
    [IO.File]::WriteAllText((Join-Path (Get-Location) 'dist\SHA256SUMS.txt'), "$hash  incy-cli.exe`n", [Text.Encoding]::ASCII)
} finally {
    Pop-Location
}
