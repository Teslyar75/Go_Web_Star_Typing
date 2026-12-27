package term

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// PSModule is a PowerShell module name and version pair.
type PSModule struct {
	Name    string
	Version string
}

// FakeTerminal simulates Linux and PowerShell terminal commands for training missions.
type FakeTerminal struct {
	LastOutput string
	Calls      []string
	Cwd        string
	Meta       map[string][]string
	Archives   map[string]string
	Crontab    []string
	Env        map[string]string
	Variables  map[string]string
	PSModules  []PSModule
}

const fakeTerminalHome = "/home/orion"

var psVerbPrefixes = []string{
	"get-", "set-", "new-", "remove-", "copy-", "move-",
	"start-", "stop-", "restart-", "test-", "convertto-",
	"convertfrom-", "export-", "import-", "select-",
	"where-", "sort-", "measure-", "foreach-", "out-",
	"format-", "invoke-", "write-", "resolve-", "clear-",
}

var reChmodMode = regexp.MustCompile(`^[0-7]{3,4}$`)
var reFindDashN = regexp.MustCompile(`-\d+`)
var rePipeSort = regexp.MustCompile(`sort(\s|$)`)
var reWhereNumeric = regexp.MustCompile(`-(?:gt|ge|lt|le)\s+([\d.,]+)`)

// NewFakeTerminal returns a simulator with default training state.
func NewFakeTerminal() *FakeTerminal {
	return &FakeTerminal{
		Cwd: fakeTerminalHome,
		Meta: map[string][]string{
			"/var/log/syslog":     {"-rw-r-----", "root:adm"},
			"/var/log/auth.log":   {"-rw-r-----", "root:adm"},
			"/var/log/app.log":    {"-rw-r--r--", "orion:ship"},
			"/etc/os-release":     {"-rw-r--r--", "root:root"},
			"/home/orion/.bashrc": {"-rw-r--r--", "orion:ship"},
		},
		Archives:  map[string]string{},
		Crontab:   []string{},
		Env:       map[string]string{"SHIP_MODE": "patrol", "LOG_LEVEL": "info"},
		Variables: map[string]string{"Pilot": "orion", "Mission": "patrol"},
		PSModules: []PSModule{
			{"Microsoft.PowerShell.Management", "7.4"},
			{"Microsoft.PowerShell.Utility", "7.4"},
			{"PSReadLine", "2.3"},
		},
	}
}

// Execute runs one command line and returns output and exit code (127 for bash: errors).
func (ft *FakeTerminal) Execute(cmd string) (string, int) {
	cmdClean := strings.TrimSpace(cmd)
	ft.Calls = append(ft.Calls, cmdClean)
	out := ft.run(cmdClean)
	ft.LastOutput = out
	if strings.HasPrefix(out, "bash: ") {
		return out, 127
	}
	return out, 0
}

