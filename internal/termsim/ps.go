package termsim

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/term"
)

type psCall struct {
	p     *omap[any]
	pos   []any
	d     []any
	piped bool
}

// arg ищет параметр по имени или началу имени, затем берёт позиционный.
func (c *psCall) arg(at int, names ...string) any {
	for _, n := range names {
		for _, k := range c.p.keys {
			if len(k) >= 2 && strings.HasPrefix(n, k) {
				return c.p.m[k]
			}
		}
	}
	if len(c.pos) > at {
		return c.pos[at]
	}
	return nil
}

func (c *psCall) argOr(def any, names ...string) any {
	if v := c.arg(0, names...); v != nil {
		return v
	}
	return def
}

// PowerShell — учебный PowerShell: по конвейеру идут объекты.
type PowerShell struct {
	base     *term.FakeTerminal
	cwd      string
	vars     *omap[any]
	env      *omap[string]
	procs    []*psObj
	services []*psObj
	files    *omap[*string]
	Calls    []string
	steps    int
	depth    int
	errs     []string
}

func sp(s string) *string { return &s }

// NewPowerShell создаёт чистый стенд.
func NewPowerShell() *PowerShell {
	s := &PowerShell{base: term.NewFakeTerminal(), cwd: `C:\ship`, vars: newMap[any](), env: newMap[string](), files: newMap[*string]()}
	for _, kv := range [][2]any{{"pilot", "orion"}, {"mission", "patrol"}, {"pid", int64(1234)}, {"true", true}, {"false", false},
		{"null", nil}, {"home", `C:\Users\orion`}, {"pwd", `C:\ship`}} {
		s.vars.set(kv[0].(string), kv[1])
	}
	for _, kv := range [][2]string{{"USERNAME", "orion"}, {"COMPUTERNAME", "SHIP"}, {"SHIP_MODE", "patrol"}, {"LOG_LEVEL", "info"}, {"TEMP", `C:\Temp`}} {
		s.env.set(kv[0], kv[1])
	}
	for _, x := range []struct {
		id  int64
		n   string
		cpu float64
		w   int64
	}{{1234, "pwsh", 0.03, 95}, {5678, "svchost", 0.11, 42}, {2048, "docker", 0.42, 310}, {3100, "orion", 8.1, 128},
		{3777, "runaway", 97.5, 840}, {4200, "chrome", 12.4, 620}, {4201, "chrome", 3.2, 410}} {
		s.procs = append(s.procs, obj("Process", "Id", x.id, "ProcessName", x.n, "CPU", x.cpu, "WS", x.w<<20))
	}
	for _, x := range [][4]string{{"docker", "Running", "Docker Engine", "Automatic"}, {"Spooler", "Running", "Print Spooler", "Automatic"},
		{"sshd", "Stopped", "OpenSSH SSH Server", "Manual"}, {"ship-radio", "Stopped", "Ship Radio", "Automatic"},
		{"orion", "Running", "Orion Core", "Automatic"}} {
		s.services = append(s.services, obj("Service", "Status", x[1], "Name", x[0], "DisplayName", x[2], "StartType", x[3]))
	}
	log := strings.Join(term.FileContents()["/var/log/app.log"], "\n") + "\n"
	for _, f := range []struct {
		p string
		t *string
	}{{`C:`, nil}, {`C:\ship`, nil}, {`C:\ship\logs`, nil}, {`C:\Temp`, nil}, {`C:\Users`, nil}, {`C:\Users\orion`, nil},
		{`C:\ship\app.log`, &log}, {`C:\ship\notes.md`, sp("# Заметки\nTODO: карта\n")},
		{`C:\ship\docker-compose.yml`, sp("services:\n  orion:\n    image: ship/orion\n")},
		{`C:\ship\crew.csv`, sp("Name,Role,Salary\nAda,captain,9500\nBoris,engineer,6200\nChen,pilot,7100\nHana,captain,8600\n")},
		{`C:\ship\config.json`, sp(`{"name": "Orion", "port": 8080, "modules": ["lab", "radar"]}` + "\n")},
		{`C:\ship\tmp`, nil}, {`C:\ship\tmp\old.txt`, sp("старое\n")},
		{`C:\ship\logs\radio.log`, sp("ok\nERROR timeout\nok\n")}, {`C:\ship\logs\base.log`, sp("ERROR disk\nERROR disk\n")}} {
		s.files.set(f.p, f.t)
	}
	return s
}

// Execute выполняет строку и возвращает вывод и код.
func (s *PowerShell) Execute(cmd string) (string, int) {
	line := strings.TrimSpace(cmd)
	s.Calls = append(s.Calls, line)
	s.steps, s.depth, s.errs = 0, 0, nil
	out, code := "", 0
	if e := catch(func() { out = s.show(s.runText(line)) }); e != nil {
		out, code = e.text, 1
	}
	for _, e := range s.errs {
		out += e + "\n"
		code = 1
	}
	return clip(out, 20000), code
}

