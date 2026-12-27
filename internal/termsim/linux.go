package termsim

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/term"
)

// Home — домашняя папка ученика на учебной машине.
const Home = "/home/orion"

const accessLog = "10.0.0.5 GET /health 200\n10.0.0.9 POST /login 401\n10.0.0.9 POST /login 401\n10.0.0.7 GET /ships 200\n" +
	"10.0.0.9 POST /login 401\n10.0.0.5 GET /ships 200\n10.0.0.8 GET /map 500\n10.0.0.9 POST /login 403\n10.0.0.7 GET /map 500\n10.0.0.5 GET /health 200\n"

// Node — файл (Text) или каталог (Text == nil).
type Node struct {
	Text  *string `json:"text"`
	Mode  int     `json:"mode"`
	Owner string  `json:"owner"`
	Group string  `json:"group"`
}

func (n *Node) dir() bool { return n.Text == nil }
func (n *Node) body() string {
	if n.Text == nil {
		return ""
	}
	return *n.Text
}
func (n *Node) copy() *Node { c := *n; return &c }

func file(text string, mode int, own ...string) *Node {
	n := dirNode(mode, own...)
	n.Text = &text
	return n
}

func dirNode(mode int, own ...string) *Node {
	if len(own) == 0 {
		own = []string{"orion", "ship"}
	}
	return &Node{nil, mode, own[0], own[1]}
}

func (n *Node) bits() string {
	out := "-"
	if n.dir() {
		out = "d"
	}
	for _, sh := range []int{6, 3, 0} {
		b := n.Mode >> sh & 7
		out += iif(b&4 != 0, "r", "-") + iif(b&2 != 0, "w", "-") + iif(b&1 != 0, "x", "-")
	}
	return out
}

func seedFS() map[string]*Node {
	fs := map[string]*Node{"/tmp": dirNode(0o777, "root", "root")}
	for _, p := range strings.Fields("/ /home /var /var/log /etc /etc/systemd /etc/systemd/system /usr /usr/local /usr/local/bin /opt") {
		fs[p] = dirNode(0o755, "root", "root")
	}
	for _, p := range []string{Home, Home + "/ship", Home + "/ship/data", Home + "/ship/logs"} {
		fs[p] = dirNode(0o755)
	}
	for p, ls := range term.FileContents() {
		text := strings.Join(ls, "\n") + "\n"
		switch {
		case p == "/var/log/syslog" || p == "/var/log/auth.log":
			fs[p] = file(text, 0o640, "root", "adm")
		case strings.HasPrefix(p, Home) || p == "/var/log/app.log":
			fs[p] = file(text, 0o644)
		case strings.HasPrefix(p, "/etc") || strings.HasPrefix(p, "/var"):
			fs[p] = file(text, 0o644, "root", "root")
		}
	}
	fs["/var/log/bootstrap.log"] = file("", 0o644, "root", "root")
	fs["/etc/shadow"] = file("root:!:20000::::::\norion:$y$j9T$secret:20000::::::\n", 0o640, "root", "shadow")
	fs["/etc/hosts"] = file("127.0.0.1 localhost\n10.0.0.5 orion\n10.0.0.6 vega\n", 0o644, "root", "root")
	fs["/tmp/logs.tar.gz"] = file("", 0o644)
	for p, text := range map[string]string{
		"/notes.md":            "# Заметки\n- проверить радио\n- TODO: обновить карту\n- TODO: бэкап\n",
		"/ship/access.log":     accessLog,
		"/ship/crew.csv":       "name,role,salary\nAda,captain,9500\nBoris,engineer,6200\nChen,pilot,7100\nHana,captain,8600\n",
		"/ship/deploy.sh":      "#!/bin/bash\necho \"deploy started\"\necho \"deploy finished\"\n",
		"/ship/config.yml":     "name: orion\nport: 8080\nlog_level: info\n",
		"/ship/logs/radio.log": "ok\nERROR timeout\nok\n",
		"/ship/logs/lab.log":   "ok\nok\n",
		"/ship/logs/base.log":  "ERROR disk\nERROR disk\nok\n",
	} {
		fs[Home+p] = file(text, 0o644)
	}
	return fs
}

