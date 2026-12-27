package termsim

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

func partial(text, errs string, code int) { panic(&shellError{errs, code, text}) }

func sortedPids(m map[int][4]string) []int {
	out := make([]int, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Ints(out)
	return out
}

// text оборачивает команду, которая всегда завершается успешно.
func text(f func(s *Linux, a []string, in *string) string) linuxCmd {
	return func(s *Linux, a []string, in *string) (string, int) { return f(s, a, in), 0 }
}

func code(ok bool, bad int) int {
	if ok {
		return 0
	}
	return bad
}

func init() {
	linuxCmds = map[string]linuxCmd{
		"pwd": text(func(s *Linux, _ []string, _ *string) string { return s.Cwd + "\n" }),
		"id": text(func(s *Linux, _ []string, _ *string) string {
			return iif(s.root, "uid=0(root) gid=0(root) groups=0(root)\n", "uid=1000(orion) gid=1000(ship) groups=1000(ship),4(adm),27(sudo),999(docker)\n")
		}),
		"groups": text(func(*Linux, []string, *string) string { return "ship adm sudo docker\n" }),
		"true":   func(*Linux, []string, *string) (string, int) { return "", 0 },
		"false":  func(*Linux, []string, *string) (string, int) { return "", 1 },
		"cd":     text((*Linux).cd), "ls": text((*Linux).ls), "cat": text((*Linux).cat), "grep": (*Linux).grep, "find": text((*Linux).find),
		"head": text(func(s *Linux, a []string, in *string) string { return s.headTail(a, in, "head") }),
		"tail": text(func(s *Linux, a []string, in *string) string {
			var keep []string
			for _, x := range a {
				if x != "-f" {
					keep = append(keep, x)
				}
			}
			return s.headTail(keep, in, "tail")
		}),
		"wc": text((*Linux).wc), "sort": text((*Linux).sort), "uniq": text((*Linux).uniq), "cut": text((*Linux).cut), "tr": text((*Linux).tr),
		"sed": text((*Linux).sed), "awk": text((*Linux).awk),
		"tee": text(func(s *Linux, a []string, in *string) string {
			o := parseOpts(a, "")
			t := s.input(nil, in, "tee")
			for _, p := range o.rest {
				s.write(p, t, o.f["a"], "tee")
			}
			return t
		}),
		"xargs": func(s *Linux, a []string, in *string) (string, int) {
			w := strings.Fields(s.input(nil, in, "xargs"))
			if len(a) == 0 {
				a = []string{"echo"}
			}
			return s.call(append(a, w...), "", false)
		},
		"echo": text(func(_ *Linux, a []string, _ *string) string {
			end, esc := "\n", false
			for len(a) > 0 && has([]string{"-n", "-e", "-ne", "-en"}, a[0]) {
				if strings.Contains(a[0], "n") {
					end = ""
				}
				esc = esc || strings.Contains(a[0], "e")
				a = a[1:]
			}
			t := strings.Join(a, " ")
			if esc {
				t = strings.NewReplacer(`\n`, "\n", `\t`, "\t").Replace(t)
			}
			return t + end
		}),
		"printf": text(func(_ *Linux, a []string, _ *string) string {
			if len(a) == 0 {
				return ""
			}
			t := strings.NewReplacer(`\n`, "\n", `\t`, "\t").Replace(a[0])
			for _, v := range a[1:] {
				i, j := strings.Index(t, "%s"), strings.Index(t, "%d")
				if i < 0 || j >= 0 && j < i {
					i = j
				}
				if i >= 0 {
					t = t[:i] + v + t[i+2:]
				}
			}
			return t
		}),
		"mkdir": text((*Linux).mkdir), "rmdir": text((*Linux).rmdir),
		"touch": text(func(s *Linux, a []string, _ *string) string {
			for _, p := range a {
				if s.FS[s.resolve(p)] == nil {
					s.write(p, "", true, "touch")
				}
			}
			return ""
		}),
		"cp": text(func(s *Linux, a []string, _ *string) string {
			o := parseOpts(a, "")
			s.copyTo("cp", o.rest, o.any("r", "R", "a"), false)
			return ""
		}),
		"mv": text(func(s *Linux, a []string, _ *string) string {
			s.copyTo("mv", parseOpts(a, "").rest, true, true)
			return ""
		}),
		"rm": text((*Linux).rm),
		"stat": text(func(s *Linux, a []string, _ *string) string {
			p := ""
			if len(a) > 0 {
				p = a[len(a)-1]
			}
			full, n := s.get(p, "stat")
			return fmt.Sprintf("  File: %s\n  Size: %d\nAccess: (%04o/%s)  Uid: %s  Gid: %s\n", full, len([]rune(n.body())), n.Mode, n.bits(), n.Owner, n.Group)
		}),
		"chmod": text((*Linux).chmod), "chown": text((*Linux).chown), "ps": text((*Linux).ps), "pgrep": (*Linux).pgrep,
		"kill": text((*Linux).kill), "pkill": (*Linux).pkill, "systemctl": (*Linux).systemctl,
		"journalctl": text(func(s *Linux, a []string, _ *string) string { return s.legacy("journalctl", a, "") }),
		"crontab":    text((*Linux).crontab),
		"export": text(func(s *Linux, a []string, _ *string) string {
			for _, w := range a {
				k, v, ok := strings.Cut(w, "=")
				if ok {
					s.Env.set(k, v)
				}
				s.Exported[k] = true
			}
			return ""
		}),
		"unset": text(func(s *Linux, a []string, _ *string) string {
			for _, w := range a {
				s.Env.del(w)
			}
			return ""
		}),
		"which": func(s *Linux, a []string, _ *string) (string, int) {
			out, n := "", 0
			for _, w := range a {
				if linuxCmds[w] != nil || has([]string{"ssh", "curl", "vim", "ping"}, w) {
					out += "/usr/bin/" + w + "\n"
					n++
				}
			}
			return out, code(n == len(a), 1)
		},
		"history": text(func(s *Linux, _ []string, _ *string) string {
			c := s.Calls[max(0, len(s.Calls)-30):]
			var b strings.Builder
			for i, x := range c {
				fmt.Fprintf(&b, "%5d  %s\n", i+1, x)
			}
			return b.String()
		}),
		"man": text(func(s *Linux, a []string, _ *string) string { return s.legacy("man", a, "") }),
		"sudo": func(s *Linux, a []string, in *string) (string, int) {
			if len(a) > 1 {
				var keep []string
				for _, x := range a {
					if x != "-i" && x != "-s" {
						keep = append(keep, x)
					}
				}
				a = keep
			}
			if len(a) == 0 {
				throw(1, "usage: sudo command\n")
			}
			s.root = true
			t := ""
			if in != nil {
				t = *in
			}
			return s.call(a, t, in != nil)
		},
		"bash": func(s *Linux, a []string, in *string) (string, int) {
			if len(a) > 1 && a[0] == "-c" {
				return s.list(a[1], "")
			}
			if len(a) > 0 {
				return s.runText(s.read(a[0], "bash"))
			}
			if in == nil {
				return "", 0
			}
			return s.runText(*in)
		},
		"source": func(s *Linux, a []string, _ *string) (string, int) {
			if len(a) == 0 {
				throw(2, "bash: source: filename argument required\n")
			}
			return s.runText(s.read(a[0], "bash"))
		},
		"test": (*Linux).test,
		"[": func(s *Linux, a []string, in *string) (string, int) {
			if len(a) > 0 {
				a = a[:len(a)-1]
			}
			return s.test(a, in)
		},
		"du": text((*Linux).du), "diff": (*Linux).diff, "tar": text((*Linux).tar),
	}
	linuxCmds["nice"] = func(s *Linux, a []string, in *string) (string, int) {
		if len(a) == 0 {
			return "", 0
		}
		t := ""
		if in != nil {
			t = *in
		}
		return s.call(a, t, in != nil)
	}
	linuxCmds["env"] = text(func(s *Linux, _ []string, _ *string) string {
		out := ""
		for _, k := range s.Env.keys {
			if s.Exported[k] {
				out += k + "=" + s.Env.m[k] + "\n"
			}
		}
		return out
	})
	linuxCmds["printenv"], linuxCmds["sh"] = linuxCmds["env"], linuxCmds["bash"]
}

func (s *Linux) cd(a []string, _ *string) string {
	target := Home
	if len(a) > 0 {
		if target = a[0]; a[0] == "-" {
			if target = s.Env.m["OLDPWD"]; target == "" {
				target = Home
			}
		}
		target = s.resolve(target)
	}
	shown := target
	if len(a) > 0 {
		shown = a[0]
	}
	n := s.FS[target]
	if n == nil {
		throw(1, "bash: cd: ", shown, ": No such file or directory\n")
	}
	if !n.dir() {
		throw(1, "bash: cd: ", shown, ": Not a directory\n")
	}
	s.Env.set("OLDPWD", s.Cwd)
	s.Cwd = target
	return ""
}

func (s *Linux) ls(a []string, _ *string) string {
	o := parseOpts(a, "")
	var out []string
	errs := ""
	row := func(name string, n *Node) string {
		if !o.f["l"] {
			return name
		}
		size := 4096
		if !n.dir() {
			size = len(n.body())
		}
		human := strconv.Itoa(size)
		if o.f["h"] && size >= 1024 {
			human = fmt.Sprintf("%.1fK", float64(size)/1024)
		}
		return fmt.Sprintf("%s 1 %s %-5s %6s Nov 21 10:00 %s", n.bits(), n.Owner, n.Group, human, name)
	}
	paths := o.rest
	if len(paths) == 0 {
		paths = []string{"."}
	}
	for _, p := range paths {
		full := s.resolve(p)
		n := s.FS[full]
		if n == nil {
			errs += "ls: cannot access '" + p + "': No such file or directory\n"
			continue
		}
		if !n.dir() || o.f["d"] {
			out = append(out, row(p, n))
			continue
		}
		if len(paths) > 1 {
			out = append(out, p+":")
		}
		var names []string
		for _, c := range s.children(full) {
			if o.f["a"] || !strings.HasPrefix(c, ".") {
				names = append(names, c)
			}
		}
		at := func(c string) *Node { return s.FS[strings.TrimRight(full, "/")+"/"+c] }
		if o.f["S"] {
			sort.SliceStable(names, func(i, j int) bool { return len(at(names[i]).body()) > len(at(names[j]).body()) })
		}
		if o.f["l"] {
			out = append(out, fmt.Sprintf("total %d", 4*len(names)))
		}
		for _, c := range names {
			out = append(out, row(c, at(c)))
		}
	}
	if errs != "" {
		partial(joinLines(out), errs, 1)
	}
	return joinLines(out)
}

func (s *Linux) cat(a []string, in *string) string {
	o := parseOpts(a, "")
	t := s.input(o.rest, in, "cat")
	if !o.f["n"] {
		return t
	}
	var b strings.Builder
	for i, ln := range lines(t) {
		fmt.Fprintf(&b, "%6d\t%s\n", i+1, ln)
	}
	return b.String()
}

var (
	rxDashNum = regexp.MustCompile(`^-\d+$`)
	rxSigned  = regexp.MustCompile(`^[+-]?\d+$`)
)

func (s *Linux) headTail(a []string, in *string, who string) string {
	for i, x := range a {
		if rxDashNum.MatchString(x) {
			a[i] = "-n" + x[1:]
		}
	}
	o := parseOpts(a, "nc")
	ls := strings.SplitAfter(s.input(o.rest, in, who), "\n")
	if ls[len(ls)-1] == "" {
		ls = ls[:len(ls)-1]
	}
	n, ok := o.v["n"]
	if !ok {
		n = "10"
	}
	if !rxSigned.MatchString(n) {
		throw(1, who, ": invalid number of lines: '", n, "'\n")
	}
	k := atoi(n)
	if who == "head" {
		if k < 0 {
			k = max(0, len(ls)+k)
		}
		return strings.Join(ls[:min(k, len(ls))], "")
	}
	if strings.HasPrefix(n, "+") {
		return strings.Join(ls[min(max(k-1, 0), len(ls)):], "")
	}
	if k < 0 {
		k = -k
	}
	return strings.Join(ls[max(0, len(ls)-k):], "")
}

var (
	rxBasicSpecial = regexp.MustCompile(`[+?|(){}]`)
	rxBasicEscaped = regexp.MustCompile(`\\([|+?(){}])`)
)

// basicPattern переводит базовые регулярные выражения grep и sed в расширенные.
func basicPattern(p string) string {
	if rxBasicSpecial.MatchString(p) && !strings.Contains(p, `\`) {
		return rxBasicSpecial.ReplaceAllString(p, `\$0`)
	}
	return rxBasicEscaped.ReplaceAllString(p, "$1")
}

func (s *Linux) grep(a []string, in *string) (string, int) {
	o := parseOpts(a, "eAB")
	rest := o.rest
	if e, ok := o.v["e"]; ok {
		rest = append([]string{e}, rest...)
	}
	if len(rest) == 0 {
		throw(2, "usage: grep [-ivnclroE] ШАБЛОН [ФАЙЛ...]\n")
	}
	pat, paths := rest[0], rest[1:]
	if o.f["F"] {
		pat = regexp.QuoteMeta(pat)
	} else if !o.any("E", "P") {
		pat = basicPattern(pat)
	}
	if o.f["w"] {
		pat = `\b(?:` + pat + `)\b`
	}
	rx := compileSafe(pat, iif(o.f["i"], "i", ""))
	errs := ""
	rec := o.any("r", "R")
	type src struct{ shown, path string }
	var files []src
	if len(paths) == 0 && rec {
		paths = []string{"."}
	}
	for _, p := range paths {
		full := s.resolve(p)
		n := s.FS[full]
		if n == nil || !n.dir() {
			files = append(files, src{p, p})
			continue
		}
		if !rec {
			errs += "grep: " + p + ": Is a directory\n"
			continue
		}
		pre := strings.TrimRight(full, "/") + "/"
		for _, f := range s.paths() {
			if strings.HasPrefix(f, pre) && !s.FS[f].dir() {
				files = append(files, src{strings.TrimRight(p, "/") + "/" + f[len(pre):], f})
			}
		}
	}
	var sources []src
	for _, f := range files {
		if e := catch(func() { sources = append(sources, src{f.shown, s.read(f.path, "grep")}) }); e != nil {
			errs += e.text
		}
	}
	if len(paths) == 0 {
		sources = []src{{"(standard input)", s.input(nil, in, "grep")}}
	}
	label := (len(sources) > 1 || rec) && !o.f["h"]
	var out []string
	found := false
	after, before := atoi(o.v["A"]), atoi(o.v["B"])
	for _, f := range sources {
		ls := lines(f.path)
		var hits []int
		for i, ln := range ls {
			if rx.MatchString(clip(ln, maxLine)) != o.f["v"] {
				hits = append(hits, i)
			}
		}
		found = found || len(hits) > 0
		pre := iif(label, f.shown+":", "")
		switch {
		case o.f["l"]:
			if len(hits) > 0 {
				out = append(out, f.shown)
			}
		case o.f["c"]:
			out = append(out, pre+strconv.Itoa(len(hits)))
		case o.f["o"]:
			for _, i := range hits {
				for _, m := range rx.FindAllString(clip(ls[i], maxLine), -1) {
					if m != "" {
						out = append(out, pre+m)
					}
				}
			}
		default:
			show := make([]bool, len(ls))
			for _, i := range hits {
				for k := max(0, i-before); k < min(len(ls), i+after+1); k++ {
					show[k] = true
				}
			}
			for i, ok := range show {
				if ok {
					out = append(out, pre+iif(o.f["n"], strconv.Itoa(i+1)+":", "")+ls[i])
				}
			}
		}
	}
	t := iif(o.f["q"], "", joinLines(out))
	if errs != "" {
		partial(t, errs, 2)
	}
	return t, code(found, 1)
}

var rxSize = regexp.MustCompile(`^([+-]?)(\d+)([ckM]?)$`)

func (s *Linux) find(a []string, _ *string) string {
	start, tests := ".", a
	if len(a) > 0 && !strings.HasPrefix(a[0], "-") {
		start, tests = a[0], a[1:]
	}
	full, _ := s.get(start, "find")
	root := strings.TrimRight(full, "/")
	var checks []func(p string, n *Node) bool
	var exe []string
	del := false
	for k := 0; k < len(tests); {
		t, v := tests[k], ""
		if k+1 < len(tests) {
			v = tests[k+1]
		}
		k += 2
		switch t {
		case "-name", "-iname":
			checks = append(checks, func(p string, _ *Node) bool { return fnmatch(p[strings.LastIndexByte(p, '/')+1:], v, t == "-iname") })
		case "-type":
			checks = append(checks, func(_ string, n *Node) bool { return n.dir() == (v == "d") })
		case "-size":
			m := rxSize.FindStringSubmatch(v)
			if m == nil {
				throw(1, "find: invalid -size type `", v, "'\n")
			}
			lim := atoi(m[2]) * map[string]int{"c": 1, "k": 1024, "M": 1 << 20, "": 512}[m[3]]
			checks = append(checks, func(_ string, n *Node) bool {
				z := len(n.body())
				return m[1] == "+" && z > lim || m[1] == "-" && z < lim || m[1] == "" && z == lim
			})
		case "-empty":
			k--
			checks = append(checks, func(p string, n *Node) bool {
				return !n.dir() && n.body() == "" || n.dir() && len(s.children(p)) == 0
			})
		case "-perm":
			m, err := strconv.ParseInt(v, 8, 32)
			if err != nil {
				throw(1, "find: invalid mode `", v, "'\n")
			}
			checks = append(checks, func(_ string, n *Node) bool { return n.Mode == int(m) })
		case "-maxdepth":
			checks = append(checks, func(p string, _ *Node) bool { return strings.Count(p[min(len(root), len(p)):], "/") <= atoi(v) })
		case "-delete":
			k--
			del = true
		case "-exec":
			end := k - 1
			for end < len(tests) && tests[end] != ";" && tests[end] != "+" {
				end++
			}
			exe, k = tests[k-1:end], end+1
		default:
			throw(1, "find: unknown predicate `", t, "'\n")
		}
	}
	var hits, shown []string