func splitOutsideQuotes(line, sep string) []string {
	var parts []string
	var buf []rune
	quote := rune(0)
	sepRunes := []rune(sep)
	i := 0
	runes := []rune(line)
	for i < len(runes) {
		ch := runes[i]
		if quote != 0 {
			buf = append(buf, ch)
			if ch == quote {
				quote = 0
			}
			i++
			continue
		}
		if ch == '"' || ch == '\'' {
			quote = ch
			buf = append(buf, ch)
			i++
			continue
		}
		if i+len(sepRunes) <= len(runes) && string(runes[i:i+len(sepRunes)]) == sep {
			parts = append(parts, string(buf))
			buf = buf[:0]
			i += len(sepRunes)
			continue
		}
		buf = append(buf, ch)
		i++
	}
	parts = append(parts, string(buf))
	var out []string
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func (ft *FakeTerminal) run(line string) string {
	if line == "" {
		return ""
	}
	chunks := splitOutsideQuotes(line, "&&")
	if len(chunks) == 1 {
		chunks = splitOutsideQuotes(line, ";")
	}
	if len(chunks) > 1 {
		var pieces []string
		for _, part := range chunks {
			p := ft.run(part)
			if p != "" {
				pieces = append(pieces, p)
			}
		}
		return strings.Join(pieces, "\n")
	}
	segments := splitOutsideQuotes(line, "|")
	text := ft.answer(segments[0])
	for _, segment := range segments[1:] {
		text = ft.pipe(text, segment)
	}
	return text
}

func (ft *FakeTerminal) answer(cmd string) string {
	lowered := strings.ToLower(strings.TrimSpace(cmd))
	if lowered == "" {
		return ""
	}
	words := strings.Fields(cmd)
	if len(words) == 0 {
		return ""
	}
	head := strings.ToLower(words[0])
	args := words[1:]

	for _, p := range psVerbPrefixes {
		if strings.HasPrefix(head, p) {
			return ft.powershell(head, args)
		}
	}
	if strings.HasPrefix(lowered, "$psversiontable") {
		return "Name                           Value\n" +
			"----                           -----\n" +
			"PSVersion                      7.4.1\n" +
			"PSEdition                      Core\n" +
			"OS                             Windows 11\n"
	}
	if strings.HasPrefix(lowered, "$env:") {
		return ft.psEnv(lowered)
	}
	return ft.linux(head, args, cmd)
}

func (ft *FakeTerminal) linux(head string, args []string, cmd string) string {
	switch head {
	case "pwd":
		return ft.Cwd + "\n"
	case "whoami":
		return "orion\n"
	case "hostname":
		return "ship\n"
	case "id":
		return "uid=1000(orion) gid=1000(ship) groups=1000(ship),27(sudo),999(docker)\n"
	case "groups":
		return "ship sudo docker\n"
	case "uname":
		return "Linux ship 6.8.0-orbital #1 SMP PREEMPT_DYNAMIC x86_64 GNU/Linux\n"
	case "uptime":
		return " 10:01:12 up 14 days,  3:22,  1 user,  load average: 0.14, 0.09, 0.08\n"
	case "date":
		return "Sat Nov 21 10:01:12 UTC 2026\n"
	case "ls":
		return ft.ls(args)
	case "cd":
		return ft.cd(args)
	case "cat", "less", "more", "bat":
		return ft.cat(args)
	case "head":
		return ft.headTail(args, false)
	case "tail":
		return ft.headTail(args, true)
	case "grep":
		return ft.grep(args)
	case "find":
		return ft.find(args)
	case "wc":
		return ft.wc(args)
	case "ps":
		return "USER       PID  %CPU  %MEM  STAT  COMMAND\n" +
			"root         1  0.0   0.1  Ss    /sbin/init\n" +
			"root       412  0.1   0.2  Ssl   /usr/bin/dockerd\n" +
			"orion     1234  0.3   0.4  Ss    bash\n" +
			"orion     2048  1.2   2.1  Sl    python -m stamina\n"
	case "top":
		return "top - 10:01:12 up 14 days,  load average: 0.14, 0.09, 0.08\n" +
			"Tasks: 118 total,   1 running, 117 sleeping\n" +
			"PID USER      %CPU  %MEM  COMMAND\n" +
			"2048 orion      1.2   2.1  python -m stamina\n"
	case "kill":
		return ft.kill(args)
	case "nice":
		if len(args) > 0 {
			return ft.answer(strings.Join(args, " "))
		}
		return ""
	case "df":
		return "Filesystem      Size  Used Avail Use% Mounted on\n" +
			"/dev/sda1       120G   78G   32G  71% /\n" +
			"/dev/sdb1       480G  374G   82G  83% /var/lib/docker\n"
	case "du":
		return "356M\t/var/lib/docker\n"
	case "free":
		return "               total        used        free\n" +
			"Mem:            15Gi        7,1Gi       4,2Gi\n" +
			"Swap:          2,0Gi          0B       2,0Gi\n"
	case "ss":
		return "State   Recv-Q  Local Address:Port  Peer Address:Port  Process\n" +
			"LISTEN  0       128    0.0.0.0:8080           0.0.0.0:*      users:((\"python\",pid=2048))\n" +
			"LISTEN  0       128    0.0.0.0:22             0.0.0.0:*      users:((\"sshd\",pid=812))\n"
	case "netstat":
		return ft.linux("ss", args, cmd)
	case "ping":
		target := "8.8.8.8"
		if len(args) > 0 {
			target = args[len(args)-1]
		}
		return fmt.Sprintf("PING %s 56(84) bytes of data.\n", target) +
			fmt.Sprintf("64 bytes from %s: icmp_seq=1 ttl=117 time=12.4 ms\n", target) +
			fmt.Sprintf("64 bytes from %s: icmp_seq=2 ttl=117 time=11.9 ms\n", target) +
			"--- 4 packets transmitted, 4 received, 0%% packet loss ---\n"
	case "curl", "wget":
		if containsStr(args, "-o") && strings.Contains(strings.Join(args, " "), "/dev/null") {
			return "200\n"
		}
		return "hello from ship/lab\n"
	case "systemctl", "service":
		return ft.systemctl(args)
	case "journalctl":
		return ft.journalctl(args)
	case "tar":
		return ft.tar(args)
	case "gzip", "gunzip":
		return ""
	case "chmod":
		return ft.chmod(args)
	case "chown":
		return ft.chown(args)
	case "crontab":
		return ft.crontabCmd(args)
	case "ssh":
		return ft.ssh(args)
	case "scp", "rsync":
		return "logs.tar.gz               100%  4096     4.0MB/s   00:00\n"
	case "ssh-keygen":
		return "Generating public/private ed25519 key pair.\n" +
			"Your identification has been saved in /home/orion/.ssh/id_ed25519\n" +
			"Your public key has been saved in /home/orion/.ssh/id_ed25519.pub\n"
	case "apt", "apt-get", "dnf", "yum", "pacman":
		return ft.packages(head, args)
	case "sudo":
		rest := strings.Join(args, " ")
		if rest == "" {
			return "usage: sudo command\n"
		}
		return ft.answer(rest)
	case "export":
		return ft.exportCmd(cmd)
	case "env":
		var b strings.Builder
		for k, v := range ft.Env {
			b.WriteString(k)
			b.WriteByte('=')
			b.WriteString(v)
			b.WriteByte('\n')
		}
		return b.String()
	case "echo":
		return ft.echoCmd(cmd)
	case "mkdir", "touch", "rm", "rmdir", "mv", "cp", "ln":
		return ft.fsChange(head, args)
	case "sort", "uniq", "cut", "tr":
		return ""
	case "nano", "vim", "vi":
		return "Редактор в тренажёре не запускается — читайте файл через cat.\n"
	case "man":
		name := "command"
		if len(args) > 0 {
			name = args[0]
		}
		return fmt.Sprintf("NAME\n    %s — справка в тренажёре не открывается,\n    смотрите учебник F2.\n", name)
	case "history":
		start := len(ft.Calls) - 10
		if start < 0 {
			start = 0
		}
		var b strings.Builder
		for i, c := range ft.Calls[start:] {
			fmt.Fprintf(&b, "  %d  %s\n", i+1, c)
		}
		return b.String()
	case "clear", "sleep":
		return ""
	case "ip", "ifconfig":
		return "2: eth0: <BROADCAST,MULTICAST,UP,LOWER_UP> mtu 1500\n" +
			"    inet 10.0.0.5/24 brd 10.0.0.255 scope global eth0\n"
	case "dig", "nslookup", "host":
		return "ship.example.com has address 10.0.0.5\n"
	default:
		return fmt.Sprintf("Запрос принят: %s\n", cmd)
	}
}

func containsStr(slice []string, x string) bool {
	for _, s := range slice {
		if s == x {
			return true
		}
	}
	return false
}

func (ft *FakeTerminal) resolve(path string) string {
	if path == "" {
		return ft.Cwd
	}
	if strings.HasPrefix(path, "~") {
		path = fakeTerminalHome + path[1:]
	}
	if !strings.HasPrefix(path, "/") {
		base := ft.Cwd
		if base == "/" {
			base = ""
		}
		path = base + "/" + path
	}
	var parts []string
	for _, piece := range strings.Split(path, "/") {
		if piece == "" || piece == "." {
			continue
		}
		if piece == ".." {
			if len(parts) > 0 {
				parts = parts[:len(parts)-1]
			}
			continue
		}
		parts = append(parts, piece)
	}
	if len(parts) == 0 {
		return "/"
	}
	return "/" + strings.Join(parts, "/")
}

func (ft *FakeTerminal) fileMeta(path string, defaultDir bool) []string {
	if m, ok := ft.Meta[path]; ok {
		return m
	}
	if defaultDir {
		return []string{"drwxr-xr-x", "root:root"}
	}
	return []string{"-rw-r--r--", "orion:ship"}
}

func (ft *FakeTerminal) ls(args []string) string {
	var flags []string
	var paths []string
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			flags = append(flags, a)
		} else {
			paths = append(paths, a)
		}
	}
	flagsStr := strings.Join(flags, " ")
	target := ft.Cwd
	if len(paths) > 0 {
		target = ft.resolve(paths[0])
	}
	longForm := strings.Contains(flagsStr, "l") || strings.Contains(flagsStr, "-la") || strings.Contains(flagsStr, "-al")
	var lines []string
	if longForm {
		lines = append(lines, "total 48")
	}
	var entries []DirEntry
	if e, ok := DirContents[target]; ok {
		entries = e
	} else if _, ok := FileContents[target]; ok || ft.Meta[target] != nil {
		pathMeta := ft.fileMeta(target, false)
		body := strings.Join(FileContents[target], "\n")
		base := target
		if idx := strings.LastIndex(target, "/"); idx >= 0 {
			base = target[idx+1:]
		}
		entries = []DirEntry{{pathMeta[0], pathMeta[1], len(body), base}}
	} else {
		access := paths[0]
		if access == "" {
			access = target
		}
		return fmt.Sprintf("ls: cannot access '%s': No such file or directory\n", access)
	}
	showHidden := strings.Contains(strings.ReplaceAll(flagsStr, "-", ""), "a")
	for _, ent := range entries {
		if strings.HasPrefix(ent.Name, ".") && !showHidden {
			continue
		}
		if longForm {
			lines = append(lines, fmt.Sprintf("%s 1 %-11s %6d Nov 21 10:00 %s", ent.Mode, ent.Owner, ent.Size, ent.Name))
		} else {
			lines = append(lines, ent.Name)
		}
	}
	return strings.Join(lines, "\n") + "\n"
}