// envMap — переменные с порядком появления.
type envMap struct {
	keys []string
	m    map[string]string
}

func (e *envMap) set(k, v string) {
	if _, ok := e.m[k]; !ok {
		e.keys = append(e.keys, k)
	}
	e.m[k] = v
}
func (e *envMap) del(k string) {
	if _, ok := e.m[k]; ok {
		delete(e.m, k)
		for i, x := range e.keys {
			if x == k {
				e.keys = append(e.keys[:i:i], e.keys[i+1:]...)
				break
			}
		}
	}
}

// Linux — учебный Bash.
type Linux struct {
	base     *term.FakeTerminal
	Cwd      string
	FS       map[string]*Node
	Procs    map[int][4]string
	Units    map[string]*[2]string
	unitKeys []string
	Env      envMap
	Exported map[string]bool
	Crontab  []string
	Archives map[string]map[string]*Node
	Calls    []string
	last     string
	status   int
	root     bool
	depth    int
	steps    int
	ops      map[int]bool
}

// NewLinux создаёт чистый стенд.
func NewLinux() *Linux {
	s := &Linux{base: term.NewFakeTerminal(), Cwd: Home, FS: seedFS(), Procs: map[int][4]string{
		1: {"root", "0.0", "0.1", "/sbin/init"}, 412: {"root", "0.1", "0.2", "/usr/bin/dockerd"},
		812: {"root", "0.0", "0.1", "sshd"}, 1234: {"orion", "0.3", "0.4", "bash"},
		2048: {"orion", "1.2", "2.1", "python -m stamina"}, 3777: {"orion", "97.5", "8.4", "./runaway --loop"}},
		Units: map[string]*[2]string{"orion": {"active", "enabled"}, "base": {"active", "enabled"},
			"radio": {"inactive", "disabled"}, "sshd": {"active", "enabled"}},
		unitKeys: []string{"orion", "base", "radio", "sshd"}, Env: envMap{m: map[string]string{}},
		Exported: map[string]bool{}, Archives: map[string]map[string]*Node{}}
	for _, kv := range [][2]string{{"HOME", Home}, {"USER", "orion"}, {"PATH", "/usr/local/bin:/usr/bin:/bin"},
		{"SHIP_MODE", "patrol"}, {"LOG_LEVEL", "info"}} {
		s.Env.set(kv[0], kv[1])
		s.Exported[kv[0]] = true
	}
	return s
}

// Execute выполняет строку и возвращает вывод и код.
func (s *Linux) Execute(cmd string) (string, int) {
	line := strings.TrimSpace(cmd)
	s.Calls = append(s.Calls, line)
	s.steps = 0
	out, code := "", 0
	if e := catch(func() { out, code = s.list(line, "") }); e != nil {
		out, code = e.text, e.code
	}
	s.root, s.depth = false, 0
	s.status, s.last = code, out
	return clip(out, 20000), code
}

type stage struct{ cmd, op string }

// split делит строку по операторам с учётом кавычек и $( ).
func split(line string, ops ...string) []stage {
	var parts []stage
	var buf strings.Builder
	var quote byte
	depth := 0
	for i := 0; i < len(line); {
		ch := line[i]
		if ch == '\\' && quote != '\'' && i+1 < len(line) {
			buf.WriteString(line[i : i+2])
			i += 2
			continue
		}
		switch {
		case quote != 0:
			if ch == quote {
				quote = 0
			}
		case ch == '"' || ch == '\'':
			quote = ch
		case strings.HasPrefix(line[i:], "$("):
			depth++
		case ch == ')' && depth > 0:
			depth--
		case depth == 0:
			op := ""
			for _, o := range ops {
				if strings.HasPrefix(line[i:], o) {
					op = o
					break
				}
			}
			if op == "&" && (i > 0 && (line[i-1] == '>' || line[i-1] == '&') || i+1 < len(line) && line[i+1] == '>') {
				op = ""
			}
			if op != "" {
				parts = append(parts, stage{strings.TrimSpace(buf.String()), op})
				buf.Reset()
				i += len(op)
				continue
			}
		}
		buf.WriteByte(ch)
		i++
	}
	if quote != 0 {
		throw(2, "bash: не закрыта кавычка ", string(quote), "\n")
	}
	return append(parts, stage{strings.TrimSpace(buf.String()), ""})
}