next:
	for _, p := range s.tree(full) {
		for _, c := range checks {
			if !c(p, s.FS[p]) {
				continue next
			}
		}
		hits = append(hits, p)
		if p == full {
			shown = append(shown, start)
		} else {
			shown = append(shown, strings.TrimRight(start, "/")+p[len(root):])
		}
	}
	if del {
		if len(hits) > 0 {
			for i := len(hits) - 1; i >= 0; i-- {
				if s.FS[hits[i]] != nil {
					s.rm([]string{"-r", hits[i]}, nil)
				}
			}
		}
		return ""
	}
	if len(exe) > 0 {
		var b strings.Builder
		for _, p := range shown {
			args := make([]string, len(exe))
			for i, w := range exe {
				args[i] = iif(w == "{}", p, w)
			}
			if s.steps++; s.steps > maxSteps {
				throw(2, "bash: слишком много команд за раз — похоже на бесконечный цикл\n")
			}
			t, _ := s.call(args, "", false)
			b.WriteString(t)
		}
		return b.String()
	}
	return joinLines(shown)
}

func (s *Linux) wc(a []string, in *string) string {
	o := parseOpts(a, "")
	type row struct {
		n    []int
		name string
	}
	var rows []row
	count := func(paths []string, name string) {
		t := s.input(paths, in, "wc")
		all := map[string]int{"l": strings.Count(t, "\n"), "w": len(strings.Fields(t)), "c": len(t)}
		var n []int
		for _, f := range []string{"l", "w", "c"} {
			if o.f[f] || len(o.f) == 0 {
				n = append(n, all[f])
			}
		}
		rows = append(rows, row{n, name})
	}
	if len(o.rest) == 0 {
		count(nil, "")
	}
	for _, p := range o.rest {
		count([]string{p}, p)
	}
	if len(rows) > 1 {
		sum := make([]int, len(rows[0].n))
		for _, r := range rows {
			for i, n := range r.n {
				sum[i] += n
			}
		}
		rows = append(rows, row{sum, "total"})
	}
	out := ""
	for _, r := range rows {
		parts := make([]string, len(r.n))
		for i, n := range r.n {
			if parts[i] = strconv.Itoa(n); len(r.n) > 1 {
				parts[i] = padL(parts[i], 3)
			}
		}
		out += strings.Join(parts, " ") + iif(r.name != "", " "+r.name, "") + "\n"
	}
	return out
}

