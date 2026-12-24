# Запуск на компьютере: поднимает сервер, если он ещё не работает, и открывает приложение.
#   launch.ps1                       сайт
#   launch.ps1 -Url http://…         мобильное приложение из APPS
#   launch.ps1 -Program a.exe -Arg f программа для компьютера; сервер догоняет сам
#   launch.ps1 -Stop                 остановить сервер
param([string]$Url, [string]$Program, [string]$Arg, [switch]$Stop)
$ErrorActionPreference = "Stop"
$Exe = Join-Path $PSScriptRoot "startyping.exe"

function Show([string]$Text) {
    Add-Type -AssemblyName System.Windows.Forms
    [void][System.Windows.Forms.MessageBox]::Show($Text, "Star Typing")
}

$conf = @{}
foreach ($line in Get-Content (Join-Path $PSScriptRoot "startyping.env") -Encoding UTF8) {
    if ($line -match '^\s*([A-Z_]+)\s*=\s*(.*?)\s*$') { $conf[$Matches[1]] = $Matches[2] }
}
$listen = @("127.0.0.1:8090")
if ($conf.LISTEN) { $listen = @($conf.LISTEN -split "\s*,\s*") }
$Web = $conf.WEB_DIR

function Get-Server { @(Get-Process startyping -ErrorAction SilentlyContinue | Where-Object { $_.Path -eq $Exe }) }

if ($Stop) {
    foreach ($p in Get-Server) { Stop-Process -Id $p.Id -Force }   # процессы Python закрываются вместе с ним
    exit
}

# Прежний запуск этого же сайта держит те же порты и ту же базу: закрываем только его.
function Close-OldServer([int]$Port) {
    foreach ($c in @(Get-NetTCPConnection -LocalPort $Port -State Listen -ErrorAction SilentlyContinue)) {
        $p = Get-CimInstance Win32_Process -Filter "ProcessId=$($c.OwningProcess)"
        if ($p.CommandLine -match 'uvicorn.*app\.main:app|vite|expo') {
            & taskkill.exe /PID $p.ProcessId /T /F | Out-Null
        } elseif ($p) {
            Show "Порт $Port занят программой $($p.Name). Закройте её и запустите ярлык снова."
            exit 1
        }
    }
}

# Помощники Ориона: шлюз моделей и мост OpenCode. Нет их — Орион отвечает подсказками.
function Start-Helpers {
    $llm = Join-Path $env:LOCALAPPDATA "Programs\freellmapi-desktop\FreeLLMAPI.exe"
    if ((Test-Path $llm) -and -not (Get-NetTCPConnection -LocalPort 31415 -State Listen -ErrorAction SilentlyContinue)) {
        Start-Process $llm
    }
    $state = Join-Path $Web ".runtime\opencode_bridge.json"
    $port = 0
    if (Test-Path $state) { try { $port = [int](Get-Content $state -Raw | ConvertFrom-Json).port } catch { $port = 0 } }
    $python = Join-Path $Web "backend\.venv\Scripts\python.exe"
    $alive = $port -gt 0 -and (Get-NetTCPConnection -LocalPort $port -State Listen -ErrorAction SilentlyContinue)
    if (-not $alive -and (Test-Path $python) -and (Test-Path (Join-Path $Web "tools\opencode_bridge.py"))) {
        New-Item -ItemType Directory -Force (Join-Path $Web ".runtime") | Out-Null
        Start-Process $python -ArgumentList "tools\opencode_bridge.py" -WorkingDirectory $Web -WindowStyle Hidden
    }
}

if ($Program) { Start-Process $Program -ArgumentList "`"$Arg`"" -WorkingDirectory (Split-Path $Arg) }

if (-not (Get-Server)) {
    $ports = @($listen | ForEach-Object { [int]($_ -split ":")[-1] })
    if ($conf.APPS) { $ports += @($conf.APPS -split ";" | ForEach-Object { [int](($_ -split "=")[0] -split ":")[-1] }) }
    foreach ($p in $ports) { Close-OldServer $p }
    Start-Helpers
    Start-Process $Exe -WorkingDirectory $PSScriptRoot -WindowStyle Minimized
}
if ($Program) { exit }

if (-not $Url) { $Url = "http://$($listen[-1])/" }
for ($i = 0; $i -lt 180; $i++) {
    try { [void](Invoke-WebRequest -UseBasicParsing $Url -TimeoutSec 2); Start-Process $Url; exit } catch { Start-Sleep 1 }
    if ($i -gt 5 -and -not (Get-Server)) { break }
}
Show "Сервер не запустился. Запустите startyping.exe из папки $PSScriptRoot - причина будет в окне."
