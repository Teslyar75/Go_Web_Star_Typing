# Запуск на компьютере. Приложения перечислены в launch.json рядом (образец - launch.example.json).
#   launch.ps1 -App web    открыть приложение на выбранном сервере, сервер поднимется сам
#   launch.ps1 -Choose     окно выбора: новый сервер (Go) или прежний (Python)
#   launch.ps1 -Stop       остановить новый сервер
param([string]$App = "web", [switch]$Choose, [switch]$Stop)
$ErrorActionPreference = "Stop"
$Exe = Join-Path $PSScriptRoot "startyping.exe"
$ChoiceFile = Join-Path $PSScriptRoot "server-choice.txt"

function Show([string]$Text) {
    Add-Type -AssemblyName System.Windows.Forms
    [void][System.Windows.Forms.MessageBox]::Show($Text, "Star Typing")
}

function Get-Choice {
    if ((Test-Path $ChoiceFile) -and (Get-Content $ChoiceFile -TotalCount 1) -eq "old") { return "old" }
    return "new"
}

function Get-Server { @(Get-Process startyping -ErrorAction SilentlyContinue | Where-Object { $_.Path -eq $Exe }) }

function Stop-Server {
    foreach ($p in Get-Server) { Stop-Process -Id $p.Id -Force; [void]$p.WaitForExit(5000) }   # процессы Python закроются вместе с ним
}

if ($Stop) { Stop-Server; exit }

if ($Choose) {
    Add-Type -AssemblyName System.Windows.Forms, System.Drawing
    $now = Get-Choice
    $form = New-Object System.Windows.Forms.Form -Property @{ Text = "Star Typing - выбор сервера"; Font = "Segoe UI, 11"
        ClientSize = "470,270"; StartPosition = "CenterScreen"; FormBorderStyle = "FixedDialog"; MaximizeBox = $false; MinimizeBox = $false }
    $new = New-Object System.Windows.Forms.RadioButton -Property @{ Text = "Новый сервер (Go)"; Location = "24,20"; Size = "420,28"; Checked = ($now -eq "new") }
    $newHint = New-Object System.Windows.Forms.Label -Property @{ Text = "Один на все приложения, открывается быстрее, сам делает копии базы"; Location = "44,48"; Size = "410,44"; ForeColor = "DimGray" }
    $old = New-Object System.Windows.Forms.RadioButton -Property @{ Text = "Прежний сервер (Python)"; Location = "24,100"; Size = "420,28"; Checked = ($now -eq "old") }
    $oldHint = New-Object System.Windows.Forms.Label -Property @{ Text = "Как было раньше: свои окна у каждого приложения"; Location = "44,128"; Size = "410,24"; ForeColor = "DimGray" }
    $note = New-Object System.Windows.Forms.Label -Property @{ Text = "База и прогресс общие. Выбор действует при следующем запуске приложения."; Location = "24,166"; Size = "430,44" }
    $ok = New-Object System.Windows.Forms.Button -Property @{ Text = "Сохранить"; Location = "214,218"; Size = "115,36"; DialogResult = "OK" }
    $no = New-Object System.Windows.Forms.Button -Property @{ Text = "Отмена"; Location = "337,218"; Size = "115,36"; DialogResult = "Cancel" }
    $form.Controls.AddRange(@($new, $newHint, $old, $oldHint, $note, $ok, $no))
    $form.AcceptButton = $ok; $form.CancelButton = $no; $form.TopMost = $true
    if ($form.ShowDialog() -eq "OK") {
        $pick = if ($old.Checked) { "old" } else { "new" }
        Set-Content $ChoiceFile $pick -Encoding ASCII
        if ($pick -eq "old") { Stop-Server }   # иначе он держал бы порты прежнего
    }
    exit
}

$item = (Get-Content (Join-Path $PSScriptRoot "launch.json") -Raw -Encoding UTF8 | ConvertFrom-Json).$App
if (-not $item) { Show "В launch.json нет приложения '$App'."; exit 1 }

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

if ((Get-Choice) -eq "old") {
    Stop-Server
    if ($item.oldPort) { Close-OldServer $item.oldPort }   # мобильные делят порт: прежнюю закрываем
    if ($item.program) { Start-Process $item.program -ArgumentList "`"$($item.arg)`"" -WorkingDirectory (Split-Path $item.arg) }
    else { Start-Process powershell -ArgumentList "-NoProfile -ExecutionPolicy Bypass -File `"$($item.old)`"" }
    exit
}

$conf = @{}
foreach ($line in Get-Content (Join-Path $PSScriptRoot "startyping.env") -Encoding UTF8) {
    if ($line -match '^\s*([A-Z_]+)\s*=\s*(.*?)\s*$') { $conf[$Matches[1]] = $Matches[2] }
}
$listen = @("127.0.0.1:8090")
if ($conf.LISTEN) { $listen = @($conf.LISTEN -split "\s*,\s*") }
$Web = $conf.WEB_DIR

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

if ($item.program) { Start-Process $item.program -ArgumentList "`"$($item.arg)`"" -WorkingDirectory (Split-Path $item.arg) }

if (-not (Get-Server)) {
    $ports = @($listen | ForEach-Object { [int]($_ -split ":")[-1] })
    if ($conf.APPS) { $ports += @($conf.APPS -split ";" | ForEach-Object { [int](($_ -split "=")[0] -split ":")[-1] }) }
    foreach ($p in $ports) { Close-OldServer $p }
    Start-Helpers
    Start-Process $Exe -WorkingDirectory $PSScriptRoot -WindowStyle Minimized
}
if ($item.program) { exit }

$Url = $item.url
for ($i = 0; $i -lt 180; $i++) {
    try { [void](Invoke-WebRequest -UseBasicParsing $Url -TimeoutSec 2); Start-Process $Url; exit } catch { Start-Sleep 1 }
    if ($i -gt 5 -and -not (Get-Server)) { break }
}
Show "Сервер не запустился. Запустите startyping.exe из папки $PSScriptRoot - причина будет в окне. Пока можно выбрать прежний сервер."