func (ft *FakeTerminal) cd(args []string) string {
	target := fakeTerminalHome
	arg0 := ""
	if len(args) > 0 {
		arg0 = args[0]
		target = ft.resolve(arg0)
	}
	if _, ok := DirContents[target]; ok || target == fakeTerminalHome || target == "/" {
		ft.Cwd = target
		return ""
	}
	if _, ok := FileContents[target]; ok {
		return fmt.Sprintf("bash: cd: %s: Not a directory\n", arg0)
	}
	return fmt.Sprintf("bash: cd: %s: No such file or directory\n", arg0)
}

func (ft *FakeTerminal) cat(args []string) string {
	var paths []string
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			paths = append(paths, a)
		}
	}
	if len(paths) == 0 {
		return ""
	}
	path := ft.resolve(paths[0])
	if lines, ok := FileContents[path]; ok {
		return strings.Join(lines, "\n") + "\n"
	}
	return fmt.Sprintf("cat: %s: No such file or directory\n", paths[0])
}

func (ft *FakeTerminal) headTail(args []string, last bool) string {
	count := 10
	var paths []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if (arg == "-n" || arg == "-c") && i+1 < len(args) {
			if n, err := parseInt(args[i+1]); err == nil {
				count = n
			}
			i++
			continue
		}
		if reFindDashN.MatchString(arg) {
			if n, err := parseInt(arg[1:]); err == nil {
				count = n
			}
		} else if !strings.HasPrefix(arg, "-") {
			paths = append(paths, arg)
		}
	}
	if len(paths) == 0 {
		return ""
	}
	path := ft.resolve(paths[0])
	lines, ok := FileContents[path]
	if !ok {
		verb := "head"
		if last {
			verb = "tail"
		}
		return fmt.Sprintf("%s: cannot open '%s' for reading: No such file\n", verb, paths[0])
	}
	var chunk []string
	if last {
		if count > len(lines) {
			count = len(lines)
		}
		chunk = lines[len(lines)-count:]
	} else {
		if count > len(lines) {
			count = len(lines)
		}
		chunk = lines[:count]
	}
	return strings.Join(chunk, "\n") + "\n"
}

func parseInt(s string) (int, error) {
	var n int
	_, err := fmt.Sscanf(s, "%d", &n)
	return n, err
}

func (ft *FakeTerminal) grep(args []string) string {
	var flags, rest []string
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			flags = append(flags, a)
		} else {
			rest = append(rest, a)
		}
	}
	if len(rest) == 0 {
		return ""
	}
	pattern := strings.Trim(rest[0], "\"'")
	paths := rest[1:]
	var textLines []string
	if len(paths) > 0 {
		for _, p := range paths {
			resolved := ft.resolve(p)
			if lines, ok := FileContents[resolved]; ok {
				textLines = append(textLines, lines...)
			} else if _, ok := ft.Meta[resolved]; ok {
				textLines = append(textLines, FileContents[resolved]...)
			} else {
				return fmt.Sprintf("grep: %s: No such file or directory\n", p)
			}
		}
	} else {
		for resolved := range FileContents {
			textLines = append(textLines, FileContents[resolved]...)
		}
	}
	ignoreCase := false
	number := false
	invert := false
	for _, f := range flags {
		if strings.Contains(f, "i") {
			ignoreCase = true
		}
		if strings.Contains(f, "n") {
			number = true
		}
		if strings.Contains(f, "v") {
			invert = true
		}
	}
	needle := pattern
	if ignoreCase {
		needle = strings.ToLower(pattern)
	}
	var hits []string
	for _, line := range textLines {
		haystack := line
		if ignoreCase {
			haystack = strings.ToLower(line)
		}
		matched := strings.Contains(haystack, needle)
		if matched != invert {
			hits = append(hits, line)
		}
	}
	if len(hits) == 0 {
		return ""
	}
	if number {
		var b strings.Builder
		for i, line := range hits {
			fmt.Fprintf(&b, "%d:%s\n", i+1, line)
		}
		return b.String()
	}
	return strings.Join(hits, "\n") + "\n"
}

func (ft *FakeTerminal) find(args []string) string {
	start := ft.resolve(".")
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		start = ft.resolve(args[0])
	}
	name := "*.log"
	if idx := indexOf(args, "-name"); idx >= 0 && idx+1 < len(args) {
		name = strings.Trim(args[idx+1], "\"'")
	}
	pattern := "^" + strings.ReplaceAll(regexp.QuoteMeta(name), "\\*", ".*") + "$"
	re, err := regexp.Compile(pattern)
	if err != nil {
		re = regexp.MustCompile(`.*`)
	}
	var found []string
	allPaths := make([]string, 0, len(FileContents)+len(DirContents))
	for p := range FileContents {
		allPaths = append(allPaths, p)
	}
	for p := range DirContents {
		allPaths = append(allPaths, p)
	}
	for _, path := range allPaths {
		if start != "/" && start != "." && !strings.HasPrefix(path, start) {
			continue
		}
		base := path
		if idx := strings.LastIndex(path, "/"); idx >= 0 {
			base = path[idx+1:]
		}
		if re.MatchString(base) {
			found = append(found, path)
		}
	}
	if len(found) == 0 {
		return ""
	}
	sort.Strings(found)
	return strings.Join(found, "\n") + "\n"
}

func indexOf(slice []string, x string) int {
	for i, s := range slice {
		if s == x {
			return i
		}
	}
	return -1
}

func (ft *FakeTerminal) wc(args []string) string {
	var paths, flags []string
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			flags = append(flags, a)
		} else {
			paths = append(paths, a)
		}
	}
	flagsStr := strings.Join(flags, " ")
	if len(paths) == 0 {
		return ""
	}
	path := ft.resolve(paths[0])
	lines := FileContents[path]
	words := 0
	chars := 0
	for _, line := range lines {
		words += len(strings.Fields(line))
		chars += len(line)
	}
	if strings.Contains(flagsStr, "l") {
		return fmt.Sprintf("%d\n", len(lines))
	}
	if strings.Contains(flagsStr, "w") {
		return fmt.Sprintf("%d\n", words)
	}
	return fmt.Sprintf("%6d %6d %6d %s\n", len(lines), words, chars, paths[0])
}