var (
	rxFor    = regexp.MustCompile(`(?s)^for\s+([\p{L}\p{N}_]+)\s+in\s+(.+?)\s*;\s*do\s+(.+?)\s*;?\s*done\s*(\|.*)?$`)
	rxIf     = regexp.MustCompile(`(?s)^if\s+(.+?)\s*;\s*then\s+(.+?)\s*;?\s*(?:else\s+(.+?)\s*;?\s*)?fi$`)
	rxAssign = regexp.MustCompile(`(?s)^[\p{L}\p{N}_]+=.*$`)
	rxOp     = regexp.MustCompile(`^(?:2>&1|2>>|2>|&>|>>|>|<)`)
	rxVar    = regexp.MustCompile(`^\$(?:\{([\p{L}\p{N}_]+)\}|([\p{L}\p{N}_]+)|(\?))`)
	rxBrace  = regexp.MustCompile(`(?s)^(.*)\{([^{}]*,[^{}]*)\}(.*)$`)
)

func (s *Linux) list(line, stdin string) (string, int) {
	if s.depth++; s.depth > 20 {
		throw(2, "bash: слишком глубокая вложенность\n")
	}
	defer func() { s.depth-- }()
	if m := rxFor.FindStringSubmatch(line); m != nil {
		var out strings.Builder
		code := 0
		words := s.words(m[2])
		if len(words) > 100 {
			words = words[:100]
		}
		for _, w := range words {
			s.Env.set(m[1], w)
			var t string
			t, code = s.list(m[3], "")
			out.WriteString(t)
			if out.Len() > maxFile*4 {
				throw(2, "bash: слишком длинный вывод\n")
			}
		}
		if m[4] != "" {
			return s.pipeline(strings.TrimSpace(m[4][1:]), out.String(), true)
		}
		return out.String(), code
	}
	if m := rxIf.FindStringSubmatch(line); m != nil {
		text, code := s.list(m[1], "")
		branch := m[2]
		if code != 0 {
			branch = m[3]
		}
		if branch == "" {
			return text, 0
		}
		more, code := s.list(branch, "")
		return text + more, code
	}
	var out strings.Builder
	code, skip := 0, false
	for _, p := range split(line, "&&", "||", ";", "&") {
		if p.cmd != "" && !skip {
			var t string
			t, code = s.pipeline(p.cmd, stdin, false)
			s.status = code
			out.WriteString(t)
		} else if p.cmd == "" && (p.op == "&&" || p.op == "||") {
			throw(2, "bash: syntax error near unexpected token `", p.op, "'\n")
		}
		skip = p.op == "&&" && code != 0 || p.op == "||" && code == 0
	}
	return out.String(), code
}

func (s *Linux) pipeline(line, stdin string, fed bool) (string, int) {
	errs, code := "", 0
	for i, p := range split(line, "|") {
		if p.cmd == "" {
			throw(2, "bash: syntax error near unexpected token `|'\n")
		}
		var e string
		stdin, e, code = s.simple(p.cmd, stdin, fed || i > 0)
		errs += e
	}
	return errs + stdin, code
}