var (
	rxSortKey = regexp.MustCompile(`^(\d+)(?:,\d+)?([nr]*)`)
	rxNumber  = regexp.MustCompile(`^\s*(-?\d+(?:\.\d+)?)`)
)

func leadNum(s string) float64 {
	if m := rxNumber.FindStringSubmatch(s); m != nil {
		f, _ := strconv.ParseFloat(m[1], 64)
		return f
	}
	return 0
}

func fields(ln string, o *opts, k string) []string {
	if d, ok := o.v[k]; ok {
		if d == "" {
			throw(1, "empty field separator\n")
		}
		return strings.Split(ln, d)
	}
	return strings.Fields(ln)
}

func (s *Linux) sort(a []string, in *string) string {
	o := parseOpts(a, "kto")
	ls := lines(s.input(o.rest, in, "sort"))
	m := rxSortKey.FindStringSubmatch(o.v["k"])
	num, rev := o.any("n", "h"), o.f["r"]
	if m != nil {
		num, rev = num || strings.Contains(m[2], "n"), rev || strings.Contains(m[2], "r")
	}
	type kv struct {
		k  string
		n  float64
		ln string
	}
	xs := make([]kv, len(ls))
	for i, ln := range ls {
		k := ln
		if m != nil {
			k = ""
			if p, f := fields(ln, o, "t"), atoi(m[1]); f >= 1 && len(p) >= f {
				k = p[f-1]
			}
		}
		xs[i] = kv{k, 0, ln}
		if num {
			xs[i].n = leadNum(k)
		}
	}
	less := func(x, y kv) bool {
		if num {
			return x.n < y.n
		}
		return x.k < y.k
	}
	sort.SliceStable(xs, func(i, j int) bool {
		if rev {
			return less(xs[j], xs[i])
		}
		return less(xs[i], xs[j])
	})
	var out []string
	seen := map[string]bool{}
	for _, x := range xs {
		if o.f["u"] && seen[x.ln] {
			continue
		}
		seen[x.ln] = true
		out = append(out, x.ln)
	}
	return joinLines(out)
}

