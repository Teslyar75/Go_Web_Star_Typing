package termsim

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

var psSwitches = map[string]bool{}

var psAliases = map[string]string{
	"ls": "get-childitem", "dir": "get-childitem", "gci": "get-childitem", "cat": "get-content", "gc": "get-content",
	"type": "get-content", "cd": "set-location", "sl": "set-location", "pwd": "get-location", "gl": "get-location",
	"ps": "get-process", "gps": "get-process", "kill": "stop-process", "spps": "stop-process", "gsv": "get-service",
	"where": "where-object", "?": "where-object", "select": "select-object", "sort": "sort-object",
	"measure": "measure-object", "group": "group-object", "foreach": "foreach-object", "%": "foreach-object",
	"ft": "format-table", "fl": "format-list", "echo": "write-output", "write": "write-output", "rm": "remove-item",
	"del": "remove-item", "ri": "remove-item", "cp": "copy-item", "copy": "copy-item", "mv": "move-item",
	"move": "move-item", "ren": "rename-item", "ni": "new-item", "mkdir": "new-item", "md": "new-item",
	"sls": "select-string", "gm": "get-member", "gcm": "get-command", "man": "get-help", "help": "get-help",
	"tnc": "test-netconnection", "cls": "clear-host", "clear": "clear-host", "h": "get-history",
	"history": "get-history", "sasv": "start-service", "spsv": "stop-service", "gal": "get-alias",
}

func init() {
	for _, w := range strings.Fields(`descending recurse force unique sum average maximum minimum listavailable notypeinformation
		whatif confirm full examples autosize raw line word character directory file append passthru hidden casesensitive quiet
		wrap nonewline simplematch notmatch`) {
		psSwitches[w] = true
	}
}

// psParser разбирает и сразу вычисляет.
type psParser struct {
	sim    *PowerShell
	text   string
	t      []psTok
	i      int
	single bool // внутри f(a, b) запятая разделяет аргументы
}

func (p *psParser) peek(k int) psTok {
	if p.i+k < len(p.t) {
		return p.t[p.i+k]
	}
	return psTok{"end", "", false, len(p.text), len(p.text)}
}

func (p *psParser) at(vals ...string) bool {
	t := p.peek(0)
	return (t.kind == "punct" || t.kind == "nl" || t.kind == "range") && has(vals, t.val)
}

func (p *psParser) take(v string) bool {
	if p.at(v) {
		p.i++
		return true
	}
	return false
}

func orEnd(s string) string { return iif(s == "", "конец строки", s) }

func (p *psParser) need(v string) {
	if !p.take(v) {
		fail("Ожидалось «", v, "», а встретилось «", orEnd(p.peek(0).val), "»")
	}
}

func (p *psParser) block() psBlock {
	for p.take("\n") {
	}
	start := p.peek(0)
	if start.val != "{" && start.val != "@{" {
		fail("Нужен блок в фигурных скобках, а встретилось «", start.val, "»")
	}
	for depth := 0; ; {
		t := p.peek(0)
		if t.kind == "end" {
			fail("Не закрыта фигурная скобка }")
		}
		p.i++
		if t.val == "{" || t.val == "@{" {
			depth++
		} else if t.val == "}" && t.kind == "punct" {
			depth--
		}
		if depth == 0 {
			return psBlock(strings.TrimSpace(p.text[start.end:t.start]))
		}
	}
}

func (p *psParser) program() []any {
	var out []any
	for p.peek(0).kind != "end" {
		if p.take("\n") || p.take(";") {
			continue
		}
		out = append(out, p.statement()...)
		if p.peek(0).kind != "end" && !p.at("\n", ";") {
			if p.at("&&") {
				p.i++
				continue
			}
			fail("Неожиданное «", p.peek(0).val, "»")
		}
	}
	return out
}

