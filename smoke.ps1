<#
.SYNOPSIS
  incy-cli E2E smoke test.
.DESCRIPTION
  Прогоняет весь цикл: doctor → ls → on → туннель (IP) → ping →
  status --ip → off → direct ping. GUI может быть подключён или нет —
  скрипт подстраивается (порты читает из daemon.json).
  Запуск из корня репы:  .\smoke.ps1
#>
param([string]$Incy = ".\incy.exe")

$ErrorActionPreference = "Continue"
$script:pass = 0
$script:fail = 0

function Ok($name, $detail = "") {
    $script:pass++
    Write-Host ("  PASS  " + $name) -ForegroundColor Green
    if ($detail) { Write-Host ("        " + $detail) -ForegroundColor DarkGray }
}
function Bad($name, $detail = "") {
    $script:fail++
    Write-Host ("  FAIL  " + $name) -ForegroundColor Red
    if ($detail) { Write-Host ("        " + $detail) -ForegroundColor DarkGray }
}
function Test-Port([int]$port) {
    $c = New-Object Net.Sockets.TcpClient
    try {
        $iar = $c.BeginConnect("127.0.0.1", $port, $null, $null)
        return $iar.AsyncWaitHandle.WaitOne(1500) -and $c.Connected
    } catch { return $false }
    finally { $c.Close() }
}
function Get-Ms([string]$text) {
    $m = [regex]::Match($text, "(\d+)\s*ms")
    if ($m.Success) { return [int]$m.Groups[1].Value }
    return -1
}

# --- 0. binary -----------------------------------------------------------
Write-Host "`n== 0. binary ==" -ForegroundColor Cyan
if (-not (Test-Path $Incy)) {
    Write-Host "  incy.exe не найден, собираю..."
    & go build -o incy.exe .
    if ($LASTEXITCODE -ne 0) { Write-Host "  build failed" -ForegroundColor Red; exit 1 }
}
Ok "binary" $Incy

# --- 1. doctor -------------------------------------------------------------
Write-Host "`n== 1. doctor ==" -ForegroundColor Cyan
$doc = & $Incy doctor 2>&1 | Out-String
foreach ($check in @(
    @{ n = "db";      re = "db:\s+ok" },
    @{ n = "prefs";   re = "prefs:\s+ok" },
    @{ n = "core";    re = "core lib:\s+ok" },
    @{ n = "version"; re = "version:\s+\S+" }
)) {
    if ($doc -match $check.re) { Ok "doctor: $($check.n)" } else { Bad "doctor: $($check.n)" }
}

# --- 2. ls ------------------------------------------------------------------
Write-Host "`n== 2. ls ==" -ForegroundColor Cyan
$ls = & $Incy ls 2>&1 | Out-String
$rows = @($ls -split "`n" | Where-Object { $_ -match "^\s*\d+\s" }).Count
if ($rows -gt 0) { Ok "ls: servers" "$rows servers" } else { Bad "ls: servers" }
if ($ls -match "selected") { Ok "ls: selected mark" } else { Bad "ls: selected mark" }

# --- 3. on -------------------------------------------------------------------
Write-Host "`n== 3. on (daemon) ==" -ForegroundColor Cyan
$stateFile = "$env:LOCALAPPDATA\incy-cli\daemon.json"
$service = Get-Service -Name IncyCliTunnel -ErrorAction SilentlyContinue
if ($service -and $service.Status -ne "Stopped") { throw "CLI service is active. Disconnect manually before smoke tests." }
if (Test-Path $stateFile) {
    throw "CLI daemon already present. Stop it manually before running smoke tests."
}
& $Incy on --proxy 2>&1 | Out-Null
if ($LASTEXITCODE -ne 0) { throw "Proxy launch failed" }
Start-Sleep -Milliseconds 800
$st = $null
if (Test-Path $stateFile) { $st = Get-Content $stateFile -Raw | ConvertFrom-Json }
$alive = $st -and (Get-Process -Id $st.pid -ErrorAction SilentlyContinue)
if ($alive) { Ok "on: daemon alive" "pid $($st.pid)  socks=$($st.socksPort) http=$($st.httpPort)" }
else { Bad "on: daemon alive" }
if (-not $alive) { Write-Host "  дальше без демона — пропуск"; }

if ($alive) {
    $http = $st.httpPort

    # --- 4. tunnel IP --------------------------------------------------------
    Write-Host "`n== 4. tunnel IP ==" -ForegroundColor Cyan
    foreach ($proxy in @("http://127.0.0.1:$http", "socks5h://127.0.0.1:$($st.socksPort)")) {
        $tunJson = & curl.exe -q -fsS --noproxy localhost -m 20 -x $proxy "https://httpbin.org/ip"
        $tun = ""
        try { $tun = ($tunJson | ConvertFrom-Json).origin } catch {}
        if ($LASTEXITCODE -eq 0 -and $tun -and [Net.IPAddress]::TryParse($tun, [ref]$null)) {
            Ok "tunnel: $proxy"
        } else {
            Bad "tunnel: $proxy"
        }
    }

    # --- 5. ping через туннель -----------------------------------------------
    Write-Host "`n== 5. ping (через демон) ==" -ForegroundColor Cyan
    $p1 = & $Incy ping 2>&1 | Out-String
    $ms1 = Get-Ms $p1
    if ($ms1 -gt 0 -and $ms1 -lt 10000) { Ok "ping: реальная задержка" "$ms1 ms" }
    else { Bad "ping: реальная задержка" ($p1 -split "`n" | Select-Object -Last 1) }

    # --- 6. status --ip --------------------------------------------------------
    Write-Host "`n== 6. status --ip ==" -ForegroundColor Cyan
    $s = & $Incy status --ip 2>&1 | Out-String
    if ($s -match "public IP:\s+(\S+)" -and [Net.IPAddress]::TryParse($Matches[1], [ref]$null)) { Ok "status: public IP" }
    else { Bad "status: public IP" }

    # --- 7. off ----------------------------------------------------------------
    Write-Host "`n== 7. off ==" -ForegroundColor Cyan
    if ((Get-Content $stateFile -Raw | ConvertFrom-Json).launch -ne $st.launch) { throw "Daemon changed" }
    & $Incy off 2>&1 | Out-Null
    Start-Sleep -Milliseconds 800
    if (-not (Test-Path $stateFile)) { Ok "off: state удалён" }
    else { Bad "off: state удалён" }
}

# --- 8. direct ping (без демона) --------------------------------------------
Write-Host "`n== 8. ping (direct, probe ядра) ==" -ForegroundColor Cyan
$p2 = & $Incy ping 2>&1 | Out-String
$ms2 = Get-Ms $p2
if ($ms2 -gt 0 -and $ms2 -lt 10000) { Ok "direct ping: реальная задержка" "$ms2 ms" }
else { Bad "direct ping: реальная задержка" ($p2 -split "`n" | Select-Object -Last 1) }

# --- 9. GUI жив? --------------------------------------------------------------
Write-Host "`n== 9. GUI ==" -ForegroundColor Cyan
if ((Test-Port 10808) -or (Test-Port 10809)) {
    Ok "GUI: прокси слушают" "10808/10809"
} else {
    Write-Host "  (инфо) GUI-туннель не подключён — 10808/10809 молчат, это ок"
}

# --- итог ---------------------------------------------------------------------
Write-Host ""
Write-Host ("== {0} passed, {1} failed ==" -f $script:pass, $script:fail) -ForegroundColor $(if ($script:fail -eq 0) { "Green" } else { "Red" })
if ($script:fail -gt 0) { exit 1 }