func (s *PowerShell) step() {
	if s.steps++; s.steps > psMaxSteps {
		fail("Слишком много шагов — похоже на бесконечный цикл")
	}
}

func (s *PowerShell) runText(t string) []any {
	if s.depth++; s.depth > 60 {
		fail("Слишком глубокая вложенность")
	}
	defer func() { s.depth-- }()
	return (&psParser{sim: s, text: t, t: psLex(t)}).program()
}

func (s *PowerShell) assign(token string, v any, add bool) {
	name := strings.Trim(token[1:], "{}")
	if add {
		switch old := s.get(token).(type) {
		case []any:
			v = append(append([]any{}, old...), psList(v)...)
		case string:
			v = old + textOf(v)
		default:
			v = arith("+", number(old), number(v))
		}
	}
	psSized(v)
	if low := strings.ToLower(name); strings.HasPrefix(low, "env:") {
		s.env.set(strings.ToUpper(name[4:]), textOf(v))
	} else {
		s.vars.set(low, v)
	}
}

func (s *PowerShell) get(token string) any {
	name := strings.ToLower(strings.Trim(token[1:], "{}"))
	if strings.HasPrefix(name, "env:") {
		if v, ok := s.env.m[strings.ToUpper(name[4:])]; ok {
			return v
		}
		return nil
	}
	switch name {
	case "psversiontable":
		return obj("Hashtable", "PSVersion", "7.4.1", "PSEdition", "Core", "OS", "Windows 11")
	case "pwd":
		return s.cwd
	}
	return s.vars.m[name]
}

var rxInterp = regexp.MustCompile(`(?i)^\$(?:env:[\p{L}\p{N}_]+|\{[\p{L}\p{N}_]+\}|[\p{L}\p{N}_]+)`)

func (s *PowerShell) interpolate(t string) string {
	var b strings.Builder
	for i := 0; i < len(t); {
		switch {
		case t[i] == '`' && i+1 < len(t):
			switch t[i+1] {
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			default:
				b.WriteByte(t[i+1])
			}
			i += 2
		case strings.HasPrefix(t[i:], "$("):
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
			b.WriteString(textOf(s.runText(t[i+2 : max(i+2, j-1)])))
			i = j
		default:
			if m := rxInterp.FindString(t[i:]); m != "" {
				b.WriteString(textOf(s.get(m)))
				i += len(m)
			} else {
				b.WriteByte(t[i])
				i++
			}
		}
		if b.Len() > psMaxSize*2 {
			fail("Значение слишком большое для тренажёра")
		}
	}
	return strings.ReplaceAll(b.String(), `""`, `"`)
}

func (s *PowerShell) callBlock(b psBlock, item any) []any {
	old := s.vars.m["_"]
	s.vars.set("_", item)
	defer func() { s.vars.set("_", old) }()
	return s.runText(string(b))
}

// ─── пути ───

var rxDrive = regexp.MustCompile(`^[A-Za-z]:`)