func (p *psParser) statement() []any {
	p.sim.step()
	t := p.peek(0)
	low := strings.ToLower(t.val)
	if t.kind == "word" && low == "if" {
		p.i++
		return p.cond()
	}
	if t.kind == "word" && low == "foreach" && p.peek(1).val == "(" {
		p.i += 2
		name := p.peek(0).val
		p.i++
		if strings.ToLower(p.peek(0).val) != "in" || !strings.HasPrefix(name, "$") {
			fail("Вид цикла: foreach ($x in $список) { ... }")
		}
		p.i++
		items := psList(p.value())
		p.need(")")
		body := p.block()
		var out []any
		for _, x := range items {
			p.sim.vars.set(strings.ToLower(name[1:]), x)
			out = append(out, p.sim.runText(string(body))...)
		}
		return out
	}
	if op := p.peek(1).val; t.kind == "var" && (op == "=" || op == "+=") {
		p.i += 2
		p.sim.assign(t.val, p.value(), op == "+=")
		return nil
	}
	return p.pipeline()
}

func (p *psParser) value() any { return unwrap(p.pipeline()) }

func (p *psParser) cond() []any {
	done := false
	var out []any
	for {
		p.need("(")
		c := truthy(p.value())
		p.need(")")
		body := p.block()
		if c && !done {
			done, out = true, p.sim.runText(string(body))
		}
		k := 0
		for p.peek(k).val == "\n" {
			k++
		}
		switch strings.ToLower(p.peek(k).val) {
		case "elseif":
			p.i += k + 1
			continue
		case "else":
			p.i += k + 1
			body = p.block()
			if !done {
				out = p.sim.runText(string(body))
			}
		}
		return out
	}
}

func (p *psParser) pipeline() []any {
	t := p.peek(0)
	var data []any
	if t.kind == "word" && t.val[0] != '[' && t.val[0] != '!' && t.val[0] != '-' || t.kind == "oper" && strings.ToLower(t.val) != "-not" {
		data = p.command(nil, false)
	} else {
		data = psList(p.logic())
	}
	for p.take("|") {
		for p.take("\n") {
		}
		data = p.command(data, true)
	}
	for p.at(">", ">>", "2>") {
		op := p.peek(0).val
		p.i++
		path := textOf(p.argument())
		if op != "2>" {
			p.sim.write(path, p.sim.show(data), op == ">>")
			data = nil
		}
	}
	return data
}

var rxPsCmd = regexp.MustCompile(`^[A-Za-z?%][\p{L}\p{N}_.-]*$`)

func (p *psParser) command(data []any, piped bool) []any {
	t := p.peek(0)
	if t.kind != "word" || !rxPsCmd.MatchString(t.val) {
		fail("Здесь нужна команда, а встретилось «", orEnd(t.val), "»")
	}
	p.i++
	params := newMap[any]()
	var pos []any
	full := strings.ToLower(t.val)
	if a, ok := psAliases[full]; ok {
		full = a
	}
	if full == "where-object" && p.peek(0).val != "{" { // Where-Object CPU -gt 5
		prop := textOf(p.argument())
		op := p.peek(0)
		if op.kind != "oper" {
			fail("Вид фильтра: Where-Object Свойство -eq Значение или Where-Object { $_.Свойство -eq … }")
		}
		p.i++
		want := p.argList()
		var out []any
		for _, x := range data {
			if psCmp(op.val, getProp(x, prop), want) {
				out = append(out, x)
			}
		}
		return out
	}
	stop := []string{"|", "\n", ";", ")", "}", ">", ">>", "2>", "&&"}
	for {
		a := p.peek(0)
		if a.kind == "end" || p.at(stop...) {
			break
		}
		if a.kind == "param" || a.kind == "oper" {
			p.i++
			key := strings.ToLower(strings.Trim(a.val, "-:"))
			n := p.peek(0)
			sw := psSwitches[key] || n.kind == "param" || n.kind == "end" || n.kind == "oper" ||
				has([]string{"|", "\n", ";", ")", "}", ">", "&&"}, n.val)
			if sw && !strings.HasSuffix(a.val, ":") {
				params.set(key, true)
			} else {
				params.set(key, p.argList())
			}
		} else {
			pos = append(pos, p.argList())
		}
	}
	return p.sim.command(full, &psCall{params, pos, data, piped}, t.val)
}