func (s *Linux) simple(cmd, stdin string, fed bool) (out, errs string, code int) {
	if s.steps++; s.steps > maxSteps {
		throw(2, "bash: слишком много команд за раз — похоже на бесконечный цикл\n")
	}
	stdin = clip(stdin, maxFile*2)
	words := s.words(cmd)
	ops := s.ops
	type redir struct{ op, path string }
	var redirects []redir
	var args []string
	for i := 0; i < len(words); i++ {
		if !ops[i] {
			args = append(args, words[i])
			continue
		}
		if words[i] == "2>&1" {
			redirects = append(redirects, redir{words[i], ""})
			continue
		}
		if i+1 >= len(words) {
			throw(2, "bash: syntax error near unexpected token `newline'\n")
		}
		redirects = append(redirects, redir{words[i], words[i+1]})
		i++
	}
	for _, r := range redirects {
		if r.op == "<" {
			stdin, fed = s.read(r.path, "bash"), true
		}
	}
	if len(args) == 1 && rxAssign.MatchString(args[0]) {
		k, v, _ := strings.Cut(args[0], "=")
		s.Env.set(k, v)
		return "", "", 0
	}
	was := s.root
	if len(args) > 0 {
		if e := catch(func() { out, code = s.call(args, stdin, fed) }); e != nil {
			out, errs, code = e.partial, e.text, e.code
		}
		s.root = was
	}
	for _, r := range redirects {
		switch r.op {
		case "2>&1":
			out, errs = out+errs, ""
		case ">", ">>":
			s.write(r.path, out, r.op == ">>", "bash")
			out = ""
		case "2>", "2>>":
			s.write(r.path, errs, r.op == "2>>", "bash")
			errs = ""
		case "&>":
			s.write(r.path, out+errs, false, "bash")
			out, errs = "", ""
		}
	}
	return out, errs, code
}

func space(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\v' || c == '\f'
}

// words раскрывает переменные, $( ), ~ и маски; s.ops — номера операторов.
func (s *Linux) words(cmd string) []string {
	ops := map[int]bool{}
	var out []string
	n := len(cmd)
	for i := 0; i < n; {
		if space(cmd[i]) {
			i++
			continue
		}
		if cmd[i] == '#' {
			break
		}
		if op := rxOp.FindString(cmd[i:]); op != "" {
			ops[len(out)] = true
			out = append(out, op)
			i += len(op)
			continue
		}
		var w strings.Builder
		quoted, glob := false, false
		var splits []string
		for i < n && !space(cmd[i]) {
			ch := cmd[i]
			if ch == '\'' {
				end := strings.IndexByte(cmd[i+1:], '\'')
				if end < 0 {
					throw(2, "bash: не закрыта кавычка '\n")
				}
				w.WriteString(cmd[i+1 : i+1+end])
				quoted = true
				i += end + 2
			} else if ch == '"' {
				quoted = true
				for i++; i < n && cmd[i] != '"'; {
					switch {
					case cmd[i] == '\\' && i+1 < n && strings.IndexByte("\"\\$`", cmd[i+1]) >= 0:
						w.WriteByte(cmd[i+1])
						i += 2
					case cmd[i] == '$':
						var v string
						v, i = s.dollar(cmd, i)
						w.WriteString(v)
					default:
						w.WriteByte(cmd[i])
						i++
					}
				}
				i++
			} else if ch == '\\' && i+1 < n {
				w.WriteByte(cmd[i+1])
				i += 2
			} else if ch == '$' {
				var v string
				v, i = s.dollar(cmd, i)
				if ps := strings.Fields(v); len(ps) > 1 && !quoted {
					splits = append([]string{w.String() + ps[0]}, ps[1:len(ps)-1]...)
					w.Reset()
					w.WriteString(ps[len(ps)-1])
				} else if quoted {
					w.WriteString(v)
				} else {
					w.WriteString(strings.Trim(v, "\n"))
				}
			} else if (ch == '<' || ch == '>') && !rxAssign.MatchString(w.String()) {
				break
			} else {
				glob = glob || ch == '*' || ch == '?' || ch == '['
				w.WriteByte(ch)
				i++
			}
			if w.Len() > maxFile*2 {
				throw(2, "bash: слишком длинное слово\n")
			}
		}
		out = append(out, splits...)
		word := w.String()
		if !quoted && (word == "~" || strings.HasPrefix(word, "~/")) {
			word = Home + word[1:]
		}
		if glob && !quoted {
			if hits := s.glob(word); len(hits) > 0 {
				out = append(out, hits...)
			} else {
				out = append(out, word)
			}
		} else if word != "" || quoted {
			if m := rxBrace.FindStringSubmatch(word); m != nil && !quoted {
				for _, x := range strings.Split(m[2], ",") {
					out = append(out, m[1]+x+m[3])
				}
			} else {
				out = append(out, clip(word, maxFile))
			}
		}
	}
	s.ops = ops
	return out
}

