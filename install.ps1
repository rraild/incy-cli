# Per-user Windows installation. Run from a checkout with Go on PATH.
$ErrorActionPreference = 'Stop'
$dir = Join-Path $env:LOCALAPPDATA 'Programs\incy-cli'
$exe = Join-Path $dir 'incy-cli.exe'
Push-Location $PSScriptRoot
try {
    & go build -trimpath -o incy.exe .
    if ($LASTEXITCODE -ne 0) { throw 'Go build failed' }
    New-Item -ItemType Directory -Force -Path $dir | Out-Null
    Copy-Item -LiteralPath .\incy.exe -Destination $exe -Force
} finally {
    Pop-Location
}

# Preserve unexpanded references such as %USERPROFILE% and the registry value type.
$key = [Microsoft.Win32.Registry]::CurrentUser.OpenSubKey('Environment', $true)
try {
    $old = $key.GetValue('Path', '', [Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames)
    if (([Environment]::ExpandEnvironmentVariables($old) -split ';') -notcontains $dir) {
        $kind = [Microsoft.Win32.RegistryValueKind]::ExpandString
        if ($key.GetValueNames() -contains 'Path') { $kind = $key.GetValueKind('Path') }
        $key.SetValue('Path', ($old.TrimEnd(';') + ';' + $dir).TrimStart(';'), $kind)
    }
} finally {
    $key.Close()
}
if (($env:Path -split ';') -notcontains $dir) { $env:Path += ";$dir" }
if (-not ('Incy.EnvironmentChange' -as [type])) {
    Add-Type -Namespace Incy -Name EnvironmentChange -MemberDefinition @'
[System.Runtime.InteropServices.DllImport("user32.dll", CharSet=System.Runtime.InteropServices.CharSet.Unicode)]
public static extern System.IntPtr SendMessageTimeout(System.IntPtr hwnd, uint msg, System.IntPtr wparam, string lparam, uint flags, uint timeout, out System.IntPtr result);
'@
}
$result = [IntPtr]::Zero
[void][Incy.EnvironmentChange]::SendMessageTimeout([IntPtr]0xffff, 0x1a, [IntPtr]::Zero, 'Environment', 2, 1000, [ref]$result)
Write-Host "Installed $exe. Open a new terminal and run incy-cli."