func (p *psParser) argList() any {
	items := []any{p.argument()}
	for p.take(",") {
		items = append(items, p.argument())
	}
	if len(items) > 1 {
		return items
	}
	return items[0]
}

func (p *psParser) argument() any {
	t := p.peek(0)
	if t.kind == "punct" && t.val == "{" {
		return p.block()
	}
	if t.kind != "word" {
		return p.postfix()
	}
	p.i++
	val := t.val
	for {
		n := p.peek(0)
		if !n.glued || !has([]string{"word", "num", "param", "range", "var"}, n.kind) {
			return val
		}
		if n.kind == "var" {
			v := p.sim.get(n.val)
			val += iif(v == nil, "None", textOf(v))
		} else {
			val += n.val
		}
		p.i++
	}
}

func (p *psParser) oper(names ...string) string {
	t := p.peek(0)
	if t.kind != "oper" {
		return ""
	}
	if op := trimCase(strings.ToLower(t.val[1:])); has(names, op) {
		p.i++
		return op
	}
	return ""
}

func (p *psParser) logic() any {
	left := p.comparison()
	for {
		op := p.oper("and", "or")
		if op == "" {
			return left
		}
		right := p.comparison()
		if op == "and" {
			left = truthy(left) && truthy(right)
		} else {
			left = truthy(left) || truthy(right)
		}
	}
}

var psCompareOps = append(append([]string{}, psCompare...), "replace", "split", "join")

var rxDollarGroup = regexp.MustCompile(`\$(\d)`)

func (p *psParser) comparison() any {
	left := p.additive()
	for {
		op := p.oper(psCompareOps...)
		if op == "" {
			return left
		}
		right := p.additive()
		switch op {
		case "replace":
			a := psList(right)
			if len(a) == 0 {
				fail("Вид замены: строка -replace 'шаблон', 'замена'")
			}
			to := ""
			if len(a) > 1 {
				to = textOf(a[1])
			}
			s := textOf(left)
			head := clip(s, maxLine)
			left = psSized(substitute(compileSafe(textOf(a[0]), "i"), head, to, true) + s[len(head):])
		case "split":
			left = strs(compileSafe(textOf(right), "").Split(clip(textOf(left), psMaxSize), -1))
		case "join":
			parts := []string{}
			for _, x := range psList(left) {
				parts = append(parts, textOf(x))
			}
			left = psSized(strings.Join(parts, textOf(right)))
		default:
			if l, ok := left.([]any); ok && !has([]string{"contains", "notcontains", "in", "notin"}, op) {
				hit := []any{}
				for _, x := range l {
					if psCmp(op, x, right) {
						hit = append(hit, x)
					}
				}
				left = hit
			} else {
				left = psCmp(op, left, right)
			}
		}
	}
}

func (p *psParser) sign(signs ...string) string {
	if t := p.peek(0); t.kind == "word" && has(signs, t.val) {
		p.i++
		return t.val
	}
	return ""
}

func arith(op string, a, b any) any {
	x, ok1 := a.(int64)
	y, ok2 := b.(int64)
	if ok1 && ok2 && op != "/" {
		switch op {
		case "+":
			return x + y
		case "-":
			return x - y
		case "*":
			return x * y
		}
		r := x % y
		if r != 0 && (r < 0) != (y < 0) {
			r += y
		}
		return r
	}
	f, g := toF(a), toF(b)
	switch op {
	case "+":
		return f + g
	case "-":
		return f - g
	case "*":
		return f * g
	case "/":
		return f / g
	}
	r := math.Mod(f, g)
	if r != 0 && (r < 0) != (g < 0) {
		r += g
	}
	return r
}