func (ft *FakeTerminal) kill(args []string) string {
	var numbers []string
	for _, a := range args {
		if isAllDigits(a) {
			numbers = append(numbers, a)
		}
	}
	if len(numbers) == 0 {
		return "kill: usage: kill [-s sigspec | -n signum] pid\n"
	}
	return ""
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func (ft *FakeTerminal) systemctl(args []string) string {
	if len(args) == 0 {
		return "Usage: systemctl [start|stop|restart|status|enable|list-units]\n"
	}
	verb := args[0]
	unit := "orion"
	if len(args) > 1 {
		unit = args[1]
	}
	if !strings.HasSuffix(unit, ".service") {
		unit += ".service"
	}
	switch verb {
	case "status":
		short := strings.TrimSuffix(unit, ".service")
		return fmt.Sprintf("● %s - Stamina %s module\n", unit, short) +
			fmt.Sprintf("     Loaded: loaded (/etc/systemd/system/%s; enabled)\n", unit) +
			"     Active: active (running) since Sat 2026-11-21 10:00:02 UTC\n" +
			"   Main PID: 2048 (python)\n" +
			"     Memory: 148.2M\n"
	case "start", "restart", "stop", "enable", "disable", "reload":
		return ""
	case "is-active":
		return "active\n"
	case "list-units":
		return "UNIT              LOAD   ACTIVE   SUB     DESCRIPTION\n" +
			"orion.service     loaded active   running Stamina orion module\n" +
			"base.service      loaded active   running Postgres base\n" +
			"radio.service     loaded inactive dead    Radio receiver\n" +
			"sshd.service      loaded active   running OpenSSH server\n"
	default:
		return ""
	}
}

func (ft *FakeTerminal) journalctl(args []string) string {
	unit := "orion"
	if idx := indexOf(args, "-u"); idx >= 0 && idx+1 < len(args) {
		unit = args[idx+1]
	}
	count := 10
	if idx := indexOf(args, "-n"); idx >= 0 && idx+1 < len(args) {
		if n, err := parseInt(args[idx+1]); err == nil {
			count = n
		}
	}
	lines := []string{
		fmt.Sprintf("Nov 21 10:00:02 ship systemd[1]: Started %s.service.", unit),
		fmt.Sprintf("Nov 21 10:00:02 ship %s[2048]: Neural core initializing...", unit),
		fmt.Sprintf("Nov 21 10:00:03 ship %s[2048]: Agent ready on port 9000", unit),
		fmt.Sprintf("Nov 21 10:00:12 ship %s[2048]: WARNING disk 78%% used", unit),
		fmt.Sprintf("Nov 21 10:01:00 ship %s[2048]: heartbeat ok", unit),
	}
	if count > len(lines) {
		count = len(lines)
	}
	return strings.Join(lines[len(lines)-count:], "\n") + "\n"
}

func (ft *FakeTerminal) tar(args []string) string {
	flags := ""
	name := ""
	var targets []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if strings.HasPrefix(arg, "-") && strings.Contains(arg, "f") && name == "" {
			flags = arg
			if i+1 < len(args) {
				name = args[i+1]
				i++
			}
			continue
		}
		if strings.HasPrefix(arg, "-") {
			flags = arg
		} else if strings.HasSuffix(arg, ".gz") || strings.HasSuffix(arg, ".tar") {
			if name == "" {
				name = arg
			}
		} else {
			targets = append(targets, arg)
		}
	}
	if strings.Contains(flags, "x") {
		return ""
	}
	if strings.Contains(flags, "t") {
		if len(targets) > 0 {
			var b strings.Builder
			for _, t := range targets {
				b.WriteString(strings.Trim(t, "/"))
				b.WriteString("/syslog\n")
			}
			return b.String()
		}
		return "syslog\n"
	}
	if name != "" {
		content := strings.Join(targets, ", ")
		if content == "" {
			content = "."
		}
		ft.Archives[ft.resolve(name)] = content
	}
	return ""
}

func (ft *FakeTerminal) chmod(args []string) string {
	var values []string
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			values = append(values, a)
		}
	}
	if len(values) < 2 {
		return "chmod: missing operand\n"
	}
	mode, pathStr := values[0], ft.resolve(values[1])
	if !reChmodMode.MatchString(mode) {
		return fmt.Sprintf("chmod: invalid mode: '%s'\n", mode)
	}
	digits := mode[len(mode)-3:]
	u := int(digits[0] - '0')
	g := int(digits[1] - '0')
	o := int(digits[2] - '0')
	bits := chmodTripleFromDigits(u, g, o)
	meta, ok := ft.Meta[pathStr]
	if !ok {
		meta = []string{"-rw-r--r--", "orion:ship"}
		ft.Meta[pathStr] = meta
	}
	meta[0] = bits
	return ""
}

func chmodTripleFromDigits(u, g, o int) string {
	triple := func(n int) string {
		var s strings.Builder
		for _, mask := range []struct {
			v int
			c string
		}{{4, "r"}, {2, "w"}, {1, "x"}} {
			if n&mask.v != 0 {
				s.WriteString(mask.c)
			} else {
				s.WriteByte('-')
			}
		}
		return s.String()
	}
	return "-" + triple(u) + triple(g) + triple(o)
}

func (ft *FakeTerminal) chown(args []string) string {
	var values []string
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			values = append(values, a)
		}
	}
	if len(values) < 2 {
		return "chown: missing operand\n"
	}
	owner, pathStr := values[0], ft.resolve(values[1])
	meta, ok := ft.Meta[pathStr]
	if !ok {
		meta = []string{"-rw-r--r--", "orion:ship"}
		ft.Meta[pathStr] = meta
	}
	meta[1] = owner
	return ""
}

func (ft *FakeTerminal) crontabCmd(args []string) string {
	if len(args) > 0 && args[0] == "-l" {
		if len(ft.Crontab) == 0 {
			return "no crontab for orion\n"
		}
		var b strings.Builder
		for _, line := range ft.Crontab {
			b.WriteString(line)
			b.WriteByte('\n')
		}
		return b.String()
	}
	if len(args) > 0 && args[0] == "-r" {
		ft.Crontab = ft.Crontab[:0]
		return ""
	}
	if len(args) > 0 && args[0] == "-e" {
		return "Редактор crontab в тренажёре не открывается — " +
			"ставьте задание строкой: echo \"...\" | crontab -\n"
	}
	return ""
}

