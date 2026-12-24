# Запуск на компьютере. Приложения перечислены в launch.json рядом (образец - launch.example.json).
#   launch.ps1 -App web    открыть приложение на выбранном сервере, сервер поднимется сам
#   launch.ps1 -Menu       окно: выбор сервера (новый на Go или прежний на Python) и кнопки приложений
#   launch.ps1 -Stop       остановить новый сервер
param([string]$App = "web", [Alias("Choose")][switch]$Menu, [switch]$Stop)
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

$conf = @{}
foreach ($line in Get-Content (Join-Path $PSScriptRoot "startyping.env") -Encoding UTF8) {
    if ($line -match '^\s*([A-Z_]+)\s*=\s*(.*?)\s*$') { $conf[$Matches[1]] = $Matches[2] }
}
$listen = @("127.0.0.1:8090")
if ($conf.LISTEN) { $listen = @($conf.LISTEN -split "\s*,\s*") }
$Web = $conf.WEB_DIR
$ports = @($listen | ForEach-Object { [int]($_ -split ":")[-1] })
if ($conf.APPS) { $ports += @($conf.APPS -split ";" | ForEach-Object { [int](($_ -split "=")[0] -split ":")[-1] }) }

# Прежний запуск этого же сайта держит те же порты и ту же базу: закрываем только его.
function Close-OldServer([int]$Port, [switch]$Quiet) {
    foreach ($c in @(Get-NetTCPConnection -LocalPort $Port -State Listen -ErrorAction SilentlyContinue)) {
        $p = Get-CimInstance Win32_Process -Filter "ProcessId=$($c.OwningProcess)"
        if ($p.CommandLine -match 'uvicorn.*app\.main:app|vite|expo') {
            & taskkill.exe /PID $p.ProcessId /T /F | Out-Null
        } elseif ($p -and -not $Quiet) {
            Show "Порт $Port занят программой $($p.Name). Закройте её и запустите ярлык снова."
            exit 1
        }
    }
}

$Apps = Get-Content (Join-Path $PSScriptRoot "launch.json") -Raw -Encoding UTF8 | ConvertFrom-Json

