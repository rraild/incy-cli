# Run in PowerShell 7 from a clean checkout. Only named executables and
# their checksums are published. Never include a local INCY data directory.
param(
    [Parameter(Mandatory)]
    [ValidatePattern('^v[0-9]+\.[0-9]+\.[0-9]+$')]
    [string]$Version
)
$ErrorActionPreference = 'Stop'
if (-not $IsWindows) { throw 'Build and test on Windows x64.' }
$PSNativeCommandUseErrorActionPreference = $true
$saved = @($env:CGO_ENABLED, $env:GOOS, $env:GOARCH)
Push-Location (Split-Path -Parent $PSScriptRoot)
try {
    $env:CGO_ENABLED = '0'
    $env:GOOS = 'windows'
    $env:GOARCH = 'amd64'
    go mod verify
    go test -mod=readonly ./...
    go vet -mod=readonly ./...
    New-Item -ItemType Directory -Force -Path dist | Out-Null
    $sums = foreach ($target in 'windows-amd64', 'linux-amd64', 'linux-arm64', 'darwin-arm64') {
        $env:GOOS, $env:GOARCH = $target.Split('-')
        $name = if ($env:GOOS -eq 'windows') { 'incy-cli.exe' } else { "incy-cli-$target" }
        $exe = Join-Path (Get-Location) "dist\$name"
        go build -mod=readonly -trimpath -buildvcs=false -ldflags "-s -w -X incy-cli/internal/cli.Version=$Version" -o $exe .
        if ($LASTEXITCODE -ne 0) { throw "Build failed: $target" }
        if ($env:GOOS -eq 'windows' -and (& $exe --version) -ne "incy-cli $Version") { throw 'Unexpected binary version.' }
        $hash = (Get-FileHash -LiteralPath $exe -Algorithm SHA256).Hash.ToLowerInvariant()
        "$hash  $name`n"
    }
    [IO.File]::WriteAllText((Join-Path (Get-Location) 'dist\SHA256SUMS.txt'), ($sums -join ''), [Text.Encoding]::ASCII)
} finally {
    $env:CGO_ENABLED, $env:GOOS, $env:GOARCH = $saved
    Pop-Location
}