func (p *psParser) additive() any {
	left := p.multi()
	for {
		op := p.sign("+", "-")
		if op == "" {
			return left
		}
		right := p.multi()
		if s, ok := left.(string); ok && op == "+" {
			left = psSized(s + textOf(right))
		} else if l, ok := left.([]any); ok && op == "+" {
			left = psSized(append(append([]any{}, l...), psList(right)...))
		} else {
			left = arith(op, number(left), number(right))
		}
	}
}

func whole(v any) any {
	if f, ok := v.(float64); ok && f == math.Trunc(f) && math.Abs(f) < 1<<62 {
		return int64(f)
	}
	return v
}

func (p *psParser) multi() any {
	left := p.ranged()
	for {
		op := p.sign("*", "/", "%")
		if op == "" {
			return left
		}
		right := number(p.ranged())
		if op != "*" && toF(right) == 0 {
			fail("Attempted to divide by zero.")
		}
		left = whole(arith(op, number(left), right))
	}
}

func (p *psParser) ranged() any {
	left := p.unary()
	if !p.take("..") {
		return left
	}
	b, a := toI(p.unary()), toI(left)
	if b-a > 5000 || a-b > 5000 {
		fail("Слишком длинный диапазон для тренажёра")
	}
	out := []any{}
	for a != b {
		out = append(out, int64(a))
		if a < b {
			a++
		} else {
			a--
		}
	}
	return append(out, int64(b))
}

func (p *psParser) unary() any {
	if p.oper("not") != "" || p.sign("!") != "" {
		return !truthy(p.unary())
	}
	if p.sign("-") != "" {
		return arith("-", int64(0), number(p.unary()))
	}
	first := p.postfix()
	if !p.at(",") || p.single {
		return first
	}
	items := []any{first}
	for p.take(",") {
		items = append(items, p.postfix())
	}
	return items
}

var (
	rxUnit   = regexp.MustCompile(`(?i)^([\d.]+)([kmg]b)?$`)
	rxMember = regexp.MustCompile(`\.([\p{L}\p{N}_]+)|\[(-?\d+)?\]?`)
	rxChain  = regexp.MustCompile(`^(\.[\p{L}\p{N}_]+|\[)`)
)

func (p *psParser) postfix() any {
	t := p.peek(0)
	var left any
	switch {
	case t.kind == "num":
		p.i++
		m := rxUnit.FindStringSubmatch(t.val)
		k := int64(1)
		if m[2] != "" {
			k = map[byte]int64{'k': 1 << 10, 'm': 1 << 20, 'g': 1 << 30}[m[2][0]|32]
		}
		if n, err := strconv.ParseInt(m[1], 10, 64); err == nil {
			return n * k
		}
		f, _ := strconv.ParseFloat(m[1], 64)
		return f * float64(k)
	case t.kind == "sq":
		p.i++
		left = strings.ReplaceAll(t.val[1:len(t.val)-1], "''", "'")
	case t.kind == "dq":
		p.i++
		left = p.sim.interpolate(t.val[1 : len(t.val)-1])
	case t.kind == "var":
		p.i++
		left = p.sim.get(t.val)
	case p.take("("), p.take("$("):
		old := p.single
		p.single = false
		res := p.pipeline()
		p.single = old
		p.need(")")
		if len(res) == 1 {
			left = res[0]
		} else {
			left = append([]any{}, res...)
		}
	case p.take("@("):
		l := []any{}
		for !p.take(")") {
			if p.peek(0).kind == "end" {
				p.need(")")
			}
			l = append(l, p.statement()...)
			_ = p.take(";") || p.take("\n") || p.take(",")
		}
		left = l
	case p.at("@{"):
		left = p.hashtable()
	case t.kind == "word" && t.val[0] == '[' && strings.Contains(t.val, "]"):
		p.i++ // [int]"5", [math]::Round(x, 1)
		typ, rest, _ := strings.Cut(t.val[1:], "]")
		low := strings.ToLower(typ)
		if strings.HasPrefix(rest, "::") {
			return p.static(low, rest[2:])
		}
		v := p.postfix()
		switch low {
		case "int", "long":
			return int64(toF(number(v)))
		case "double", "decimal":
			return toF(number(v))
		case "string":
			return textOf(v)
		}
		return v
	case t.kind == "word":
		p.i++
		fail("The term '", t.val, "' is not recognized as a name of a cmdlet, function, script file, or executable program.")
	default:
		fail("Ожидалось значение, а встретилось «", orEnd(t.val), "»")
	}
	for {
		n := p.peek(0)
		if n.kind != "word" || !n.glued || !rxChain.MatchString(n.val) {
			return left
		}
		p.i++
		left = p.members(left, n.val)
	}
}