func (s *Linux) dollar(t string, i int) (string, int) {
	if strings.HasPrefix(t[i:], "$(") {
		depth, j := 1, i+2
		for j < len(t) && depth > 0 {
			switch t[j] {
			case '(':
				depth++
			case ')':
				depth--
			}
			j++
		}
		end := j
		if depth == 0 {
			end = j - 1
		}
		text, _ := s.list(t[i+2:max(end, i+2)], "")
		return strings.TrimRight(text, "\n"), j
	}
	m := rxVar.FindStringSubmatch(t[i:])
	if m == nil {
		return "$", i + 1
	}
	if m[3] != "" {
		return strconv.Itoa(s.status), i + len(m[0])
	}
	v := s.Env.m[m[1]+m[2]]
	if len(v) > maxFile/10 {
		throw(2, "bash: значение переменной слишком длинное для тренажёра\n")
	}
	return v, i + len(m[0])
}

func (s *Linux) glob(pattern string) []string {
	head, tail := "", pattern
	k := strings.LastIndexByte(pattern, '/')
	if k >= 0 {
		head, tail = pattern[:k], pattern[k+1:]
	}
	base := head
	if base == "" {
		base = iif(k == 0, "/", ".")
	}
	var out []string
	for _, n := range s.children(s.resolve(base)) {
		if fnmatch(n, tail, false) && (!strings.HasPrefix(n, ".") || strings.HasPrefix(tail, ".")) {
			if k >= 0 {
				n = head + "/" + n
			}
			out = append(out, n)
		}
	}
	return out
}

// ─── файлы ───

func (s *Linux) resolve(p string) string {
	if p == "" {
		return s.Cwd
	}
	if p == "~" {
		return Home
	}
	if strings.HasPrefix(p, "~/") {
		p = Home + p[1:]
	}
	if !strings.HasPrefix(p, "/") {
		p = s.Cwd + "/" + p
	}
	var parts []string
	for _, x := range strings.Split(p, "/") {
		switch x {
		case "", ".":
		case "..":
			if len(parts) > 0 {
				parts = parts[:len(parts)-1]
			}
		default:
			parts = append(parts, x)
		}
	}
	return "/" + strings.Join(parts, "/")
}

func (s *Linux) paths() []string {
	out := make([]string, 0, len(s.FS))
	for p := range s.FS {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

func under(p, dir string) bool { return strings.HasPrefix(p, strings.TrimRight(dir, "/")+"/") }

func (s *Linux) tree(full string) []string {
	var out []string
	for _, p := range s.paths() {
		if p == full || under(p, full) {
			out = append(out, p)
		}
	}
	return out
}

func (s *Linux) children(path string) []string {
	pre := strings.TrimRight(path, "/") + "/"
	var out []string
	for p := range s.FS {
		if p != path && strings.HasPrefix(p, pre) && !strings.Contains(p[len(pre):], "/") && p != pre {
			out = append(out, p[len(pre):])
		}
	}
	sort.Strings(out)
	return out
}

func (s *Linux) can(n *Node, bit int) bool {
	if s.root {
		return true
	}
	sh := 0
	if n.Owner == "orion" {
		sh = 6
	} else if has([]string{"ship", "adm", "sudo", "docker"}, n.Group) {
		sh = 3
	}
	return n.Mode>>sh&bit != 0
}

func (s *Linux) get(path, who string) (string, *Node) {
	full := s.resolve(path)
	n := s.FS[full]
	if n == nil {
		throw(1, who, ": ", path, ": No such file or directory\n")
	}
	return full, n
}

func (s *Linux) read(path, who string) string {
	if path == "/dev/null" {
		return ""
	}
	_, n := s.get(path, who)
	if n.dir() {
		throw(1, who, ": ", path, ": Is a directory\n")
	}
	if !s.can(n, 4) {
		throw(1, who, ": ", path, ": Permission denied\n")
	}
	return n.body()
}

func dirOf(p string) string {
	if i := strings.LastIndexByte(p, '/'); i > 0 {
		return p[:i]
	}
	return "/"
}

func baseOf(p string) string {
	p = strings.TrimRight(p, "/")
	return p[strings.LastIndexByte(p, '/')+1:]
}

func (s *Linux) parent(full, shown, who string) {
	n := s.FS[dirOf(full)]
	if n == nil || !n.dir() {
		throw(1, who, ": ", shown, ": No such file or directory\n")
	}
	if !s.can(n, 2) {
		throw(1, who, ": ", shown, ": Permission denied\n")
	}
}

func (s *Linux) put(full string, n *Node) {
	if s.FS[full] == nil && len(s.FS) >= maxNodes {
		throw(1, "bash: No space left on device (в учебной системе слишком много файлов)\n")
	}
	s.FS[full] = n
}

func (s *Linux) own() []string {
	if s.root {
		return []string{"root", "root"}
	}
	return []string{"orion", "ship"}
}

func (s *Linux) write(path, text string, add bool, who string) {
	if path == "/dev/null" {
		return
	}
	full := s.resolve(path)
	n := s.FS[full]
	switch {
	case n == nil:
		s.parent(full, path, who)
		n = file("", 0o644, s.own()...)
		s.put(full, n)
	case n.dir():
		throw(1, who, ": ", path, ": Is a directory\n")
	case !s.can(n, 2):
		throw(1, who, ": ", path, ": Permission denied\n")
	}
	if add {
		text = n.body() + text
	}
	text = clip(text, maxFile)
	n.Text = &text
}

// ─── вызов ───

type linuxCmd func(s *Linux, a []string, in *string) (string, int)

var linuxCmds map[string]linuxCmd

var linuxLegacy = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`whoami hostname uname uptime top free netstat ping curl wget service gzip gunzip ssh scp rsync
		ssh-keygen apt apt-get dnf yum pacman nano vim vi clear sleep ip ifconfig dig nslookup host nice date ss df`) {
		linuxLegacy[w] = true
	}
}