func (s *Linux) uniq(a []string, in *string) string {
	o := parseOpts(a, "")
	type g struct {
		n  int
		ln string
	}
	var gs []g
	for _, ln := range lines(s.input(o.rest, in, "uniq")) {
		if len(gs) > 0 && gs[len(gs)-1].ln == ln {
			gs[len(gs)-1].n++
		} else {
			gs = append(gs, g{1, ln})
		}
	}
	out := ""
	for _, x := range gs {
		if o.f["d"] && x.n < 2 {
			continue
		}
		out += iif(o.f["c"], fmt.Sprintf("%7d ", x.n), "") + x.ln + "\n"
	}
	return out
}

var rxRange = regexp.MustCompile(`^(\d*)-?(\d*)$`)

func (s *Linux) cut(a []string, in *string) string {
	o := parseOpts(a, "dfc")
	spec := o.v["f"]
	if spec == "" {
		spec = o.v["c"]
	}
	if spec == "" {
		throw(1, "cut: you must specify a list of bytes, characters, or fields\n")
	}
	var want [][2]int
	for _, p := range strings.Split(spec, ",") {
		m := rxRange.FindStringSubmatch(p)
		if m == nil || p == "" || p == "-" {
			throw(1, "cut: invalid field value '", p, "'\n")
		}
		lo := 1
		if m[1] != "" {
			lo = atoi(m[1])
		}
		hi := lo
		if strings.Contains(p, "-") {
			if hi = 1_000_000; m[2] != "" {
				hi = atoi(m[2])
			}
		}
		want = append(want, [2]int{lo, hi})
	}
	d, ok := o.v["d"]
	if !ok {
		d = "\t"
	}
	_, chars := o.v["c"]
	var b strings.Builder
	for _, ln := range lines(s.input(o.rest, in, "cut")) {
		var cells []string
		if chars {
			cells = strings.Split(ln, "")
		} else if d == "" || !strings.Contains(ln, d) {
			b.WriteString(ln + "\n")
			continue
		} else {
			cells = strings.Split(ln, d)
		}
		var pick []string
		for i, c := range cells {
			for _, w := range want {
				if w[0] <= i+1 && i+1 <= w[1] {
					pick = append(pick, c)
					break
				}
			}
		}
		b.WriteString(strings.Join(pick, iif(chars, "", d)) + "\n")
	}
	return b.String()
}