if ($Menu) {
    Add-Type -Namespace Native -Name Dpi -MemberDefinition '[DllImport("user32.dll")] public static extern bool SetProcessDPIAware();'
    [void][Native.Dpi]::SetProcessDPIAware()
    Add-Type -AssemblyName System.Windows.Forms, System.Drawing
    [System.Windows.Forms.Application]::EnableVisualStyles()
    $self = $PSCommandPath
    $dark = [System.Drawing.Color]::FromArgb(8, 14, 26); $panel = [System.Drawing.Color]::FromArgb(18, 34, 54)
    $cyan = [System.Drawing.Color]::FromArgb(0, 229, 255); $soft = [System.Drawing.Color]::FromArgb(160, 180, 200)
    $names = @($Apps.PSObject.Properties | ForEach-Object { $_.Name })
    $bottom = 178 + 66 * $names.Count

    $form = New-Object System.Windows.Forms.Form
    $form.SuspendLayout()
    $form.AutoScaleDimensions = New-Object System.Drawing.SizeF 96, 96
    $form.AutoScaleMode = "Dpi"
    $form.Text = "Star Typing - запуск"; $form.Font = New-Object System.Drawing.Font "Segoe UI", 10.5
    $form.ClientSize = New-Object System.Drawing.Size 460, ($bottom + 60)
    $form.StartPosition = "CenterScreen"; $form.FormBorderStyle = "FixedSingle"; $form.MaximizeBox = $false
    $form.BackColor = $dark; $form.ForeColor = "White"
    if ($conf.STAMINA_DIR) {
        $ico = Join-Path $conf.STAMINA_DIR "stamina\assets\star_typing.ico"
        if (Test-Path $ico) { $form.Icon = New-Object System.Drawing.Icon $ico }
    }
    function Add-Text([string]$Text, [int]$Y, $Color, [float]$Size = 10.5) {
        $l = New-Object System.Windows.Forms.Label -Property @{ Text = $Text; ForeColor = $Color }
        $l.Font = New-Object System.Drawing.Font "Segoe UI", $Size
        $l.SetBounds(20, $Y, 420, 26); $form.Controls.Add($l); $l
    }
    [void](Add-Text "СЕРВЕР" 14 $cyan)
    $new = New-Object System.Windows.Forms.RadioButton -Property @{ Text = "Новый (Go) - один на все приложения"; Checked = ((Get-Choice) -eq "new") }
    $old = New-Object System.Windows.Forms.RadioButton -Property @{ Text = "Прежний (Python)"; Checked = -not $new.Checked }
    $new.SetBounds(24, 42, 420, 28); $old.SetBounds(24, 70, 420, 28)
    $form.Controls.AddRange(@($new, $old))
    $save = { Set-Content $ChoiceFile $(if ($old.Checked) { "old" } else { "new" }) -Encoding ASCII }
    $new.Add_CheckedChanged($save)
    $state = Add-Text "" 104 $soft 9.5
    [void](Add-Text "ПРИЛОЖЕНИЕ" 144 $cyan)

    $y = 174
    foreach ($name in $names) {
        $title = if ($Apps.$name.title) { $Apps.$name.title } else { $name }
        $b = New-Object System.Windows.Forms.Button -Property @{ Text = $title; Tag = $name; BackColor = $panel; FlatStyle = "Flat"; TextAlign = "MiddleLeft" }
        $b.Padding = New-Object System.Windows.Forms.Padding 14, 0, 0, 0
        $b.Font = New-Object System.Drawing.Font "Segoe UI Semibold", 12
        $b.FlatAppearance.BorderColor = $cyan
        $b.SetBounds(20, $y, 420, 54); $y += 66
        $b.Add_Click({
            & $save
            $script:note = "Открываю: $($this.Text)..."; $script:until = (Get-Date).AddSeconds(12); $state.Text = $script:note
            Start-Process powershell -WindowStyle Hidden -ArgumentList "-NoProfile -ExecutionPolicy Bypass -File `"$self`" -App $($this.Tag)"
        })
        $form.Controls.Add($b)
    }
    $halt = New-Object System.Windows.Forms.Button -Property @{ Text = "Остановить сервер"; FlatStyle = "Flat"; ForeColor = $soft }
    $halt.FlatAppearance.BorderColor = $soft
    $halt.SetBounds(20, $bottom + 6, 200, 36)
    $halt.Add_Click({
        $script:until = Get-Date
        Stop-Server
        foreach ($p in $ports) { Close-OldServer $p -Quiet }
        & $look
    })
    $form.Controls.Add($halt)

    $look = {
        if ($script:until -gt (Get-Date)) { return }
        $busy = @([System.Net.NetworkInformation.IPGlobalProperties]::GetIPGlobalProperties().GetActiveTcpListeners() | Where-Object { $ports -contains $_.Port }).Count -gt 0
        $go = @(Get-Server).Count -gt 0
        $state.Text = if ($go -and $busy) { "Сейчас работает новый сервер" } elseif ($go) { "Новый сервер запускается..." } `
            elseif ($busy) { "Сейчас работает прежний сервер" } else { "Сервер не запущен - поднимется вместе с приложением" }
        $halt.Enabled = $go -or $busy
    }
    $timer = New-Object System.Windows.Forms.Timer -Property @{ Interval = 1500 }
    $timer.Add_Tick($look)
    $form.Add_Shown({ & $look; $timer.Start() })
    $form.ResumeLayout($false)
    [void]$form.ShowDialog()
    $timer.Dispose()
    exit
}

$item = $Apps.$App
if (-not $item) { Show "В launch.json нет приложения '$App'."; exit 1 }

if ((Get-Choice) -eq "old") {
    Stop-Server
    if ($item.oldPort) { Close-OldServer $item.oldPort }   # мобильные делят порт: прежнюю закрываем
    if ($item.program) { Start-Process $item.program -ArgumentList "`"$($item.arg)`"" -WorkingDirectory (Split-Path $item.arg) }
    else { Start-Process powershell -ArgumentList "-NoProfile -ExecutionPolicy Bypass -File `"$($item.old)`"" }
    exit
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

if ($item.program) { Start-Process $item.program -ArgumentList "`"$($item.arg)`"" -WorkingDirectory (Split-Path $item.arg) }

if (-not (Get-Server)) {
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