func (ft *FakeTerminal) ssh(args []string) string {
	var targets []string
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			targets = append(targets, a)
		}
	}
	if len(targets) == 0 {
		return "usage: ssh [user@]host [command]\n"
	}
	host := targets[0]
	command := strings.Trim(strings.Join(targets[1:], " "), "\"'")
	if command != "" {
		return fmt.Sprintf("%s: up 9 days, 4:11\n", command) +
			fmt.Sprintf("%s: 0.11 0.07 0.05\n", host)
	}
	return fmt.Sprintf("Welcome to StaminaOS 3.9 (orbital) — %s\n", host) +
		"Last login: Sat Nov 21 09:12:44 from 10.0.0.5\n"
}

func (ft *FakeTerminal) packages(head string, args []string) string {
	verb := "list"
	if len(args) > 0 {
		verb = args[0]
	}
	switch verb {
	case "install", "reinstall":
		pkg := "htop"
		if len(args) > 1 {
			pkg = args[1]
		}
		return "Reading package lists... Done\n" +
			fmt.Sprintf("Setting up %s ...\n", pkg) +
			fmt.Sprintf("%s is already the newest version.\n", pkg)
	case "remove", "purge", "erase":
		return "Removing package ...\n"
	case "update", "upgrade", "check-update":
		return "All packages are up to date.\n"
	default:
		return "Listing...\nhtop/stable 3.3.0 amd64\n"
	}
}

func (ft *FakeTerminal) exportCmd(cmd string) string {
	fields := strings.Fields(cmd)
	for _, piece := range fields[1:] {
		key, value, ok := strings.Cut(piece, "=")
		if ok && key != "" {
			ft.Env[strings.TrimSpace(key)] = strings.Trim(value, "\"'")
		}
	}
	return ""
}

func (ft *FakeTerminal) echoCmd(cmd string) string {
	parts := strings.Fields(cmd)
	if len(parts) < 2 {
		return "\n"
	}
	text := strings.TrimSpace(cmd[len(parts[0]):])
	text = strings.TrimSpace(text)
	if strings.HasPrefix(text, "$") {
		return ft.Env[strings.TrimSpace(text[1:])] + "\n"
	}
	return strings.Trim(text, "\"'") + "\n"
}

func (ft *FakeTerminal) fsChange(head string, args []string) string {
	var values []string
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			values = append(values, a)
		}
	}
	if len(values) == 0 {
		return fmt.Sprintf("%s: missing operand\n", head)
	}
	switch head {
	case "mkdir", "touch":
		path := ft.resolve(values[len(values)-1])
		if head == "mkdir" {
			if _, ok := DirContents[path]; !ok {
				DirContents[path] = []DirEntry{}
			}
		} else {
			if _, ok := FileContents[path]; !ok {
				FileContents[path] = []string{}
			}
		}
		return ""
	case "rm", "rmdir":
		path := ft.resolve(values[len(values)-1])
		delete(FileContents, path)
		delete(ft.Meta, path)
		return ""
	default:
		return ""
	}
}

func (ft *FakeTerminal) powershell(head string, args []string) string {
	switch head {
	case "get-process":
		return ft.psGetProcess(args)
	case "get-service":
		return ft.psGetService(args)
	case "get-content", "gc":
		return ft.psGetContent(args)
	case "get-childitem", "gci", "dir", "ls":
		return ft.psGetChilditem(args)
	case "get-location", "gl", "pwd":
		return "Path\n----\nC:\\ship\n"
	case "set-location":
		return ""
	case "get-command":
		return "CommandType     Name                Version   Source\n" +
			"-----------     ----                -------   ------\n" +
			"Cmdlet          Get-Process         7.4.1     Microsoft.PowerShell.Management\n" +
			"Cmdlet          Get-Service         7.4.1     Microsoft.PowerShell.Management\n" +
			"Application     docker              27.3.1    C:\\Program Files\\Docker\\docker.exe\n"
	case "get-help":
		name := "Get-Process"
		if len(args) > 0 {
			name = args[0]
		}
		return fmt.Sprintf("NAME\n    %s\n\nSYNOPSIS\n    %s — справка доступна в учебнике (F2).\n\n", name, name) +
			fmt.Sprintf("SYNTAX\n    %s [-Name <string[]>] [-Id <int[]>]\n", name)
	case "get-module":
		var b strings.Builder
		b.WriteString("ModuleType Version  Name\n---------- ------- ----\n")
		for _, m := range ft.PSModules {
			fmt.Fprintf(&b, "Manifest   %-8s %s\n", m.Version, m.Name)
		}
		return b.String()
	case "get-psversion", "get-host":
		return "PSVersion  7.4.1\nPSEdition  Core\nOS         Windows 11\n"
	case "test-netconnection", "tnc":
		return "ComputerName           : localhost\n" +
			"RemotePort             : 8080\n" +
			"TcpTestSucceeded       : True\n" +
			"RemoteAddress          : 127.0.0.1\n"
	case "get-nettcpconnection":
		return "LocalAddress  LocalPort  RemoteAddress  RemotePort  State   OwningProcess\n" +
			"------------  ---------  -------------  ----------  ------  -------------\n" +
			"0.0.0.0       8080       0.0.0.0        0           Listen  2048\n"
	case "resolve-dnsname":
		name := "ship.example.com"
		if len(args) > 0 {
			name = args[0]
		}
		return fmt.Sprintf("Name              Type   TTL   Section    IPAddress\n----              ----   ---   -------    ---------\n%s  A      60    Answer     10.0.0.5\n", name)
	case "start-process", "stop-process", "restart-process":
		return ""
	case "start-service", "stop-service", "restart-service":
		name := "Spooler"
		for _, a := range args {
			if !strings.HasPrefix(a, "-") {
				name = a
			}
		}
		state := "Running"
		if head == "stop-service" {
			state = "Stopped"
		}
		return fmt.Sprintf("Status   Name      DisplayName\n------   ----      -----------\n%-8s %-9s %s\n", state, name, name)
	case "get-date":
		return "Saturday, 21 November 2026 10:01:12\n"
	case "get-variable":
		return "Name                           Value\n" +
			"----                           -----\n" +
			"Pilot                          orion\n" +
			"Mission                        patrol\n"
	case "set-variable", "new-variable":
		return ""
	case "set-content", "add-content", "out-file", "clear-content":
		return ""
	case "copy-item", "move-item", "new-item", "remove-item":
		return ""
	case "select-string":
		pattern := ""
		for _, arg := range args {
			if !strings.HasPrefix(arg, "-") {
				pattern = strings.Trim(arg, "\"'")
				break
			}
		}
		if strings.Contains(strings.ToLower(pattern), "error") {
			return "app.log:3:2026-11-21T10:00:09 ERROR request /health timeout\n"
		}
		return "app.log:1:2026-11-21T10:00:00 INFO  app started\n"
	case "convertto-json", "convertfrom-json":
		return "[\n  {\n    \"Name\": \"orion\",\n    \"Status\": \"Running\"\n  },\n" +
			"  {\n    \"Name\": \"base\",\n    \"Status\": \"Running\"\n  }\n]\n"
	case "export-csv", "import-csv":
		return "Name,Status\norion,Running\nbase,Running\n"
	case "write-output", "write-host":
		var parts []string
		for _, a := range args {
			if !strings.HasPrefix(a, "-") {
				parts = append(parts, a)
			}
		}
		return strings.Trim(strings.Join(parts, " "), "\"'") + "\n"
	case "out-string", "format-table", "format-list":
		return ft.psGetProcess(args)
	case "where-object":
		return "  Id Name     CPU(s)\n1234 pwsh     0.03\n"
	case "sort-object":
		return "  Id Name     CPU(s)\n5678 svchost 0.11\n1234 pwsh     0.03\n"
	case "select-object":
		return "Name     CPU(s)\n----     ------\npwsh     0.03\nsvchost  0.11\n"
	case "measure-object":
		return "Count    : 2\nAverage  : 0,07\nSum      : 0,14\nMaximum  : 0,11\nMinimum  : 0,03\n"
	case "foreach-object":
		return "pwsh\nsvchost\n"
	default:
		return fmt.Sprintf("Запрос принят: %s\n", strings.Join(append([]string{head}, args...), " "))
	}
}