func trSet(x string) []rune {
	x = strings.NewReplacer("[:lower:]", "a-z", "[:upper:]", "A-Z", "[:space:]", " \n\t", `\n`, "\n", `\t`, "\t").Replace(x)
	r := []rune(x)
	var out []rune
	for i := 0; i < len(r); i++ {
		if i+2 < len(r) && r[i+1] == '-' && r[i+2]-r[i] < 2000 {
			for c := r[i]; c <= r[i+2]; c++ {
				out = append(out, c)
			}
			i += 2
			continue
		}
		out = append(out, r[i])
	}
	return out
}

func (s *Linux) tr(a []string, in *string) string {
	o := parseOpts(a, "")
	t := s.input(nil, in, "tr")
	if len(o.rest) == 0 {
		throw(1, "tr: missing operand\n")
	}
	src := trSet(o.rest[0])
	at := map[rune]int{}
	for i, c := range src {
		at[c] = i
	}
	var b strings.Builder
	switch {
	case o.f["d"]:
		for _, c := range t {
			if _, ok := at[c]; !ok {
				b.WriteRune(c)
			}
		}
		return b.String()
	case o.f["s"] && len(o.rest) == 1:
		var prev rune = -1
		for _, c := range t {
			if _, ok := at[c]; ok && c == prev {
				continue
			}
			prev = c
			b.WriteRune(c)
		}
		return b.String()
	case len(o.rest) < 2:
		throw(1, "tr: missing operand after '", o.rest[0], "'\n")
	}
	dst := trSet(o.rest[1])
	if len(dst) == 0 {
		return t
	}
	for _, c := range t {
		if i, ok := at[c]; ok {
			c = dst[min(i, len(dst)-1)]
		}
		b.WriteRune(c)
	}
	return b.String()
}

type sedStep struct {
	lo, hi, rx   string
	op           byte // s, p, d
	from, to, fl string
}

var rxSedAddr = regexp.MustCompile(`^\s*(?:(\d+)(?:,(\d+|\$))?|/((?:\\.|[^/])*)/)?\s*`)

func parseSed(cmd string) (st sedStep, ok bool) {
	m := rxSedAddr.FindStringSubmatch(cmd)
	st.lo, st.hi, st.rx = m[1], m[2], m[3]
	if m[3] == "" && strings.Contains(m[0], "//") {
		st.rx = "(?:)"
	}
	rest := strings.TrimSpace(cmd[len(m[0]):])
	if rest == "p" || rest == "d" {
		st.op = rest[0]
		return st, true
	}
	if len(rest) < 4 || rest[0] != 's' {
		return st, false
	}
	r := []rune(rest)
	d := r[1]
	var parts []string
	cur := ""
	for i := 2; i < len(r); i++ {
		if r[i] == '\\' && i+1 < len(r) {
			cur += string(r[i : i+2])
			i++
			continue
		}
		if r[i] == d && len(parts) < 2 {
			parts = append(parts, cur)
			cur = ""
			continue
		}
		cur += string(r[i])
	}
	if len(parts) != 2 || strings.Trim(cur, "gI") != "" {
		return st, false
	}
	st.op, st.from, st.to, st.fl = 's', parts[0], parts[1], cur
	return st, true
}

func (s *Linux) sed(a []string, in *string) string {
	o := parseOpts(a, "e")
	rest := o.rest
	prog, ok := o.v["e"]
	if !ok {
		if len(rest) == 0 {
			throw(1, "sed: no script\n")
		}
		prog, rest = rest[0], rest[1:]
	}
	cmds := []string{prog}
	if !strings.HasPrefix(prog, "s") {
		cmds = strings.Split(prog, ";")
	}
	var steps []sedStep
	for _, c := range cmds {
		st, ok := parseSed(c)
		if !ok {
			throw(1, "sed: непонятная команда: ", c, " (в тренажёре: s/что/чем/g, 2d, /шаблон/d, -n '1,3p')\n")
		}
		steps = append(steps, st)
	}
	run := func(t string) string {
		ls := lines(t)
		var out []string
		for i, ln := range ls {
			n, dead := i+1, false
			for _, st := range steps {
				if st.rx != "" && !compileSafe(st.rx, "").MatchString(clip(ln, maxLine)) {
					continue
				}
				if st.lo != "" {
					hi := atoi(st.lo)
					if st.hi == "$" {
						hi = len(ls)
					} else if st.hi != "" {
						hi = atoi(st.hi)
					}
					if n < atoi(st.lo) || n > hi {
						continue
					}
				}
				if st.op == 'd' {
					dead = true
					break
				}
				if st.op == 'p' {
					out = append(out, ln)
					continue
				}
				from := strings.ReplaceAll(st.from, `\/`, "/")
				if !o.f["E"] {
					from = rxBasicEscaped.ReplaceAllString(from, "$1")
				}
				to := strings.ReplaceAll(regexp.MustCompile(`\\&|&`).ReplaceAllStringFunc(st.to, func(x string) string {
					return iif(x == "&", `\g<0>`, x)
				}), `\/`, "/")
				head := clip(ln, maxLine)
				ln = clip(substitute(compileSafe(from, iif(strings.Contains(st.fl, "I"), "i", "")), head, to, strings.Contains(st.fl, "g")), maxFile) + ln[len(head):]
			}
			if !o.f["n"] && !dead {
				out = append(out, ln)
			}
		}
		return joinLines(out)
	}
	if !o.f["i"] {
		return run(s.input(rest, in, "sed"))
	}
	for _, p := range rest {
		s.write(p, run(s.input([]string{p}, in, "sed")), false, "sed")
	}
	return ""
}