func (s *Linux) call(args []string, stdin string, fed bool) (string, int) {
	name, rest := args[0], args[1:]
	if strings.Contains(name, "/") {
		return s.script(name)
	}
	if f := linuxCmds[name]; f != nil {
		var in *string
		if fed {
			in = &stdin
		}
		return f(s, append([]string{}, rest...), in)
	}
	if name == "less" || name == "more" || name == "bat" {
		return s.call(append([]string{"cat"}, rest...), stdin, fed)
	}
	if linuxLegacy[name] {
		if name == "whoami" && s.root {
			return "root\n", 0
		}
		if name == "ping" && has(rest, "-c") {
			var keep []string
			for i, a := range rest {
				if a != "-c" && (i == 0 || rest[i-1] != "-c") {
					keep = append(keep, a)
				}
			}
			rest = keep
		}
		return s.legacy(name, rest, strings.Join(args, " ")), 0
	}
	throw(127, "bash: ", name, ": command not found\n")
	return "", 0
}

// legacy отвечает прежним набором заглушек: сеть, пакеты, редакторы.
func (s *Linux) legacy(head string, args []string, cmd string) string {
	return s.base.Legacy(head, args, cmd, s.Cwd, s.Env.m)
}

func (s *Linux) script(path string) (string, int) {
	_, n := s.get(path, "bash")
	if n.dir() {
		throw(126, "bash: ", path, ": Is a directory\n")
	}
	if n.Mode&0o111 == 0 {
		throw(126, "bash: ", path, ": Permission denied\n")
	}
	return s.runText(n.body())
}

func (s *Linux) runText(text string) (string, int) {
	var out strings.Builder
	code := 0
	ls := lines(text)
	if len(ls) > 200 {
		ls = ls[:200]
	}
	for _, ln := range ls {
		if t := strings.TrimSpace(ln); t != "" && t[0] != '#' {
			var p string
			p, code = s.list(t, "")
			out.WriteString(p)
		}
	}
	return out.String(), code
}

type opts struct {
	f    map[string]bool
	v    map[string]string
	rest []string
}

func (o *opts) any(fs ...string) bool {
	for _, f := range fs {
		if o.f[f] {
			return true
		}
	}
	return false
}