func (ft *FakeTerminal) psGetProcess(args []string) string {
	name := ""
	for i, arg := range args {
		if (arg == "-Name" || arg == "-name") && i+1 < len(args) {
			name = args[i+1]
		} else if !strings.HasPrefix(arg, "-") && name == "" {
			name = arg
		}
	}
	name = strings.Trim(name, "\"'")
	rows := [][3]string{{"1234", "pwsh", "0.03"}, {"5678", "svchost", "0.11"}, {"2048", "docker", "0.42"}}
	if name != "" {
		var filtered [][3]string
		for _, r := range rows {
			if strings.Contains(strings.ToLower(r[1]), strings.ToLower(name)) {
				filtered = append(filtered, r)
			}
		}
		if len(filtered) > 0 {
			rows = filtered
		} else {
			rows = rows[:1]
		}
	}
	var b strings.Builder
	b.WriteString("  Id Name     CPU(s)\n")
	for _, r := range rows {
		fmt.Fprintf(&b, "%5s %-8s %8s\n", r[0], r[1], r[2])
	}
	return b.String()
}

func (ft *FakeTerminal) psGetService(args []string) string {
	name := ""
	for i, arg := range args {
		if (arg == "-Name" || arg == "-name") && i+1 < len(args) {
			name = args[i+1]
		} else if !strings.HasPrefix(arg, "-") && name == "" {
			name = arg
		}
	}
	name = strings.Trim(name, "\"'")
	rows := [][3]string{{"docker", "Running", "docker"}, {"Spooler", "Running", "Print Spooler"}, {"sshd", "Stopped", "OpenSSH SSH Server"}}
	if name != "" {
		var filtered [][3]string
		for _, r := range rows {
			if strings.Contains(strings.ToLower(r[0]), strings.ToLower(name)) {
				filtered = append(filtered, r)
			}
		}
		if len(filtered) > 0 {
			rows = filtered
		} else {
			rows = rows[:1]
		}
	}
	var b strings.Builder
	b.WriteString("Status     Name      DisplayName\n------     ----      -----------\n")
	for _, r := range rows {
		fmt.Fprintf(&b, "%-10s %-9s %s\n", r[1], r[0], r[2])
	}
	return b.String()
}

func (ft *FakeTerminal) psGetContent(args []string) string {
	path := ""
	for i, arg := range args {
		if (arg == "-Path" || arg == "-path") && i+1 < len(args) {
			path = args[i+1]
		} else if !strings.HasPrefix(arg, "-") && path == "" {
			path = arg
		}
	}
	tail := 0
	if idx := indexOf(args, "-Tail"); idx >= 0 && idx+1 < len(args) {
		if n, err := parseInt(args[idx+1]); err == nil {
			tail = n
		} else {
			tail = 10
		}
	}
	_ = strings.Trim(path, "\"'")
	lines := FileContents["/var/log/app.log"]
	if tail > 0 {
		if tail > len(lines) {
			tail = len(lines)
		}
		lines = lines[len(lines)-tail:]
	}
	return strings.Join(lines, "\n") + "\n"
}

func (ft *FakeTerminal) psGetChilditem(args []string) string {
	if strings.Contains(strings.ToLower(strings.Join(args, " ")), "env:") {
		var b strings.Builder
		for k, v := range ft.Env {
			fmt.Fprintf(&b, "%-22s %s\n", k, v)
		}
		return b.String()
	}
	path := ""
	flt := ""
	takesValue := map[string]bool{"-path": true, "-filter": true, "-depth": true, "-name": true, "-include": true, "-exclude": true}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		low := strings.ToLower(arg)
		if takesValue[low] && i+1 < len(args) {
			if low == "-path" {
				path = args[i+1]
			} else if low == "-filter" {
				flt = args[i+1]
			}
			i++
			continue
		}
		if !strings.HasPrefix(arg, "-") && path == "" {
			path = arg
		}
	}
	if path == "" {
		path = "C:\\ship"
	}
	path = strings.Trim(path, "\"'")
	rows := [][2]string{{"app.log", "8192"}, {"notes.md", "512"}, {"docker-compose.yml", "1024"}}
	if flt != "" {
		needle := strings.ReplaceAll(strings.ToLower(flt), "*", "")
		var filtered [][2]string
		for _, r := range rows {
			if strings.Contains(strings.ToLower(r[0]), needle) {
				filtered = append(filtered, r)
			}
		}
		rows = filtered
	}
	var body strings.Builder
	for _, r := range rows {
		fmt.Fprintf(&body, "%-20s %6s\n", r[0], r[1])
	}
	return fmt.Sprintf("    Directory: %s\n\n", path) +
		"Mode    LastWriteTime      Length Name\n" +
		"----    -------------      ------ ----\n" +
		body.String()
}

func (ft *FakeTerminal) psEnv(lowered string) string {
	key := strings.TrimSpace(lowered[5:])
	if idx := strings.Index(key, "="); idx >= 0 {
		name := key[:idx]
		value := strings.Trim(key[idx+1:], "\"'")
		ft.Env[strings.ToUpper(name)] = value
		return ""
	}
	return ft.Env[strings.ToUpper(key)] + "\n"
}