func (s *Linux) mkdir(a []string, _ *string) string {
	o := parseOpts(a, "")
	if len(o.rest) == 0 {
		throw(1, "mkdir: missing operand\n")
	}
	for _, p := range o.rest {
		full := s.resolve(p)
		if n := s.FS[full]; n != nil {
			if o.f["p"] && n.dir() {
				continue
			}
			throw(1, "mkdir: cannot create directory '", p, "': File exists\n")
		}
		chain := []string{full}
		for o.f["p"] {
			up := dirOf(chain[0])
			if s.FS[up] != nil {
				break
			}
			chain = append([]string{up}, chain...)
		}
		for _, d := range chain {
			s.parent(d, p, "mkdir")
			s.put(d, dirNode(0o755, s.own()...))
		}
	}
	return ""
}

func (s *Linux) rmdir(a []string, _ *string) string {
	for _, p := range a {
		full, n := s.get(p, "rmdir")
		if !n.dir() {
			throw(1, "rmdir: failed to remove '", p, "': Not a directory\n")
		}
		if len(s.children(full)) > 0 {
			throw(1, "rmdir: failed to remove '", p, "': Directory not empty\n")
		}
		s.parent(full, p, "rmdir")
		delete(s.FS, full)
	}
	return ""
}

func (s *Linux) copyTo(who string, a []string, rec, move bool) {
	if len(a) < 2 {
		throw(1, who, ": missing destination file operand\n")
	}
	srcs, dst := a[:len(a)-1], a[len(a)-1]
	if d := s.FS[s.resolve(dst)]; len(srcs) > 1 && (d == nil || !d.dir()) {
		throw(1, who, ": target '", dst, "': No such file or directory\n")
	}
	for _, p := range srcs {
		full, n := s.get(p, who)
		if n.dir() && !rec {
			throw(1, who, ": -r not specified; omitting directory '", p, "'\n")
		}
		if !n.dir() && !s.can(n, 4) {
			throw(1, who, ": cannot open '", p, "' for reading: Permission denied\n")
		}
		to := s.resolve(dst)
		if d := s.FS[to]; d != nil && d.dir() {
			to = strings.TrimRight(to, "/") + "/" + baseOf(full)
		}
		if to == full || strings.HasPrefix(to, full+"/") {
			throw(1, who, ": '", p, "' and '", dst, "' are the same file\n")
		}
		s.parent(to, dst, who)
		if d := s.FS[to]; d != nil && !s.can(d, 2) {
			throw(1, who, ": cannot create regular file '", dst, "': Permission denied\n")
		}
		if move {
			s.parent(full, p, who)
		}
		for _, f := range s.tree(full) {
			c := s.FS[f].copy()
			if !move {
				own := s.own()
				c.Owner, c.Group = own[0], own[1]
			}
			s.put(to+f[len(full):], c)
			if move {
				delete(s.FS, f)
			}
		}
	}
}

func (s *Linux) rm(a []string, _ *string) string {
	o := parseOpts(a, "")
	if len(o.rest) == 0 && !o.f["f"] {
		throw(1, "rm: missing operand\n")
	}
	for _, p := range o.rest {
		full := s.resolve(p)
		n := s.FS[full]
		if n == nil {
			if o.f["f"] {
				continue
			}
			throw(1, "rm: cannot remove '", p, "': No such file or directory\n")
		}
		if full == "/" {
			throw(1, "rm: it is dangerous to operate recursively on '/'\n")
		}
		if n.dir() && !o.any("r", "R") {
			throw(1, "rm: cannot remove '", p, "': Is a directory\n")
		}
		s.parent(full, p, "rm")
		for _, f := range s.tree(full) {
			delete(s.FS, f)
		}
	}
	return ""
}

var (
	rxOctal = regexp.MustCompile(`^[0-7]{3,4}$`)
	rxMode  = regexp.MustCompile(`^([ugoa]*)([+=-])([rwx]*)$`)
)

func dropR(a []string) (rest []string, rec bool) {
	for _, x := range a {
		if x == "-R" {
			rec = true
		} else {
			rest = append(rest, x)
		}
	}
	return
}

func (s *Linux) chmod(a []string, _ *string) string {
	rest, rec := dropR(a)
	if len(rest) < 2 {
		throw(1, "chmod: missing operand\n")
	}
	mode := rest[0]
	for _, p := range rest[1:] {
		full, n := s.get(p, "chmod")
		if n.Owner != "orion" && !s.root {
			throw(1, "chmod: changing permissions of '", p, "': Operation not permitted\n")
		}
		fs := []string{full}
		if rec {
			fs = s.tree(full)
		}
		for _, f := range fs {
			cur := s.FS[f]
			if rxOctal.MatchString(mode) {
				m, _ := strconv.ParseInt(mode[len(mode)-3:], 8, 32)
				cur.Mode = int(m)
				continue
			}
			for _, part := range strings.Split(mode, ",") {
				m := rxMode.FindStringSubmatch(part)
				if m == nil {
					throw(1, "chmod: invalid mode: '", mode, "'\n")
				}
				bits := 0
				for _, c := range m[3] {
					bits |= map[rune]int{'r': 4, 'w': 2, 'x': 1}[c]
				}
				who := m[1]
				if who == "" || strings.Contains(who, "a") {
					who = "ugo"
				}
				for _, w := range who {
					sh := map[rune]int{'u': 6, 'g': 3, 'o': 0}[w]
					v := cur.Mode >> sh & 7
					switch m[2] {
					case "+":
						v |= bits
					case "-":
						v &^= bits
					default:
						v = bits
					}
					cur.Mode = cur.Mode&^(7<<sh) | v<<sh
				}
			}
		}
	}
	return ""
}