func (p *psParser) args() []any {
	old := p.single
	p.single = true
	var out []any
	for !p.at(")") {
		out = append(out, p.logic())
		if !p.take(",") {
			break
		}
	}
	p.single = old
	p.need(")")
	return out
}

func (p *psParser) static(typ, name string) any {
	p.need("(")
	args := p.args()
	if typ == "math" && len(args) > 0 {
		n := make([]any, len(args))
		for i, a := range args {
			n[i] = number(a)
		}
		x := toF(n[0])
		switch strings.ToLower(name) {
		case "round":
			if len(n) > 1 && toF(n[1]) != 0 {
				if isInt(n[0]) {
					return n[0]
				}
				return roundTo(x, int(toF(n[1])))
			}
			return int64(math.RoundToEven(x))
		case "floor":
			return int64(math.Floor(x))
		case "abs":
			if x < 0 {
				return arith("-", int64(0), n[0])
			}
			return n[0]
		case "sqrt":
			return math.Sqrt(x)
		case "max", "min":
			best := n[0]
			for _, v := range n[1:] {
				if d := toF(v) - toF(best); d > 0 == (strings.ToLower(name) == "max") && d != 0 {
					best = v
				}
			}
			return best
		}
	}
	fail("[", typ, "]::", name, " в тренажёре нет")
	return nil
}

func isInt(v any) bool { _, ok := v.(int64); return ok }

func at(v any, k int) any {
	if s, ok := v.(string); ok {
		r := []rune(s)
		if k < 0 {
			k += len(r)
		}
		if k >= 0 && k < len(r) {
			return string(r[k])
		}
		return nil
	}
	l, ok := v.([]any)
	if !ok {
		l = []any{v}
	}
	if k < 0 {
		k += len(l)
	}
	if k >= 0 && k < len(l) {
		return l[k]
	}
	return nil
}

func (p *psParser) members(left any, chain string) any {
	for _, m := range rxMember.FindAllStringSubmatchIndex(chain, -1) {
		switch {
		case m[2] >= 0:
			name := chain[m[2]:m[3]]
			if p.at("(") && p.peek(0).glued && m[1] == len(chain) {
				p.i++
				left = psMethod(left, name, p.args())
			} else {
				left = getProp(left, name)
			}
		case m[4] >= 0:
			left = at(left, atoi(chain[m[4]:m[5]]))
		default: // [$i] или ["ключ"]
			key := p.logic()
			t := p.peek(0).val
			if !strings.HasPrefix(t, "]") {
				continue
			}
			p.i++
			if o, ok := left.(*psObj); ok {
				left = o.prop(textOf(key))
			} else {
				left = at(left, toI(key))
			}
			if t != "]" {
				left = p.members(left, t[1:])
			}
		}
	}
	return left
}

func (p *psParser) hashtable() *psObj {
	p.i++
	o := obj("Hashtable")
	for !p.take("}") {
		if p.take(";") || p.take("\n") {
			continue
		}
		t := p.peek(0)
		if t.kind != "word" && t.kind != "sq" && t.kind != "dq" {
			fail("Вид таблицы: @{ Имя = значение; Имя2 = значение2 }")
		}
		p.i++
		p.need("=")
		k := strings.Trim(t.val, `'"`)
		if p.at("{") {
			o.set(k, p.block())
		} else {
			o.set(k, p.logic())
		}
	}
	return o
}