func (ft *FakeTerminal) pipe(text, segment string) string {
	seg := strings.TrimSpace(segment)
	low := strings.ToLower(seg)
	var lines []string
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) != "" {
			lines = append(lines, line)
		}
	}

	switch {
	case strings.HasPrefix(low, "wc"):
		if strings.Contains(low, "-l") {
			return fmt.Sprintf("%d\n", len(lines))
		}
		if strings.Contains(low, "-w") {
			w := 0
			for _, line := range lines {
				w += len(strings.Fields(line))
			}
			return fmt.Sprintf("%d\n", w)
		}
		return fmt.Sprintf("%d\n", len(lines))
	case strings.HasPrefix(low, "head"):
		count := pipeCount(seg, 10)
		if count > len(lines) {
			count = len(lines)
		}
		return strings.Join(lines[:count], "\n") + "\n"
	case strings.HasPrefix(low, "tail"):
		count := pipeCount(seg, 10)
		if count > len(lines) {
			count = len(lines)
		}
		return strings.Join(lines[len(lines)-count:], "\n") + "\n"
	case rePipeSort.MatchString(low):
		ordered := append([]string(nil), lines...)
		sort.Strings(ordered)
		if strings.Contains(low, "-u") {
			seen := make(map[string]struct{})
			var uniq []string
			for _, l := range ordered {
				if _, ok := seen[l]; !ok {
					seen[l] = struct{}{}
					uniq = append(uniq, l)
				}
			}
			ordered = uniq
		}
		if len(ordered) == 0 {
			return ""
		}
		return strings.Join(ordered, "\n") + "\n"
	case strings.HasPrefix(low, "uniq"):
		var out []string
		for _, line := range lines {
			if len(out) == 0 {
				out = append(out, line)
				continue
			}
			prev := out[len(out)-1]
			prevTail := prev
			if idx := strings.Index(prev, " "); idx >= 0 {
				prevTail = prev[idx+1:]
			}
			if prevTail != line {
				if strings.Contains(low, "-c") {
					out = append(out, fmt.Sprintf("      1 %s", line))
				} else {
					out = append(out, line)
				}
			}
		}
		if len(out) == 0 {
			return ""
		}
		return strings.Join(out, "\n") + "\n"
	case strings.HasPrefix(low, "grep"):
		pattern := strings.Trim(strings.Join(strings.Fields(seg)[1:], " "), "\"'")
		var hits []string
		for _, line := range lines {
			if strings.Contains(strings.ToLower(line), strings.ToLower(pattern)) {
				hits = append(hits, line)
			}
		}
		if len(hits) == 0 {
			return ""
		}
		return strings.Join(hits, "\n") + "\n"
	case strings.HasPrefix(low, "cut"):
		field := 1
		if strings.Contains(low, "-f") {
			part := strings.Split(seg, "-f")
			if len(part) > 1 {
				fields := strings.Fields(part[len(part)-1])
				if len(fields) > 0 {
					if n, err := parseInt(fields[0]); err == nil {
						field = n
					}
				}
			}
		}
		var out []string
		for _, line := range lines {
			parts := strings.Fields(line)
			if len(parts) >= field {
				out = append(out, parts[field-1])
			}
		}
		return strings.Join(out, "\n") + "\n"
	case strings.HasPrefix(low, "tr"), strings.HasPrefix(low, "tee"), strings.HasPrefix(low, "xargs"):
		return text
	case strings.HasPrefix(low, "crontab"):
		words := strings.Fields(seg)
		if containsStr(words, "-") {
			var cr []string
			for _, line := range lines {
				if strings.TrimSpace(line) != "" {
					cr = append(cr, line)
				}
			}
			ft.Crontab = cr
			return ""
		}
		if containsStr(words, "-l") {
			var b strings.Builder
			for _, line := range ft.Crontab {
				b.WriteString(line)
				b.WriteByte('\n')
			}
			return b.String()
		}
		return ""
	case strings.HasPrefix(low, "select-object"), strings.HasPrefix(low, "select"):
		if strings.Contains(low, "-first") {
			count := pipeCount(seg, 3)
			if count > len(lines) {
				count = len(lines)
			}
			return strings.Join(lines[:count], "\n") + "\n"
		}
		if strings.Contains(low, "-property") || strings.Contains(low, "-expandproperty") {
			key := "-Property"
			if !strings.Contains(seg, "-Property") {
				key = "-ExpandProperty"
			}
			props := strings.TrimSpace(strings.Split(seg, key)[1])
			var b strings.Builder
			b.WriteString(props)
			b.WriteByte('\n')
			for _, line := range lines {
				parts := strings.Fields(line)
				if len(parts) > 0 {
					b.WriteString(parts[len(parts)-1])
					b.WriteByte('\n')
				}
			}
			return b.String()
		}
		return strings.Join(lines, "\n") + "\n"
	case strings.HasPrefix(low, "where-object"), strings.HasPrefix(low, "where"):
		if m := reWhereNumeric.FindStringSubmatch(seg); len(m) > 1 {
			limit, _ := parseFloat(strings.ReplaceAll(m[1], ",", "."))
			greater := strings.Contains(low, "-gt") || strings.Contains(low, "-ge")
			var hits []string
			for _, line := range lines {
				value := rowNumber(line)
				if value == nil {
					continue
				}
				if greater {
					if *value > limit {
						hits = append(hits, line)
					}
				} else if *value < limit {
					hits = append(hits, line)
				}
			}
			if len(hits) == 0 {
				return ""
			}
			return strings.Join(hits, "\n") + "\n"
		}
		words := strings.Fields(seg)
		needle := ""
		for i := len(words) - 1; i >= 0; i-- {
			w := strings.Trim(words[i], "\"'")
			if !strings.HasPrefix(w, "-") {
				needle = w
				break
			}
		}
		var hits []string
		for _, line := range lines {
			if strings.Contains(strings.ToLower(line), strings.ToLower(needle)) {
				hits = append(hits, line)
			}
		}
		if len(hits) == 0 {
			return ""
		}
		return strings.Join(hits, "\n") + "\n"
	case strings.HasPrefix(low, "sort-object"):
		descending := strings.Contains(low, "-descending")
		words := strings.Fields(seg)[1:]
		prop := "cpu"
		for _, w := range words {
			if !strings.HasPrefix(w, "-") {
				prop = w
				break
			}
		}
		propLow := strings.ToLower(prop)
		var rows []string
		for i, line := range lines {
			if i == 0 && strings.Contains(line, "Id") {
				continue
			}
			t := strings.TrimSpace(line)
			if t == "" || strings.HasPrefix(t, "-") {
				continue
			}
			rows = append(rows, line)
		}
		if propLow == "cpu" || propLow == "cpu(s)" || propLow == "ws" || propLow == "id" {
			keyIndex := -1
			if propLow == "id" {
				keyIndex = 0
			}
			sort.Slice(rows, func(i, j int) bool {
				vi := pipeSortKey(rows[i], keyIndex)
				vj := pipeSortKey(rows[j], keyIndex)
				if descending {
					return vi > vj
				}
				return vi < vj
			})
			header := ""
			if len(lines) > 0 && strings.Contains(lines[0], "Id") {
				header = lines[0] + "\n"
			}
			return header + strings.Join(rows, "\n") + "\n"
		}
		return text
	case strings.HasPrefix(low, "measure-object"):
		var dataRows []string
		for i, line := range lines {
			if i == 0 {
				continue
			}
			t := strings.TrimSpace(line)
			if t == "" || strings.HasPrefix(t, "-") {
				continue
			}
			dataRows = append(dataRows, line)
		}
		var total float64
		for _, line := range dataRows {
			if v := rowNumber(line); v != nil {
				total += *v
			}
		}
		maxV, minV := 0.0, 0.0
		if len(dataRows) > 0 {
			maxV = -1e308
			minV = 1e308
			for _, r := range dataRows {
				if v := rowNumber(r); v != nil {
					if *v > maxV {
						maxV = *v
					}
					if *v < minV {
						minV = *v
					}
				}
			}
		}
		avg := 0.0
		if len(dataRows) > 0 {
			avg = total / float64(len(dataRows))
		}
		out := fmt.Sprintf("Count    : %d\nAverage  : %.2f\nSum      : %.2f\nMaximum  : %.2f\nMinimum  : %.2f\n",
			len(dataRows), avg, total, maxV, minV)
		return strings.ReplaceAll(out, ",", " ")
	case strings.HasPrefix(low, "convertto-json"), strings.HasPrefix(low, "convert-to-json"):
		var dataRows [][]string
		for i, line := range lines {
			if i == 0 {
				continue
			}
			t := strings.TrimSpace(line)
			if t == "" || strings.HasPrefix(t, "-") {
				continue
			}
			dataRows = append(dataRows, strings.Fields(line))
		}
		var payload []map[string]string
		for _, row := range dataRows {
			if len(row) > 0 {
				payload = append(payload, map[string]string{"Name": row[len(row)-1], "Status": "Running"})
			}
		}
		b, _ := json.MarshalIndent(payload, "", "  ")
		return string(b) + "\n"
	case strings.HasPrefix(low, "set-content"), strings.HasPrefix(low, "add-content"),
		strings.HasPrefix(low, "out-file"), strings.HasPrefix(low, "export-csv"):
		return ""
	case strings.HasPrefix(low, "select-string"):
		pattern := strings.Trim(strings.Join(strings.Fields(seg)[1:], " "), "\"'")
		var hits []string
		for _, line := range lines {
			if strings.Contains(strings.ToLower(line), strings.ToLower(pattern)) {
				hits = append(hits, line)
			}
		}
		if len(hits) == 0 {
			return ""
		}
		return strings.Join(hits, "\n") + "\n"
	case strings.HasPrefix(low, "foreach-object"):
		var b strings.Builder
		for i, line := range lines {
			if i == 0 {
				continue
			}
			parts := strings.Fields(line)
			if len(parts) > 0 {
				b.WriteString(parts[len(parts)-1])
				b.WriteByte('\n')
			}
		}
		return b.String()
	case strings.HasPrefix(low, "format-table"), strings.HasPrefix(low, "out-string"), strings.HasPrefix(low, "format-list"):
		return text
	default:
		return text
	}
}

