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
    $bottom = 174 + 74 * $names.Count

    $form = New-Object System.Windows.Forms.Form
    $form.SuspendLayout()
    $form.AutoScaleDimensions = New-Object System.Drawing.SizeF 96, 96
    $form.AutoScaleMode = "Dpi"
    $form.Text = "Star Typing - запуск"; $form.Font = New-Object System.Drawing.Font "Segoe UI", 10.5
    $form.ClientSize = New-Object System.Drawing.Size 900, ($bottom + 104)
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

    $y = 174; $rows = @{}; $starts = New-Object System.Collections.ArrayList; $opened = Get-Date
    foreach ($name in $names) {
        $title = if ($Apps.$name.title) { $Apps.$name.title } else { $name }
        $b = New-Object System.Windows.Forms.Button -Property @{ Text = $title; Tag = $name; BackColor = $panel; FlatStyle = "Flat"; TextAlign = "MiddleLeft" }
        $b.Padding = New-Object System.Windows.Forms.Padding 14, 0, 0, 0
        $b.Font = New-Object System.Drawing.Font "Segoe UI Semibold", 12
        $b.FlatAppearance.BorderColor = $cyan
        $b.SetBounds(20, $y, 420, 44)
        $rows[$name] = Add-Text "" ($y + 46) $soft 9; $y += 74
        $b.Add_Click({
            & $save
            $start = @{ at = Get-Date; name = ($this.Text -replace "^.* — ", ""); old = $old.Checked; program = [bool]$Apps.($this.Tag).program }
            [void]$starts.Add($start)
            $rows[$this.Tag].Text = "Открываю..."; $script:until = (Get-Date).AddSeconds(6)
            $start.proc = Start-Process powershell -PassThru -WindowStyle Hidden -ArgumentList "-NoProfile -ExecutionPolicy Bypass -File `"$self`" -App $($this.Tag)"
        })
        $form.Controls.Add($b)
    }
    $halt = New-Object System.Windows.Forms.Button -Property @{ Text = "Остановить сервер"; FlatStyle = "Flat"; ForeColor = $soft }
    $halt.FlatAppearance.BorderColor = $soft
    $computer = Add-Text "" ($bottom + 8) "White" 10
    $halt.SetBounds(20, $bottom + 46, 200, 36)
    $halt.Add_Click({
        $state.Text = "Останавливаю..."; $form.Refresh()
        Stop-Server
        foreach ($p in $ports) { Close-OldServer $p -Quiet }
    })
    $form.Controls.Add($halt)
    $sum = New-Object System.Windows.Forms.Button -Property @{ Text = "Резюме"; FlatStyle = "Flat"; ForeColor = "White" }
    $sum.FlatAppearance.BorderColor = $cyan
    $sum.SetBounds(240, $bottom + 46, 200, 36)
    $sum.Add_Click({ Show-Report })
    $form.Controls.Add($sum)

    # Измерения идут в своём потоке (meter.ps1), окно только показывает последние.
    $marks = @{}
    foreach ($name in $names) {
        $mark = if ($Apps.$name.program) { $Apps.$name.arg } else { $Apps.$name.mark }
        if ($mark) { $marks[$name] = $mark.Replace("\", "/") }
    }
    $shared = [hashtable]::Synchronized(@{ stop = $false; data = $null; totals = [hashtable]::Synchronized(@{}); points = [System.Collections.ArrayList]::Synchronized((New-Object System.Collections.ArrayList)) })
    $meter = [PowerShell]::Create().AddScript([IO.File]::ReadAllText((Join-Path $PSScriptRoot "meter.ps1"))).AddArgument($shared).AddArgument($Exe).AddArgument($marks)
    $running = $meter.BeginInvoke()

    function Format-Use($m) {
        $t = (Get-Date) - $m.since
        $time = if ($t.TotalHours -ge 1) { "{0} ч {1} мин" -f [math]::Floor($t.TotalHours), $t.Minutes } elseif ($t.TotalMinutes -ge 1) { "$([math]::Floor($t.TotalMinutes)) мин" } else { "$([math]::Floor($t.TotalSeconds)) с" }
        "процессор $([math]::Round($m.cpu))% (пик $([math]::Round($m.peak))%), память $($m.mb) МБ, $time"
    }
    $look = {
        foreach ($box in $charts) { $box.Invalidate() }
        $d = $shared.data
        if (-not $d) { $state.Text = "Измеряю..."; return }
        $state.Text = if ($d.new) { "Новый: " + (Format-Use $d.new) } elseif ($d.old) { "Прежний: " + (Format-Use $d.old) } `
            else { "Не запущен - поднимется вместе с приложением" }
        $halt.Visible = [bool]($d.new -or $d.old)
        if ($null -ne $d.cpu) { $computer.Text = "Компьютер: процессор {0}%, свободно {1:N1} из {2:N1} ГБ памяти" -f $d.cpu, $d.free, $d.total }
        foreach ($name in $names) {
            $use = $d["app:$name"]
            if (-not $use -and $script:until -gt (Get-Date)) { continue }
            $rows[$name].Text = if ($use) { "Работает: " + (Format-Use $use) } elseif ($Apps.$name.program) { "Не запущено" } `
                elseif ($d.new) { "Готово: работает внутри сервера, своей памяти не занимает" } else { "Не запущено" }
        }
    }
    # Графики: последние три минуты, вертикальная черта - нажатие кнопки приложения.
    $series = @(@("Компьютер", 57, 135, 229), @("Сервер", 217, 89, 38), @("Приложения", 25, 158, 112))
    $pens = @($series | ForEach-Object { New-Object System.Drawing.Pen ([System.Drawing.Color]::FromArgb($_[1], $_[2], $_[3])), 2 })
    foreach ($pen in $pens) { $pen.LineJoin = "Round"; $pen.StartCap = "Round"; $pen.EndCap = "Round" }
    $grid = New-Object System.Drawing.Pen ([System.Drawing.Color]::FromArgb(34, 50, 70))
    $mark = New-Object System.Drawing.Pen $soft
    $ink = New-Object System.Drawing.SolidBrush $soft; $bright = [System.Drawing.Brushes]::White
    $small = New-Object System.Drawing.Font "Segoe UI", 8.5; $head = New-Object System.Drawing.Font "Segoe UI Semibold", 10.5
    $seconds = 180
    $charts = @()
    $paint = {
        param($box, $e)
        $g = $e.Graphics; $g.SmoothingMode = "AntiAlias"; $g.TextRenderingHint = "ClearTypeGridFit"
        $k = $g.DpiX / 96; $cpu = $box.Tag.kind -eq "cpu"
        $points = @($shared.points.ToArray())
        $top = if ($cpu) { 100 } elseif ($shared.data) { [double]$shared.data.total } else { 8 }
        $unit = if ($cpu) { "%" } else { " ГБ" }; $form1 = if ($cpu) { "{0:N0}" } else { "{0:N1}" }
        $x0 = 40 * $k; $x1 = $box.Width - 8 * $k; $y0 = 54 * $k; $y1 = $box.Height - 22 * $k
        $end = if ($points.Count) { $points[-1].at } else { Get-Date }
        $g.DrawString($box.Tag.title, $head, $bright, 0, 0)
        foreach ($tick in $(if ($cpu) { 0, 50, 100 } else { 0, 2, 4, 6, 8, 12, 16, 24, 32 | Where-Object { $_ -le $top } })) {
            if (-not $cpu -and $top -gt 12 -and $tick % 8) { continue }
            $py = $y1 - ($y1 - $y0) * $tick / $top
            $g.DrawLine($grid, $x0, $py, $x1, $py); $g.DrawString("$tick", $small, $ink, 8 * $k, $py - 8 * $k)
        }
        $g.DrawString("3 мин назад", $small, $ink, $x0, $y1 + 3 * $k)
        $g.DrawString("сейчас", $small, $ink, $x1 - $g.MeasureString("сейчас", $small).Width, $y1 + 3 * $k)
        $row = 0
        foreach ($s in $starts) {
            $px = $x1 - ($x1 - $x0) * ($end - $s.at).TotalSeconds / $seconds
            if ($px -lt $x0 -or $px -gt $x1) { continue }
            $g.DrawLine($mark, $px, $y0, $px, $y1)
            $w = $g.MeasureString($s.name, $small).Width
            $g.DrawString($s.name, $small, $bright, $(if ($px + $w + 2 * $k -gt $x1) { $px - $w - 2 * $k } else { $px + 2 * $k }), ($y0 + 14 * $k * ($row++ % 4)))
        }
        $seen = @($points | Where-Object { ($end - $_.at).TotalSeconds -le $seconds })
        for ($n = 0; $n -lt 3 -and $seen.Count -gt 1; $n++) {
            $line = New-Object 'System.Drawing.PointF[]' $seen.Count
            for ($i = 0; $i -lt $seen.Count; $i++) {
                $v = $seen[$i][$box.Tag.kind][$n]
                $line[$i] = New-Object System.Drawing.PointF ($x1 - ($x1 - $x0) * ($end - $seen[$i].at).TotalSeconds / $seconds), ($y1 - ($y1 - $y0) * [math]::Min($v, $top) / $top)
            }
            $g.DrawLines($pens[$n], $line)
        }
        if (-not $seen.Count) { return }
        $pick = $seen[-1]   # под курсором - значения в той точке, иначе последние
        if ($box.Tag.mouse -ge $x0) {
            $want = $seconds * ($x1 - $box.Tag.mouse) / ($x1 - $x0)
            foreach ($q in $seen) { if ([math]::Abs(($end - $q.at).TotalSeconds - $want) -lt [math]::Abs(($end - $pick.at).TotalSeconds - $want)) { $pick = $q } }
            $px = $x1 - ($x1 - $x0) * ($end - $pick.at).TotalSeconds / $seconds
            $g.DrawLine($mark, $px, $y0, $px, $y1)
            $when = $pick.at.ToString("HH:mm:ss"); $g.DrawString($when, $small, $ink, $x1 - $g.MeasureString($when, $small).Width, 2 * $k)
        }
        $x = 0
        for ($n = 0; $n -lt 3; $n++) {
            $text = "$($series[$n][0]) " + ($form1 -f $pick[$box.Tag.kind][$n]) + $unit
            $g.DrawLine($pens[$n], $x + 2 * $k, 34 * $k, $x + 14 * $k, 34 * $k)
            $g.DrawString($text, $small, $bright, $x + 18 * $k, 26 * $k)
            $x += 24 * $k + $g.MeasureString($text, $small).Width
        }
    }
    $half = [int](($bottom + 104 - 28 - 16) / 2)
    foreach ($c in @("cpu", "ПРОЦЕССОР"), @("mem", "ОПЕРАТИВНАЯ ПАМЯТЬ")) {
        $box = New-Object System.Windows.Forms.PictureBox -Property @{ BackColor = $dark; Tag = @{ kind = $c[0]; title = $c[1]; mouse = -1 } }
        $box.SetBounds(470, 14 + ($half + 16) * $charts.Count, 412, $half)
        $box.Add_Paint($paint)
        $box.Add_MouseMove({ $this.Tag.mouse = $_.X; $this.Invalidate() })
        $box.Add_MouseLeave({ $this.Tag.mouse = -1; $this.Invalidate() })
        $form.Controls.Add($box); $charts += $box
    }
    function Get-Report {
        $out = New-Object System.Collections.ArrayList
        $add = { param($text) [void]$out.Add($text) }
        $line = "{0,-26}{1,10}{2,8}{3,14}{4,10}"
        & $add "РЕЗЮМЕ STAR TYPING, $((Get-Date).ToString('dd.MM.yyyy HH:mm'))"
        & $add "Наблюдение с $($opened.ToString('HH:mm')), пока открыто окно запуска"
        & $add ""
        & $add ($line -f "", "Процессор", "", "Память, МБ", "")
        & $add ($line -f "", "в среднем", "пик", "в среднем", "пик")
        $list = @(@("new", "Новый сервер (Go)"), @("old", "Прежний сервер (Python)")) + @($names | ForEach-Object { , @("app:$_", ($(if ($Apps.$_.title) { $Apps.$_.title } else { $_ }) -replace "^.* — ", "")) }) + @(, @("computer", "Весь компьютер"))
        $none = @()
        foreach ($item in $list) {
            $t = $shared.totals[$item[0]]
            if ($t) { & $add ($line -f $item[1], ("{0:N1}%" -f ($t.cpu / $t.n)), ("{0:N0}%" -f $t.cpuTop), ("{0:N0}" -f ($t.mb / $t.n)), ("{0:N0}" -f $t.mbTop)) } `
            elseif ($item[0] -like "app:*") { $none += $item[1] }
        }
        if ($none.Count) {
            & $add ""
            & $add "Своих процессов не было: $($none -join ', ')."
            if ($shared.totals.new) { & $add "На новом сервере веб и мобильные работают внутри него." }
        }
        & $add ""; & $add "ЗАПУСКИ"
        if (-not $starts.Count) { & $add "Из этого окна пока ничего не запускали." }
        foreach ($s in $starts) {
            $how = if ($s.program) { "программа" } elseif ($s.proc -and $s.proc.HasExited) { "открылось за {0:N0} с" -f ($s.proc.ExitTime - $s.at).TotalSeconds } else { "ещё открывается" }
            & $add ("{0}  {1,-14}{2,-18}{3}" -f $s.at.ToString("HH:mm:ss"), $s.name, $(if ($s.old) { "прежний сервер" } else { "новый сервер" }), $how)
        }
        $d = $shared.data
        if ($d) { & $add ""; & $add ("Сейчас свободно {0:N1} из {1:N1} ГБ памяти." -f $d.free, $d.total) }
        $out -join "`r`n"
    }
    function Show-Report {
        $text = Get-Report
        $dir = Join-Path $PSScriptRoot "reports"
        [void][IO.Directory]::CreateDirectory($dir)
        $file = Join-Path $dir "report-$((Get-Date).ToString('yyyy-MM-dd-HHmmss')).txt"
        [IO.File]::WriteAllText($file, $text, [Text.Encoding]::UTF8)
        $w = New-Object System.Windows.Forms.Form
        $w.SuspendLayout()
        $w.AutoScaleDimensions = New-Object System.Drawing.SizeF 96, 96; $w.AutoScaleMode = "Dpi"
        $w.Text = "Star Typing - резюме"; $w.Icon = $form.Icon; $w.BackColor = $dark; $w.StartPosition = "CenterParent"
        $w.ClientSize = New-Object System.Drawing.Size 660, 470
        $box = New-Object System.Windows.Forms.TextBox -Property @{ Multiline = $true; ReadOnly = $true; ScrollBars = "Vertical"; BorderStyle = "None"; BackColor = $dark; ForeColor = "White"; Text = $text }
        $box.Font = New-Object System.Drawing.Font "Consolas", 10.5
        $box.SetBounds(20, 16, 624, 396); $box.Anchor = "Top,Bottom,Left,Right"
        $box.Select(0, 0)
        $saved = New-Object System.Windows.Forms.Label -Property @{ Text = "Сохранён: $file"; ForeColor = $soft; Font = $small; Anchor = "Bottom,Left,Right" }
        $saved.SetBounds(20, 428, 624, 24)
        $w.Controls.AddRange(@($box, $saved))
        $w.ResumeLayout($false)
        [void]$w.ShowDialog($form); $w.Dispose()
    }
    $timer = New-Object System.Windows.Forms.Timer -Property @{ Interval = 1500 }
    $timer.Add_Tick($look)
    $form.Add_Shown({ & $look; $timer.Start() })
    $form.ResumeLayout($false)
    [void]$form.ShowDialog()
    $timer.Dispose(); $shared.stop = $true
    [void]$running.AsyncWaitHandle.WaitOne(3000)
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
    # Новая сборка ждёт рядом: ставим, только когда сервер закрыт.
    if (Test-Path -LiteralPath "$Exe.new") { try { Move-Item -LiteralPath "$Exe.new" $Exe -Force } catch {} }
    Start-Process $Exe -WorkingDirectory $PSScriptRoot -WindowStyle Minimized
}
if ($item.program) { exit }

$Url = $item.url
for ($i = 0; $i -lt 180; $i++) {
    try { [void](Invoke-WebRequest -UseBasicParsing $Url -TimeoutSec 2); Start-Process $Url; exit } catch { Start-Sleep 1 }
    if ($i -gt 5 -and -not (Get-Server)) { break }
}
Show "Сервер не запустился. Запустите startyping.exe из папки $PSScriptRoot - причина будет в окне. Пока можно выбрать прежний сервер."