func parseOpts(args []string, withValue string) *opts {
	o := &opts{map[string]bool{}, map[string]string{}, nil}
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			o.rest = append(o.rest, args[i+1:]...)
			return o
		case strings.HasPrefix(a, "--"):
			o.f[a] = true
		case strings.HasPrefix(a, "-") && len(a) > 1:
			r := []rune(a)
			for j := 1; j < len(r); j++ {
				c := string(r[j])
				if !strings.Contains(withValue, c) {
					o.f[c] = true
					continue
				}
				if j+1 < len(r) {
					o.v[c] = string(r[j+1:])
				} else {
					if i++; i >= len(args) {
						throw(2, "option requires an argument -- '", c, "'\n")
					}
					o.v[c] = args[i]
				}
				break
			}
		default:
			o.rest = append(o.rest, a)
		}
	}
	return o
}

func (s *Linux) input(paths []string, in *string, who string) string {
	if len(paths) > 0 {
		var b strings.Builder
		for _, p := range paths {
			if p != "-" {
				b.WriteString(s.read(p, who))
			} else if in != nil {
				b.WriteString(*in)
			}
		}
		return b.String()
	}
	if in == nil {
		throw(1, who, ": ждёт ввод с клавиатуры — укажи файл или подай данные через |\n")
	}
	return *in
}

// ─── сохранение ───

type linuxState struct {
	Sim      string                      `json:"sim"`
	Cwd      string                      `json:"cwd"`
	FS       map[string]*Node            `json:"fs"`
	Procs    map[string][]string         `json:"procs"`
	Units    map[string][]string         `json:"units"`
	Env      map[string]string           `json:"env"`
	EnvOrder []string                    `json:"env_order,omitempty"`
	Exported []string                    `json:"exported"`
	Crontab  []string                    `json:"crontab"`
	Archives map[string]map[string]*Node `json:"archives"`
}

func (s *Linux) dump() any {
	st := linuxState{Sim: "linux", Cwd: s.Cwd, FS: s.FS, Procs: map[string][]string{}, Units: map[string][]string{},
		Env: s.Env.m, EnvOrder: s.Env.keys, Exported: []string{}, Crontab: append([]string{}, s.Crontab...), Archives: s.Archives}
	for k, v := range s.Procs {
		st.Procs[strconv.Itoa(k)] = v[:]
	}
	for k, v := range s.Units {
		st.Units[k] = v[:]
	}
	for k := range s.Exported {
		st.Exported = append(st.Exported, k)
	}
	sort.Strings(st.Exported)
	return st
}

func loadLinux(raw []byte) (*Linux, error) {
	s := NewLinux()
	var st linuxState
	if err := json.Unmarshal(raw, &st); err != nil {
		return nil, err
	}
	s.Crontab = st.Crontab
	if st.Sim != "linux" { // песочница прежней версии: берём то, что совпадает по смыслу
		return s, nil
	}
	if st.FS == nil || st.FS["/"] == nil {
		return nil, fmt.Errorf("нет файловой системы")
	}
	for p, n := range st.FS {
		if n == nil {
			delete(st.FS, p)
		}
	}
	s.FS, s.Cwd = st.FS, iif(st.Cwd == "", Home, st.Cwd)
	s.Procs = map[int][4]string{}
	for k, v := range st.Procs {
		if len(v) == 4 {
			s.Procs[atoi(k)] = [4]string(v)
		}
	}
	for k, v := range st.Units {
		if len(v) == 2 && s.Units[k] != nil {
			*s.Units[k] = [2]string(v)
		}
	}
	if len(st.Env) > 0 {
		s.Env = envMap{m: map[string]string{}}
		for _, k := range st.EnvOrder {
			if v, ok := st.Env[k]; ok {
				s.Env.set(k, v)
			}
		}
		rest := []string{}
		for k := range st.Env {
			if _, ok := s.Env.m[k]; !ok {
				rest = append(rest, k)
			}
		}
		sort.Strings(rest)
		for _, k := range rest {
			s.Env.set(k, st.Env[k])
		}
		s.Exported = map[string]bool{}
		for _, k := range st.Exported {
			s.Exported[k] = true
		}
	}
	if st.Archives != nil {
		s.Archives = st.Archives
	}
	return s, nil
}