func (s *Linux) chown(a []string, _ *string) string {
	rest, rec := dropR(a)
	if len(rest) < 2 {
		throw(1, "chown: missing operand\n")
	}
	for _, p := range rest[1:] {
		full, _ := s.get(p, "chown")
		if !s.root {
			throw(1, "chown: changing ownership of '", p, "': Operation not permitted\n")
		}
		owner, group, _ := strings.Cut(rest[0], ":")
		fs := []string{full}
		if rec {
			fs = s.tree(full)
		}
		for _, f := range fs {
			if owner != "" {
				s.FS[f].Owner = owner
			}
			if group != "" {
				s.FS[f].Group = group
			}
		}
	}
	return ""
}

func (s *Linux) ps(a []string, _ *string) string {
	full := false
	for _, x := range a {
		full = full || strings.Contains(x, "aux") || strings.Contains(strings.Trim(x, "-"), "e")
	}
	var rows []string
	for _, pid := range sortedPids(s.Procs) {
		r := s.Procs[pid]
		if full || pid == 1234 {
			rows = append(rows, fmt.Sprintf("%-8s %5d %5s %5s  %s", r[0], pid, r[1], r[2], r[3]))
		}
	}
	return "USER       PID  %CPU  %MEM  COMMAND\n" + strings.Join(rows, "\n") + "\n"
}

func (s *Linux) pgrep(a []string, _ *string) (string, int) {
	o := parseOpts(a, "")
	out := ""
	if len(o.rest) > 0 {
		rx := compileSafe(o.rest[0], "")
		for _, p := range sortedPids(s.Procs) {
			if r := s.Procs[p]; rx.MatchString(r[3]) {
				out += strconv.Itoa(p) + iif(o.any("a", "l"), " "+r[3], "") + "\n"
			}
		}
	}
	return out, code(out != "", 1)
}

func (s *Linux) kill(a []string, _ *string) string {
	var pids []string
	for i, x := range a {
		if isDigits(x) && !(i > 0 && a[i-1] == "-s") {
			pids = append(pids, x)
		}
	}
	if len(pids) == 0 {
		throw(1, "kill: usage: kill [-s sigspec | -n signum | -sigspec] pid ...\n")
	}
	for _, x := range pids {
		p := atoi(x)
		r, ok := s.Procs[p]
		if !ok {
			throw(1, "bash: kill: (", strconv.Itoa(p), ") - No such process\n")
		}
		if r[0] != "orion" && !s.root {
			throw(1, "bash: kill: (", strconv.Itoa(p), ") - Operation not permitted\n")
		}
		if !strings.Contains(r[3], "runaway") || hasAny(a, "-9", "-KILL", "-SIGKILL") {
			delete(s.Procs, p)
		}
	}
	return ""
}

func (s *Linux) pkill(a []string, _ *string) (string, int) {
	var flags, pat, hits []string
	for _, x := range a {
		if !strings.HasPrefix(x, "-") {
			pat = append(pat, x)
		} else if x != "-f" {
			flags = append(flags, x)
		}
	}
	if len(pat) > 0 {
		rx := compileSafe(pat[0], "")
		for _, p := range sortedPids(s.Procs) {
			if r := s.Procs[p]; r[0] == "orion" && rx.MatchString(r[3]) {
				hits = append(hits, strconv.Itoa(p))
			}
		}
	}
	if len(hits) == 0 {
		return "", 1
	}
	return s.kill(append(flags, hits...), nil), 0
}

func (s *Linux) systemctl(a []string, _ *string) (string, int) {
	var w []string
	for _, x := range a {
		if !strings.HasPrefix(x, "-") {
			w = append(w, x)
		}
	}
	verb := ""
	if len(w) > 0 {
		verb = w[0]
	}
	if verb == "" || verb == "list-units" {
		out := "UNIT              LOAD   ACTIVE   SUB\n"
		for _, n := range s.unitKeys {
			st := s.Units[n]
			out += fmt.Sprintf("%-17s loaded %-8s %s\n", n+".service", st[0], iif(st[0] == "active", "running", "dead"))
		}
		return out, 0
	}
	if verb == "daemon-reload" {
		return "", 0
	}
	if len(w) < 2 {
		throw(1, "Too few arguments.\n")
	}
	unit := strings.TrimSuffix(w[1], ".service")
	st := s.Units[unit]
	if st == nil {
		throw(4, "Unit ", unit, ".service could not be found.\n")
	}
	switch verb {
	case "status":
		live := st[0] == "active"
		return iif(live, "●", "○") + " " + unit + ".service - Stamina " + unit + " module\n     Loaded: loaded (/etc/systemd/system/" +
			unit + ".service; " + st[1] + ")\n     Active: " + iif(live, "active (running)", "inactive (dead)") + "\n", code(live, 3)
	case "is-active":
		return st[0] + "\n", code(st[0] == "active", 3)
	case "is-enabled":
		return st[1] + "\n", code(st[1] == "enabled", 3)
	case "start", "stop", "restart", "reload", "enable", "disable":
	default:
		throw(1, "Unknown command verb ", verb, ".\n")
	}
	if !s.root {
		throw(1, "Failed to ", verb, " ", unit, ".service: Access denied (нужны права root: sudo)\n")
	}
	now := has(a, "--now")
	switch {
	case verb == "start" || verb == "restart" || verb == "reload" || verb == "enable" && now:
		st[0] = "active"
	case verb == "stop" || verb == "disable" && now:
		st[0] = "inactive"
	}
	if verb == "enable" || verb == "disable" {
		st[1] = verb + "d"
	}
	return "", 0
}