func pipeSortKey(line string, keyIndex int) float64 {
	parts := strings.Fields(line)
	if len(parts) == 0 {
		return 0
	}
	var token string
	if keyIndex == 0 {
		token = parts[0]
	} else {
		token = parts[len(parts)-1]
	}
	v, err := parseFloat(strings.ReplaceAll(token, ",", "."))
	if err != nil {
		return 0
	}
	return v
}

func parseFloat(s string) (float64, error) {
	var f float64
	_, err := fmt.Sscanf(s, "%f", &f)
	return f, err
}

func rowNumber(line string) *float64 {
	parts := strings.Fields(line)
	for i := len(parts) - 1; i >= 0; i-- {
		if v, err := parseFloat(strings.ReplaceAll(parts[i], ",", ".")); err == nil {
			return &v
		}
	}
	return nil
}

func pipeCount(seg string, defaultN int) int {
	words := strings.Fields(seg)
	for i, word := range words {
		low := strings.ToLower(word)
		if (low == "-n" || low == "-first") && i+1 < len(words) {
			if n, err := parseInt(words[i+1]); err == nil {
				return n
			}
			return defaultN
		}
		if reFindDashN.MatchString(word) {
			if n, err := parseInt(word[1:]); err == nil {
				return n
			}
		}
	}
	return defaultN
}

// ToMap serializes sandbox state (Python to_dict).
func (ft *FakeTerminal) ToMap() map[string]any {
	meta := make(map[string]any, len(ft.Meta))
	for path, m := range ft.Meta {
		meta[path] = append([]string(nil), m...)
	}
	return map[string]any{
		"fake":      true,
		"cwd":       ft.Cwd,
		"meta":      meta,
		"archives":  mapsCopyString(ft.Archives),
		"crontab":   append([]string(nil), ft.Crontab...),
		"env":       mapsCopyString(ft.Env),
		"variables": mapsCopyString(ft.Variables),
	}
}

func mapsCopyString(m map[string]string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// LoadFakeTerminal restores state from ToMap / from_dict data.
func LoadFakeTerminal(data map[string]any) *FakeTerminal {
	ft := NewFakeTerminal()
	if v, ok := data["cwd"].(string); ok && v != "" {
		ft.Cwd = v
	}
	if raw, ok := data["meta"].(map[string]any); ok && len(raw) > 0 {
		ft.Meta = make(map[string][]string, len(raw))
		for path, val := range raw {
			ft.Meta[path] = metaSliceFromAny(val)
		}
	}
	if raw, ok := data["archives"].(map[string]any); ok {
		ft.Archives = map[string]string{}
		for k, v := range raw {
			if s, ok := v.(string); ok {
				ft.Archives[k] = s
			}
		}
	}
	if raw, ok := data["crontab"].([]any); ok {
		ft.Crontab = nil
		for _, item := range raw {
			if s, ok := item.(string); ok {
				ft.Crontab = append(ft.Crontab, s)
			}
		}
	}
	if raw, ok := data["env"].(map[string]any); ok && len(raw) > 0 {
		ft.Env = map[string]string{}
		for k, v := range raw {
			if s, ok := v.(string); ok {
				ft.Env[k] = s
			}
		}
	}
	if raw, ok := data["variables"].(map[string]any); ok && len(raw) > 0 {
		ft.Variables = map[string]string{}
		for k, v := range raw {
			if s, ok := v.(string); ok {
				ft.Variables[k] = s
			}
		}
	}
	return ft
}

func metaSliceFromAny(val any) []string {
	switch v := val.(type) {
	case []string:
		return append([]string(nil), v...)
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}
