# Измерения для окна запуска: раз в 2 секунды кладёт в $Shared процессор, память и время работы.
# Работает в своём потоке, чтобы окно не подвисало. Память - личный рабочий набор, как в Диспетчере задач.
param($Shared, [string]$Exe, $Marks)
$ErrorActionPreference = "SilentlyContinue"
Add-Type -TypeDefinition @"
using System; using System.Runtime.InteropServices;
public static class Meter {
  [StructLayout(LayoutKind.Sequential)] struct Mem { public uint cb, faults; public UIntPtr peakWs, ws, a, b, c, d, pagefile, peakPagefile, priv, privWs; public ulong shared; }
  [StructLayout(LayoutKind.Sequential)] public struct State { public uint cb, load; public ulong total, free, a, b, c, d, e; }
  [DllImport("kernel32.dll")] static extern IntPtr OpenProcess(uint access, bool inherit, uint id);
  [DllImport("kernel32.dll")] static extern bool CloseHandle(IntPtr h);
  [DllImport("kernel32.dll", EntryPoint="K32GetProcessMemoryInfo")] static extern bool Info(IntPtr h, ref Mem m, uint cb);
  [DllImport("kernel32.dll")] static extern bool GlobalMemoryStatusEx(ref State s);
  [DllImport("kernel32.dll")] public static extern bool GetSystemTimes(out long idle, out long kernel, out long user);
  public static double Private(uint id) {
    IntPtr h = OpenProcess(0x1000, false, id); if (h == IntPtr.Zero) return 0;
    try {
      Mem m = new Mem(); uint n = (uint)Marshal.SizeOf(typeof(Mem));
      if (Info(h, ref m, n)) return (double)(ulong)m.privWs;
      return Info(h, ref m, n - 16) ? (double)(ulong)m.priv : 0; // Windows старше 22H2
    } finally { CloseHandle(h); }
  }
  public static State Memory() { State s = new State(); s.cb = (uint)Marshal.SizeOf(typeof(State)); GlobalMemoryStatusEx(ref s); return s; }
}
"@
$cores = [Environment]::ProcessorCount
$cpuOld = @{}; $peak = @{}; $clock = [Diagnostics.Stopwatch]::StartNew()
$idle0 = 0L; $kernel0 = 0L; $user0 = 0L
[void][Meter]::GetSystemTimes([ref]$idle0, [ref]$kernel0, [ref]$user0)
$Exe = $Exe.Replace("\", "/")

while (-not $Shared.stop) {
    $all = @(Get-CimInstance Win32_Process -Property ProcessId, ParentProcessId, Name, CommandLine, ExecutablePath, KernelModeTime, UserModeTime, CreationDate)
    $span = [math]::Max($clock.Elapsed.TotalSeconds, 0.1); $clock.Restart()
    $byId = @{}; $kids = @{}
    foreach ($p in $all) {
        $byId[$p.ProcessId] = $p
        if (-not $kids.ContainsKey($p.ParentProcessId)) { $kids[$p.ParentProcessId] = New-Object System.Collections.ArrayList }
        [void]$kids[$p.ParentProcessId].Add($p)
    }
    function Tree($Roots) {
        $seen = @{}; $queue = New-Object System.Collections.Queue
        foreach ($r in $Roots) { $queue.Enqueue($r) }
        while ($queue.Count) {
            $p = $queue.Dequeue()
            if ($seen.ContainsKey($p.ProcessId)) { continue }
            $seen[$p.ProcessId] = $p
            foreach ($k in $kids[$p.ProcessId]) { if ($k.CreationDate -ge $p.CreationDate) { $queue.Enqueue($k) } }   # номера процессов Windows выдаёт повторно
        }
        , @($seen.Values)
    }
    function Measure-Group([string]$Key, $Procs) {
        if (-not $Procs.Count) { $peak.Remove($Key); return $null }
        $cpu = 0.0; $mem = 0.0
        foreach ($p in $Procs) {
            $spent = ($p.KernelModeTime + $p.UserModeTime) / 1e7
            $was = $cpuOld["$($p.ProcessId) $($p.CreationDate.Ticks)"]
            if ($null -ne $was) { $cpu += $spent - $was } elseif ($clockRuns) { $cpu += $spent }
            $mem += [Meter]::Private($p.ProcessId)
        }
        $load = [math]::Min(100, [math]::Round(100 * $cpu / $span / $cores, 1))
        if ($load -gt [double]$peak[$Key]) { $peak[$Key] = $load }
        @{ cpu = $load; peak = [double]$peak[$Key]; mb = [math]::Round($mem / 1MB); since = ($Procs | Sort-Object CreationDate | Select-Object -First 1).CreationDate }
    }
    $result = @{}
    $go = Tree @($all | Where-Object { $_.Name -eq "startyping.exe" -and "$($_.ExecutablePath)".Replace("\", "/") -eq $Exe })
    $inGo = @{}; foreach ($p in $go) { $inGo[$p.ProcessId] = 1 }
    $result.new = Measure-Group "new" $go
    $result.old = Measure-Group "old" (Tree @($all | Where-Object { $_.CommandLine -match 'uvicorn.*app\.main:app' -and $_.Name -like "python*" -and -not $inGo[$_.ProcessId] }))
    foreach ($name in @($Marks.Keys)) {
        $mark = $Marks[$name]
        $roots = @($all | Where-Object { $_.Name -match '^(pythonw?|node)\.exe$' -and "$($_.CommandLine)".Replace("\", "/").IndexOf($mark, [StringComparison]::OrdinalIgnoreCase) -ge 0 } | ForEach-Object {
            $p = $_   # npm и npx, которые его запустили, тоже занимают память
            while (($up = $byId[$p.ParentProcessId]) -and $up.Name -match '^(node|cmd)\.exe$' -and $up.CommandLine -match 'npm|npx|expo|vite') { $p = $up }
            $p
        })
        $result["app:$name"] = Measure-Group "app:$name" (Tree $roots)
    }
    $cpuOld = @{}; foreach ($p in $all) { $cpuOld["$($p.ProcessId) $($p.CreationDate.Ticks)"] = ($p.KernelModeTime + $p.UserModeTime) / 1e7 }
    $clockRuns = $true

    $idle = 0L; $kernel = 0L; $user = 0L
    [void][Meter]::GetSystemTimes([ref]$idle, [ref]$kernel, [ref]$user)
    $busy = ($kernel - $kernel0) + ($user - $user0)
    if ($busy -gt 0) { $result.cpu = [math]::Round(100 * ($busy - ($idle - $idle0)) / $busy) }
    $idle0 = $idle; $kernel0 = $kernel; $user0 = $user
    $m = [Meter]::Memory(); $result.total = $m.total / 1GB; $result.free = $m.free / 1GB
    $point = @{ at = Get-Date; cpu = @([double]$result.cpu, 0.0, 0.0); mem = @(($result.total - $result.free), 0.0, 0.0) }   # компьютер, сервер, приложения
    foreach ($key in @($result.Keys)) {
        if ($result[$key] -isnot [hashtable]) { continue }
        $n = if ($key -like "app:*") { 2 } else { 1 }
        $point.cpu[$n] += $result[$key].cpu; $point.mem[$n] += $result[$key].mb / 1024
    }
    foreach ($key in @($result.Keys)) {   # итоги для отчёта: за всё время, пока окно открыто
        if ($result[$key] -isnot [hashtable]) { continue }
        $t = $Shared.totals[$key]
        if (-not $t) { $t = @{ n = 0; cpu = 0.0; cpuTop = 0.0; mb = 0.0; mbTop = 0.0 }; $Shared.totals[$key] = $t }
        $t.n++; $t.cpu += $result[$key].cpu; $t.mb += $result[$key].mb
        $t.cpuTop = [math]::Max($t.cpuTop, $result[$key].cpu); $t.mbTop = [math]::Max($t.mbTop, $result[$key].mb)
    }
    $t = $Shared.totals.computer
    if (-not $t) { $t = @{ n = 0; cpu = 0.0; cpuTop = 0.0; mb = 0.0; mbTop = 0.0 }; $Shared.totals.computer = $t }
    $t.n++; $t.cpu += $point.cpu[0]; $t.cpuTop = [math]::Max($t.cpuTop, $point.cpu[0])
    $t.mb += $point.mem[0] * 1024; $t.mbTop = [math]::Max($t.mbTop, $point.mem[0] * 1024)
    [void]$Shared.points.Add($point)
    while ($Shared.points.Count -gt 200) { $Shared.points.RemoveAt(0) }
    $Shared.data = $result
    for ($i = 0; $i -lt 8 -and -not $Shared.stop; $i++) { Start-Sleep -Milliseconds 200 }
}