func (s *Linux) crontab(a []string, in *string) string {
	if len(a) > 0 && a[0] == "-" {
		s.Crontab = nil
		if in == nil {
			return ""
		}
		for _, x := range lines(*in) {
			if strings.TrimSpace(x) == "" {
				continue
			}
			if !strings.HasPrefix(x, "#") && len(strings.Fields(x)) < 6 {
				s.Crontab = nil
				throw(1, "crontab: ошибка в строке «", x, "»: нужно пять полей времени и команда\n")
			}
			s.Crontab = append(s.Crontab, x)
		}
		return ""
	}
	switch {
	case len(a) == 0 || has(a, "-l"):
		if len(s.Crontab) == 0 {
			return "no crontab for orion\n"
		}
		return joinLines(s.Crontab)
	case has(a, "-r"):
		s.Crontab = nil
		return ""
	}
	return s.legacy("crontab", a, "")
}

func (s *Linux) test(a []string, _ *string) (string, int) {
	ok := false
	switch {
	case len(a) == 2 && has([]string{"-f", "-d", "-e", "-z", "-n", "-x"}, a[0]):
		n := s.FS[s.resolve(a[1])]
		switch a[0] {
		case "-f":
			ok = n != nil && !n.dir()
		case "-d":
			ok = n != nil && n.dir()
		case "-e":
			ok = n != nil
		case "-z":
			ok = a[1] == ""
		case "-n":
			ok = a[1] != ""
		case "-x":
			ok = n != nil && n.Mode&0o111 != 0
		}
	case len(a) == 3:
		x, op, y := a[0], a[1], a[2]
		n, e1 := strconv.Atoi(strings.TrimSpace(x))
		m, e2 := strconv.Atoi(strings.TrimSpace(y))
		bad := e1 != nil || e2 != nil
		switch op {
		case "=", "==":
			ok, bad = x == y, false
		case "!=":
			ok, bad = x != y, false
		case "-eq":
			ok = n == m
		case "-ne":
			ok = n != m
		case "-gt":
			ok = n > m
		case "-lt":
			ok = n < m
		case "-ge":
			ok = n >= m
		case "-le":
			ok = n <= m
		default:
			bad = true
		}
		if bad {
			throw(2, "bash: [: ", x, " ", op, " ", y, ": неверное сравнение\n")
		}
	default:
		ok = len(a) == 1 && a[0] != ""
	}
	return "", code(ok, 1)
}

func (s *Linux) du(a []string, _ *string) string {
	o := parseOpts(a, "")
	paths := o.rest
	if len(paths) == 0 {
		paths = []string{"."}
	}
	out := ""
	for _, p := range paths {
		full, _ := s.get(p, "du")
		size := 0
		for _, f := range s.tree(full) {
			size += len(s.FS[f].body()) + 4096
		}
		if o.f["h"] {
			out += fmt.Sprintf("%.0fK\t%s\n", float64(size)/1024, p)
		} else {
			out += fmt.Sprintf("%d\t%s\n", size/1024, p)
		}
	}
	return out
}

func (s *Linux) diff(a []string, _ *string) (string, int) {
	p := parseOpts(a, "").rest
	if len(p) < 2 {
		throw(2, "diff: missing operand\n")
	}
	x, y := lines(s.read(p[0], "diff")), lines(s.read(p[1], "diff"))
	out := ""
	for _, l := range x {
		if !has(y, l) {
			out += "< " + l + "\n"
		}
	}
	for _, l := range y {
		if !has(x, l) {
			out += "> " + l + "\n"
		}
	}
	return out, code(strings.Join(x, "\n") == strings.Join(y, "\n"), 1)
}

func (s *Linux) tar(a []string, _ *string) string {
	if len(a) > 0 && !strings.HasPrefix(a[0], "-") {
		a[0] = "-" + a[0]
	}
	o := parseOpts(a, "fC")
	name := o.v["f"]
	if name == "" || !o.any("c", "x", "t") {
		throw(2, "tar: нужен режим (-c создать, -x распаковать, -t показать) и имя архива -f\n")
	}
	full := s.resolve(name)
	c, hasC := o.v["C"]
	if !hasC {
		c = "."
	}
	list := func(m map[string]*Node) string {
		var ks []string
		for k := range m {
			ks = append(ks, k)
		}
		sort.Strings(ks)
		return joinLines(ks)
	}
	base := strings.TrimRight(s.resolve(c), "/")
	if o.f["c"] {
		if len(o.rest) == 0 {
			throw(2, "tar: Cowardly refusing to create an empty archive\n")
		}
		files := map[string]*Node{}
		for _, p := range o.rest {
			src, _ := s.get(p, "tar")
			at := src
			if !strings.HasPrefix(p, "/") {
				at = src[min(len(base)+1, len(src)):]
			}
			for _, f := range s.tree(src) {
				files[strings.TrimLeft(at+f[len(src):], "/")] = s.FS[f].copy()
			}
		}
		s.write(name, "", false, "tar")
		s.Archives[full] = files
		return iif(o.f["v"], list(files), "")
	}
	s.get(name, "tar")
	files := s.Archives[full]
	if o.f["t"] {
		return list(files)
	}
	if n := s.FS[s.resolve(c)]; n == nil {
		throw(2, "tar: ", c, ": Cannot open: No such file or directory\n")
	}
	for f, n := range files {
		parts := strings.Split(f, "/")
		for k := 1; k < len(parts); k++ {
			if d := base + "/" + strings.Join(parts[:k], "/"); s.FS[d] == nil {
				s.put(d, dirNode(0o755))
			}
		}
		s.put(base+"/"+f, n.copy())
	}
	return iif(o.f["v"], list(files), "")
}