func (s *PowerShell) path(v any) string {
	p := strings.TrimRight(strings.ReplaceAll(textOf(v), "/", `\`), `\`)
	if strings.HasPrefix(p, "~") {
		p = `C:\Users\orion` + p[1:]
	}
	if !rxDrive.MatchString(p) {
		if strings.HasPrefix(p, `\`) {
			p = "C:" + p
		} else {
			p = s.cwd + `\` + p
		}
	}
	var parts []string
	for _, x := range strings.Split(p, `\`) {
		if x == ".." {
			if len(parts) > 1 {
				parts = parts[:len(parts)-1]
			}
		} else if x != "" && x != "." {
			parts = append(parts, x)
		}
	}
	full := strings.Join(parts, `\`)
	for _, f := range s.files.keys {
		if strings.EqualFold(f, full) {
			return f
		}
	}
	return full
}

func (s *PowerShell) needPath(v any) string {
	full := s.path(v)
	if !s.files.has(full) {
		fail("Cannot find path '", full, "' because it does not exist.")
	}
	return full
}

func (s *PowerShell) expand(v any) []string {
	full := s.path(v)
	if !strings.ContainsAny(full, "*?") {
		return []string{s.needPath(v)}
	}
	var out []string
	for _, f := range s.files.keys {
		if strings.Count(f, `\`) == strings.Count(full, `\`) && fnmatch(f, full, true) {
			out = append(out, f)
		}
	}
	return out
}

func winSplit(p string) (dir, name string) {
	i := strings.LastIndexByte(p, '\\')
	if i < 0 {
		return "", p
	}
	return p[:i], p[i+1:]
}

// notDir — путь отсутствует или это файл.
func (s *PowerShell) notDir(p string) bool {
	t, ok := s.files.m[p]
	return !ok || t != nil
}

func (s *PowerShell) write(p any, text string, add bool) {
	full := s.path(p)
	up, _ := winSplit(full)
	if s.notDir(up) {
		fail("Could not find a part of the path '", full, "'.")
	}
	old, ok := s.files.m[full]
	if ok && old == nil {
		fail("Access to the path '", full, "' is denied. Это папка.")
	}
	if len(s.files.keys) > 300 {
		fail("В учебной системе слишком много файлов")
	}
	if add && old != nil {
		text = *old + text
	}
	s.files.set(full, sp(clip(text, 100_000)))
}

func (s *PowerShell) fileObj(full string) *psObj {
	t := s.files.m[full]
	_, name := winSplit(full)
	ext := ""
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		ext = name[i:]
	}
	typ, mode := "File", "-a---"
	var size any
	if t == nil {
		typ, mode = "Directory", "d----"
	} else {
		size = int64(len(*t))
	}
	return obj(typ, "Mode", mode, "LastWriteTime", "21.11.2026 10:00", "Length", size, "Name", name, "FullName", full,
		"Extension", ext, "BaseName", name[:len(name)-len(ext)])
}

func (s *PowerShell) kids(f string) []string {
	var out []string
	for _, x := range s.files.keys {
		if strings.HasPrefix(x, f+`\`) {
			out = append(out, x)
		}
	}
	return out
}

// ─── команды ───

var psCmds map[string]func(s *PowerShell, c *psCall) []any

func (s *PowerShell) command(name string, c *psCall, shown string) []any {
	s.step()
	if f := psCmds[name]; f != nil {
		return f(s, c)
	}
	if name == "invoke-webrequest" || name == "invoke-restmethod" {
		return []any{"hello from ship/lab"}
	}
	if !strings.Contains(name, "-") {
		fail("The term '", shown, "' is not recognized as a name of a cmdlet, function, script file, or executable program.")
	}
	args := make([]string, len(c.pos))
	for i, x := range c.pos {
		args[i] = textOf(x)
	}
	t := s.base.LegacyPS(name, args, s.cwd)
	if strings.HasPrefix(t, "Запрос принят") {
		fail("The term '", shown, "' is not recognized as a name of a cmdlet. Список команд: Get-Command")
	}
	return []any{strings.TrimRight(t, "\n")}
}

func objs(xs []*psObj) []any {
	out := make([]any, len(xs))
	for i, x := range xs {
		out[i] = x
	}
	return out
}

func (s *PowerShell) pick(items []*psObj, names any, key, what string) []*psObj {
	var out []*psObj
	for _, n := range psList(names) {
		t := textOf(n)
		hits := 0
		for _, x := range items {
			if fnmatch(textOf(x.prop(key)), t, true) {
				hits++
				dup := false
				for _, y := range out {
					dup = dup || x == y
				}
				if !dup {
					out = append(out, x)
				}
			}
		}
		if hits == 0 && !strings.ContainsAny(t, "*?") {
			s.errs = append(s.errs, "Cannot find a "+what+" with the name \""+t+"\". Verify the "+what+" name and call the cmdlet again.")
		}
	}
	return out
}

func (s *PowerShell) getProcess(c *psCall) []*psObj {
	if id, ok := c.p.m["id"]; ok {
		var out []*psObj
		ids := psList(id)
		for _, x := range s.procs {
			for _, i := range ids {
				if toF(number(i)) == toF(x.m["Id"]) {
					out = append(out, x)
					break
				}
			}
		}
		if len(out) == 0 {
			first := any(nil)
			if len(ids) > 0 {
				first = ids[0]
			}
			fail("Cannot find a process with the process identifier ", textOf(first), ".")
		}
		return out
	}
	if n := c.arg(0, "name"); truthy(n) {
		return s.pick(s.procs, n, "ProcessName", "process")
	}
	return append([]*psObj{}, s.procs...)
}

func (s *PowerShell) stopProcess(c *psCall) []any {
	var hit []*psObj
	if len(c.d) > 0 {
		for _, x := range s.procs {
			for _, o := range c.d {
				if sameVal(x.m["Id"], getProp(o, "Id")) {
					hit = append(hit, x)
					break
				}
			}
		}
	} else if n, ok := c.p.m["name"]; ok {
		hit = s.pick(s.procs, n, "ProcessName", "process")
	} else {
		q := newMap[any]()
		q.set("id", c.arg(0, "id"))
		hit = s.getProcess(&psCall{p: q})
	}
	if c.p.has("whatif") {
		var out []any
		for _, x := range hit {
			out = append(out, fmt.Sprintf("What if: Performing the operation \"Stop-Process\" on target \"%s (%s)\".", x.str("ProcessName"), textOf(x.m["Id"])))
		}
		return out
	}
	gone := map[*psObj]bool{}
	for _, x := range hit {
		gone[x] = true
	}
	var keep []*psObj
	for _, x := range s.procs {
		if !gone[x] {
			keep = append(keep, x)
		}
	}
	s.procs = keep
	if c.p.has("passthru") {
		return objs(hit)
	}
	return nil
}

func (s *PowerShell) service(c *psCall, status string) []any {
	var hit []*psObj
	if len(c.d) > 0 {
		for _, x := range s.services {
			if containsVal(c.d, x) {
				hit = append(hit, x)
			}
		}
	} else {
		hit = s.pick(s.services, c.arg(0, "name"), "Name", "service")
	}
	var out []any
	for _, x := range hit {
		if c.p.has("whatif") {
			out = append(out, fmt.Sprintf("What if: Performing the operation on target \"%s (%s)\".", x.str("DisplayName"), x.str("Name")))
			continue
		}
		x.set("Status", status)
		if c.p.has("passthru") {
			y := obj("Service")
			for _, k := range x.keys {
				y.set(k, x.m[k])
			}
			out = append(out, y)
		}
	}
	return out
}

func capitalize(s string) string {
	r := []rune(strings.ToLower(s))
	if len(r) > 0 {
		r[0] = []rune(strings.ToUpper(string(r[0])))[0]
	}
	return string(r)
}

func (s *PowerShell) childItem(c *psCall) []any {
	where := c.argOr(s.cwd, "path")
	if strings.HasPrefix(strings.ToLower(textOf(where)), "env:") {
		var out []any
		for _, k := range s.env.keys {
			out = append(out, obj("Env", "Name", k, "Value", s.env.m[k]))
		}
		return out
	}
	flt := c.p.m["filter"]
	if !truthy(flt) {
		flt = c.p.m["include"]
	}
	var out []any
	for _, r := range s.expand(where) {
		list := []string{r}
		if s.files.m[r] == nil {
			list = nil
			for _, f := range s.kids(r) {
				if c.p.has("recurse") || !strings.Contains(f[len(r)+1:], `\`) {
					list = append(list, f)
				}
			}
			sort.SliceStable(list, func(i, j int) bool { return strings.ToLower(list[i]) < strings.ToLower(list[j]) })
		}
		for _, f := range list {
			o := s.fileObj(f)
			if truthy(flt) && !fnmatch(o.str("Name"), textOf(flt), true) || c.p.has("file") && o.typ != "File" ||
				c.p.has("directory") && o.typ != "Directory" {
				continue
			}
			out = append(out, o)
		}
	}
	return out
}

func (s *PowerShell) paths(c *psCall) []string {
	given := c.arg(0, "path", "literalpath")
	var out []string
	if given == nil {
		if len(c.d) == 0 {
			fail("Не указан параметр -Path")
		}
		for _, x := range c.d {
			if f := getProp(x, "FullName"); truthy(f) {
				out = append(out, textOf(f))
			} else {
				out = append(out, s.needPath(textOf(x)))
			}
		}
		return out
	}
	for _, x := range psList(given) {
		out = append(out, s.expand(x)...)
	}
	return out
}

func (s *PowerShell) getContent(c *psCall) []any {
	var out []any
	for _, f := range s.paths(c) {
		t := s.files.m[f]
		if t == nil {
			fail("Access to the path '", f, "' is denied. Это папка.")
		}
		if c.p.has("raw") {
			out = append(out, *t)
		} else {
			out = append(out, strs(lines(*t))...)
		}
	}
	if v, ok := c.p.m["tail"]; ok {
		out = out[max(0, len(out)-max(0, toI(v))):]
	}
	for _, k := range []string{"totalcount", "head", "first"} {
		if v, ok := c.p.m[k]; ok {
			return out[:max(0, min(len(out), toI(v)))]
		}
	}
	return out
}

func (s *PowerShell) save(c *psCall, add bool) []any {
	path := c.arg(0, "path", "filepath")
	items := c.d
	if v := c.arg(1, "value"); v != nil {
		items = psList(v)
	}
	t, plain := "", true
	for _, x := range items {
		_, isObj := x.(*psObj)
		plain = plain && !isObj
		t += textOf(x) + "\n"
	}
	if !plain {
		t = s.show(items)
	}
	s.write(path, t, add)
	return nil
}

func (s *PowerShell) newItem(c *psCall) []any {
	path := textOf(c.argOr("", "path"))
	kind := iif(path == "", "Directory", "File")
	if n, ok := c.p.m["name"]; ok {
		path = iif(path == "", s.cwd, path) + `\` + textOf(n)
		kind = "File"
	}
	full := s.path(path)
	if s.files.has(full) && !c.p.has("force") {
		fail("An item with the specified name ", full, " already exists.")
	}
	for _, k := range []string{"type", "itemtype"} {
		if v, ok := c.p.m[k]; ok {
			kind = textOf(v)
		}
	}
	if strings.ToLower(kind) == "directory" {
		bits := strings.Split(full, `\`)
		for k := 2; k <= len(bits); k++ {
			if d := strings.Join(bits[:k], `\`); !s.files.has(d) {
				if len(s.files.keys) > 300 {
					fail("В учебной системе слишком много файлов")
				}
				s.files.set(d, nil)
			}
		}
	} else {
		s.write(full, textOf(c.p.m["value"]), false)
	}
	return []any{s.fileObj(full)}
}

func (s *PowerShell) removeItem(c *psCall) []any {
	for _, f := range s.paths(c) {
		kids := s.kids(f)
		if len(kids) > 0 && !c.p.has("recurse") {
			fail("The item at ", f, " has children and the Recurse parameter was not specified.")
		}
		if c.p.has("whatif") {
			return []any{"What if: Performing the operation \"Remove File\" on target \"" + f + "\"."}
		}
		if f == "C:" {
			fail("Диск удалить нельзя")
		}
		for _, x := range append(kids, f) {
			s.files.del(x)
		}
	}
	return nil
}

func (s *PowerShell) transfer(c *psCall, move bool) []any {
	srcs := s.paths(c)
	at := 1
	if len(c.d) > 0 && !c.p.has("path") && len(c.pos) <= 1 {
		at = 0
	}
	dst := c.arg(at, "destination")
	if dst == nil {
		fail("Не указан параметр -Destination")
	}
	to := s.path(dst)
	for _, f := range srcs {
		goal := to
		if !s.notDir(to) {
			_, n := winSplit(f)
			goal = to + `\` + n
		}
		if up, _ := winSplit(goal); s.notDir(up) {
			fail("Could not find a part of the path '", goal, "'.")
		}
		if goal != f && strings.HasPrefix(goal, f+`\`) {
			fail("Cannot copy '", f, "' into itself.")
		}
		list := []string{f}
		if move || c.p.has("recurse") {
			list = append(list, s.kids(f)...)
		}
		for _, x := range list {
			if len(s.files.keys) > 300 {
				fail("В учебной системе слишком много файлов")
			}
			s.files.set(goal+x[len(f):], s.files.m[x])
			if move && goal != f {
				s.files.del(x)
			}
		}
	}
	return nil
}

func (s *PowerShell) calc(spec, item any) (string, any) {
	switch x := spec.(type) {
	case *psObj:
		first := func(names ...string) any {
			for _, n := range names {
				if v := x.prop(n); truthy(v) {
					return v
				}
			}
			return nil
		}
		ex := first("Expression", "E")
		if b, ok := ex.(psBlock); ok {
			v := s.callBlock(b, item)
			if len(v) == 1 {
				return textOf(first("Name", "N", "Label", "L")), v[0]
			}
			return textOf(first("Name", "N", "Label", "L")), append([]any{}, v...)
		}
		return textOf(first("Name", "N", "Label", "L")), ex
	case psBlock:
		if v := s.callBlock(x, item); len(v) > 0 {
			return string(x), v[0]
		}
		return string(x), nil
	}
	return textOf(spec), getProp(item, textOf(spec))
}

func (s *PowerShell) selectProps(props any, items []any) []any {
	var rows []any
	for _, x := range items {
		row := obj("Custom")
		for _, sp := range psList(props) {
			k, v := s.calc(sp, x)
			if o, ok := x.(*psObj); ok {
				for _, n := range o.keys {
					if strings.EqualFold(n, k) {
						k = n
						break
					}
				}
			}
			row.set(k, v)
		}
		rows = append(rows, row)
	}
	return rows
}

func (s *PowerShell) selectObject(c *psCall) []any {
	items := append([]any{}, c.d...)
	unique := c.p.has("unique")
	uniq := func(same func(a, b any) bool) {
		var out []any
	next:
		for _, x := range items {
			for _, y := range out {
				if same(x, y) {
					continue next
				}
			}
			out = append(out, x)
		}
		items = out
	}
	if unique && !c.p.has("property") && len(c.pos) == 0 && !c.p.has("expandproperty") {
		uniq(func(a, b any) bool {
			if _, ok := a.(*psObj); ok {
				return sameVal(a, b)
			}
			return psCmp("eq", a, b)
		})
	}
	if e, ok := c.p.m["expandproperty"]; ok {
		var out []any
		for _, x := range items {
			out = append(out, psList(getProp(x, textOf(e)))...)
		}
		items = out
	} else if props := c.arg(0, "property"); props != nil && props != any("*") {
		items = s.selectProps(props, items)
	}
	if unique {
		uniq(sameVal)
	}
	if v, ok := c.p.m["skip"]; ok {
		items = items[max(0, min(len(items), toI(v))):]
	}
	if v, ok := c.p.m["first"]; ok {
		items = items[:max(0, min(len(items), toI(v)))]
	}
	if v, ok := c.p.m["last"]; ok {
		items = items[max(0, len(items)-max(0, toI(v))):]
	}
	return items
}

type sortKey struct {
	rank int
	n    float64
	s    string
}

func keyOf(v any) sortKey {
	switch x := v.(type) {
	case nil:
		return sortKey{}
	case bool:
		if x {
			return sortKey{1, 1, ""}
		}
		return sortKey{1, 0, ""}
	case int64, float64:
		return sortKey{1, toF(x), ""}
	}
	return sortKey{2, 0, strings.ToLower(textOf(v))}
}

func cmpKeys(a, b []sortKey) int {
	for i := range a {
		x, y := a[i], b[i]
		if x.rank != y.rank {
			return x.rank - y.rank
		}
		if x.n != y.n {
			if x.n < y.n {
				return -1
			}
			return 1
		}
		if c := strings.Compare(x.s, y.s); c != 0 {
			return c
		}
	}
	return 0
}

func (s *PowerShell) sortObject(c *psCall) []any {
	props := psList(c.arg(0, "property"))
	type row struct {
		k []sortKey
		v any
	}
	rows := make([]row, len(c.d))
	for i, x := range c.d {
		rows[i].v = x
		if len(props) == 0 {
			rows[i].k = []sortKey{keyOf(x)}
		}
		for _, p := range props {
			_, v := s.calc(p, x)
			rows[i].k = append(rows[i].k, keyOf(v))
		}
	}
	rev := false
	for _, k := range c.p.keys {
		rev = rev || len(k) >= 2 && strings.HasPrefix("descending", k)
	}
	sort.SliceStable(rows, func(i, j int) bool {
		d := cmpKeys(rows[i].k, rows[j].k)
		return !rev && d < 0 || rev && d > 0
	})
	var out []any
	for i, r := range rows {
		if c.p.has("unique") && i > 0 && cmpKeys(rows[i-1].k, r.k) == 0 {
			continue
		}
		out = append(out, r.v)
	}
	return out
}

func (s *PowerShell) measure(c *psCall) []any {
	r := obj("Measure")
	if c.p.has("line") || c.p.has("word") || c.p.has("character") {
		w, n := 0, 0
		for _, x := range c.d {
			t := textOf(x)
			w += len(strings.Fields(t))
			n += len([]rune(t))
		}
		if c.p.has("line") {
			r.set("Lines", int64(len(c.d)))
		}
		if c.p.has("word") {
			r.set("Words", int64(w))
		}
		if c.p.has("character") {
			r.set("Characters", int64(n))
		}
		return []any{r}
	}
	prop := c.arg(0, "property")
	var vals []any
	for _, x := range c.d {
		if prop != nil {
			x = getProp(x, textOf(prop))
		}
		if x != nil {
			vals = append(vals, x)
		}
	}
	r.set("Count", int64(len(vals)))
	if c.p.has("sum") || c.p.has("average") || c.p.has("maximum") || c.p.has("minimum") {
		var sum any = int64(0)
		var hi, lo any
		for _, v := range vals {
			n := number(v)
			sum = arith("+", sum, n)
			if hi == nil || toF(n) > toF(hi) {
				hi = n
			}
			if lo == nil || toF(n) < toF(lo) {
				lo = n
			}
		}
		rnd := func(v any) any {
			if f, ok := v.(float64); ok {
				return roundTo(f, 4)
			}
			return v
		}
		if c.p.has("average") {
			var avg any
			if len(vals) > 0 {
				avg = roundTo(toF(sum)/float64(len(vals)), 4)
			}
			r.set("Average", avg)
		}
		if c.p.has("sum") {
			r.set("Sum", rnd(sum))
		}
		if c.p.has("maximum") {
			r.set("Maximum", hi)
		}
		if c.p.has("minimum") {
			r.set("Minimum", lo)
		}
	}
	if prop != nil {
		r.set("Property", textOf(prop))
	}
	return []any{r}
}

func (s *PowerShell) selectString(c *psCall) []any {
	pat := textOf(c.arg(0, "pattern"))
	if c.p.has("simplematch") {
		pat = regexp.QuoteMeta(pat)
	}
	var out []any
	add := func(f string, n int, ln string) {
		if psCmp("match", ln, pat) != c.p.has("notmatch") {
			_, name := winSplit(f)
			out = append(out, obj("Match", "Filename", name, "LineNumber", int64(n), "Line", ln, "Path", f))
		}
	}
	paths := c.arg(1, "path")
	isObj := false
	if len(c.d) > 0 {
		_, isObj = c.d[0].(*psObj)
	}
	if paths == nil && !isObj {
		for i, x := range c.d {
			add("InputStream", i+1, textOf(x))
		}
		return out
	}
	var files []string
	if paths != nil {
		for _, x := range psList(paths) {
			files = append(files, s.expand(x)...)
		}
	} else {
		for _, x := range c.d {
			files = append(files, textOf(getProp(x, "FullName")))
		}
	}
	for _, f := range files {
		if t := s.files.m[f]; t != nil {
			for i, ln := range lines(*t) {
				add(f, i+1, ln)
			}
		}
	}
	return out
}

func csvText(d []any) string {
	if len(d) == 0 {
		return ""
	}
	cols := []string{"Length"}
	if o, ok := d[0].(*psObj); ok {
		cols = o.keys
	}
	row := func(cells []string) string { return `"` + strings.Join(cells, `","`) + "\"\n" }
	out := row(cols)
	for _, x := range d {
		cells := make([]string, len(cols))
		for i, c := range cols {
			cells[i] = textOf(getProp(x, c))
		}
		out += row(cells)
	}
	return out
}

func fromCSV(t string) []any {
	r := csv.NewReader(strings.NewReader(t))
	r.FieldsPerRecord, r.LazyQuotes = -1, true
	rows, _ := r.ReadAll()
	var out []any
	for i, row := range rows {
		if i == 0 {
			continue
		}
		o := obj("Custom")
		for k := 0; k < min(len(row), len(rows[0])); k++ {
			o.set(rows[0][k], row[k])
		}
		out = append(out, o)
	}
	return out
}

func (s *PowerShell) format(c *psCall, list bool) []any {
	rows := c.d
	if props := c.arg(0, "property"); props != nil && !(list && props == any("*")) {
		rows = s.selectObject(&psCall{p: func() *omap[any] { m := newMap[any](); m.set("property", props); return m }(), d: c.d})
	}
	if len(rows) == 0 {
		return rows
	}
	first, ok := rows[0].(*psObj)
	if !ok {
		return rows
	}
	if !list {
		return []any{strings.TrimRight(psTable(rows, first.keys), "\n")}
	}
	parts := make([]string, 0, len(rows))
	for _, x := range rows {
		if o, ok := x.(*psObj); ok {
			parts = append(parts, listView(o))
		} else {
			parts = append(parts, textOf(x))
		}
	}
	return []any{strings.Join(parts, "\n\n")}
}

// ─── вывод ───

var psView = map[string][]string{"Process": {"Id", "ProcessName", "CPU", "WS"}, "Service": {"Status", "Name", "DisplayName"},
	"File": {"Mode", "LastWriteTime", "Length", "Name"}, "Directory": {"Mode", "LastWriteTime", "Length", "Name"},
	"Group": {"Count", "Name", "Group"}, "Command": {"CommandType", "Name", "Definition"}}

func family(o *psObj) string {
	switch o.typ {
	case "File", "Directory":
		d, _ := winSplit(o.str("FullName"))
		return "fs|" + d
	case "Custom":
		return "Custom|" + strings.Join(o.keys, "|")
	}
	return o.typ
}

func (s *PowerShell) show(items []any) string {
	var b strings.Builder
	for k := 0; k < len(items); {
		x, ok := items[k].(*psObj)
		if !ok {
			b.WriteString(strings.TrimRight(textOf(items[k]), "\n") + "\n")
			k++
			continue
		}
		j := k
		for j < len(items) {
			y, ok := items[j].(*psObj)
			if !ok || family(y) != family(x) {
				break
			}
			j++
		}
		run := items[k:j]
		k = j
		switch {
		case x.typ == "Match":
			for _, r := range run {
				m := r.(*psObj)
				if f := m.str("Filename"); f != "InputStream" {
					b.WriteString(f + ":" + textOf(m.m["LineNumber"]) + ":")
				}
				b.WriteString(m.str("Line") + "\n")
			}
		case x.typ == "Hashtable":
			var rows []any
			for _, r := range run {
				h := r.(*psObj)
				for _, n := range h.keys {
					rows = append(rows, obj("Custom", "Name", n, "Value", h.m[n]))
				}
			}
			b.WriteString(psTable(rows, []string{"Name", "Value"}))
		case x.typ == "Measure" || x.typ == "Net" || psView[x.typ] == nil && len(x.keys) > 4:
			parts := make([]string, len(run))
			for i, r := range run {
				parts[i] = listView(r.(*psObj))
			}
			b.WriteString(strings.Join(parts, "\n\n") + "\n")
		default:
			if x.typ == "File" || x.typ == "Directory" {
				d, _ := winSplit(x.str("FullName"))
				b.WriteString("    Directory: " + d + "\n\n")
			}
			cols := psView[x.typ]
			if cols == nil {
				cols = x.keys
			}
			b.WriteString(psTable(run, cols))
		}
	}
	return b.String()
}

func listView(o *psObj) string {
	w := 0
	for _, k := range o.keys {
		w = max(w, len([]rune(k)))
	}
	out := make([]string, len(o.keys))
	for i, k := range o.keys {
		out[i] = padR(k, w) + " : " + textOf(o.m[k])
	}
	return strings.Join(out, "\n")
}

func psTable(rows []any, cols []string) string {
	proc := false
	if len(rows) > 0 {
		if o, ok := rows[0].(*psObj); ok {
			proc = o.typ == "Process"
		}
	}
	names := append([]string{}, cols...)
	w, right := make([]int, len(cols)), make([]bool, len(cols))
	for i, c := range cols {
		if c == "WS" && proc {
			names[i] = "WS(M)"
		}
		w[i], right[i] = len([]rune(names[i])), true
	}
	body := make([][]string, len(rows))
	for r, x := range rows {
		body[r] = make([]string, len(cols))
		o, _ := x.(*psObj)
		for i, c := range cols {
			var v any
			if o != nil {
				v = o.m[c]
			}
			if _, isBool := v.(bool); v != nil && !isNum(v) && !isBool {
				right[i] = false
			}
			cell := ""
			if l, ok := v.([]any); ok {
				parts := []string{}
				for _, g := range l[:min(3, len(l))] {
					if n := getProp(g, "Name"); truthy(n) {
						g = n
					}
					parts = append(parts, textOf(g))
				}
				cell = "{" + strings.Join(parts, ", ") + iif(len(l) > 3, "…", "") + "}"
			} else if c == "WS" && proc {
				cell = fmt.Sprintf("%.0f", math.RoundToEven(toF(v)/(1<<20)))
			} else {
				cell = textOf(v)
			}
			body[r][i] = cell
			w[i] = max(w[i], len([]rune(cell)))
		}
	}
	line := func(cells []string) string {
		out := make([]string, len(cells))
		for i, v := range cells {
			if right[i] {
				out[i] = padL(v, w[i])
			} else {
				out[i] = padR(v, w[i])
			}
		}
		return strings.TrimRight(strings.Join(out, " "), " ") + "\n"
	}
	dash := make([]string, len(names))
	for i, n := range names {
		dash[i] = strings.Repeat("-", len([]rune(n)))
	}
	out := line(names) + line(dash)
	for _, r := range body {
		out += line(r)
	}
	return out
}

// ─── сохранение ───

type psState struct {
	Sim      string                   `json:"sim"`
	Cwd      string                   `json:"cwd"`
	Files    *omap[*string]           `json:"files"`
	Env      *omap[string]            `json:"env"`
	Procs    []*omap[json.RawMessage] `json:"procs"`
	Services []*omap[json.RawMessage] `json:"services"`
	Vars     *omap[json.RawMessage]   `json:"vars"`
}

func rawMap(m *omap[any]) *omap[json.RawMessage] {
	out := newMap[json.RawMessage]()
	for _, k := range m.keys {
		if plain(m.m[k], true) {
			out.set(k, json.RawMessage(toJSONText(m.m[k], "")))
		}
	}
	return out
}

func plain(v any, list bool) bool {
	switch x := v.(type) {
	case nil, bool, int64, float64, string:
		return true
	case []any:
		for _, y := range x {
			if !plain(y, false) {
				return false
			}
		}
		return list
	}
	return false
}

func (s *PowerShell) dump() any {
	st := psState{Sim: "powershell", Cwd: s.cwd, Files: s.files, Env: s.env, Vars: rawMap(s.vars)}
	for _, x := range s.procs {
		st.Procs = append(st.Procs, rawMap(x.omap))
	}
	for _, x := range s.services {
		st.Services = append(st.Services, rawMap(x.omap))
	}
	return st
}

func loadPS(raw []byte) (*PowerShell, error) {
	s := NewPowerShell()
	var st psState
	if err := json.Unmarshal(raw, &st); err != nil {
		return nil, err
	}
	if st.Sim != "powershell" {
		return s, nil
	}
	if st.Files == nil || st.Env == nil || !st.Files.has("C:") {
		return nil, fmt.Errorf("неполное состояние")
	}
	s.cwd, s.files, s.env = st.Cwd, st.Files, st.Env
	load := func(typ string, in []*omap[json.RawMessage]) []*psObj {
		var out []*psObj
		for _, m := range in {
			o := obj(typ)
			for _, k := range m.keys {
				o.set(k, plainVal(m.m[k]))
			}
			out = append(out, o)
		}
		return out
	}
	s.procs, s.services = load("Process", st.Procs), load("Service", st.Services)
	if st.Vars != nil {
		for _, k := range st.Vars.keys {
			s.vars.set(k, plainVal(st.Vars.m[k]))
		}
	}
	return s, nil
}
