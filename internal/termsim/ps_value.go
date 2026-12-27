package termsim

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// Значения PowerShell: nil, bool, int64, float64, string, []any, *psObj и psBlock.
type (
	psBlock string
	psObj   struct {
		typ string
		*omap[any]
	}
)

const (
	psMaxSteps = 20_000
	psMaxSize  = 50_000
)

func fail(parts ...string) { throw(1, append(parts, "\n")...) }

func obj(typ string, kv ...any) *psObj {
	o := &psObj{typ, newMap[any]()}
	for i := 0; i < len(kv); i += 2 {
		o.set(kv[i].(string), kv[i+1])
	}
	return o
}

func (o *psObj) prop(name string) any {
	low := strings.ToLower(name)
	for _, k := range o.keys {
		if strings.ToLower(k) == low {
			return o.m[k]
		}
	}
	if o.typ == "Process" {
		switch low {
		case "name":
			return o.m["ProcessName"]
		case "workingset":
			return o.m["WS"]
		}
	}
	return nil
}

func (o *psObj) str(k string) string { s, _ := o.m[k].(string); return s }

func psSized(v any) any {
	n := 0
	switch x := v.(type) {
	case string:
		n = len([]rune(x))
	case []any:
		n = len(x)
	}
	if n > psMaxSize {
		fail("Значение слишком большое для тренажёра")
	}
	return v
}

func psList(v any) []any {
	if v == nil {
		return nil
	}
	if l, ok := v.([]any); ok {
		return l
	}
	return []any{v}
}

func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case int64:
		return x != 0
	case float64:
		return x != 0
	case string:
		return x != ""
	case psBlock:
		return x != ""
	case []any:
		return len(x) > 1 || len(x) == 1 && truthy(x[0])
	case *psObj:
		return len(x.keys) > 0
	}
	return true
}

func isNum(v any) bool {
	switch v.(type) {
	case int64, float64:
		return true
	}
	return false
}

func tryNumber(v any) (any, bool) {
	switch x := v.(type) {
	case nil:
		return int64(0), true
	case bool:
		if x {
			return int64(1), true
		}
		return int64(0), true
	case int64, float64:
		return x, true
	case string:
		s := strings.TrimSpace(x)
		if x == "" {
			return int64(0), true
		}
		if strings.Contains(s, ".") {
			f, err := strconv.ParseFloat(s, 64)
			return f, err == nil
		}
		n, err := strconv.ParseInt(s, 10, 64)
		return n, err == nil
	}
	return nil, false
}

func number(v any) any {
	n, ok := tryNumber(v)
	if !ok {
		fail("Cannot convert value \"", textOf(v), "\" to type \"System.Int32\".")
	}
	return n
}

func toF(v any) float64 {
	if n, ok := v.(int64); ok {
		return float64(n)
	}
	f, _ := v.(float64)
	return f
}

func toI(v any) int {
	f := toF(number(v))
	return int(math.Max(-1e9, math.Min(1e9, f)))
}

func roundTo(f float64, n int) float64 {
	r, _ := strconv.ParseFloat(strconv.FormatFloat(f, 'f', max(0, min(n, 15)), 64), 64)
	return r
}

func textOf(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case bool:
		return iif(x, "True", "False")
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		if math.Abs(x) < 1e6 {
			return strconv.FormatFloat(roundTo(x, 4), 'g', 6, 64)
		}
		return strconv.FormatFloat(x, 'f', 2, 64)
	case []any:
		parts := make([]string, len(x))
		for i, y := range x {
			parts[i] = textOf(y)
		}
		return strings.Join(parts, " ")
	case *psObj:
		if x.typ == "File" || x.typ == "Directory" {
			return textOf(x.prop("Name"))
		}
		parts := make([]string, len(x.keys))
		for i, k := range x.keys {
			parts[i] = k + "=" + textOf(x.m[k])
		}
		return "@{" + strings.Join(parts, "; ") + "}"
	case psBlock:
		return string(x)
	case string:
		return x
	}
	return fmt.Sprint(v)
}

var psCompare = strings.Fields("eq ne gt ge lt le like notlike match notmatch contains notcontains in notin")

func trimCase(op string) string {
	if len(op) > 1 && (op[0] == 'i' || op[0] == 'c') && has(psCompare, op[1:]) {
		return op[1:]
	}
	return op
}

func psCmp(op string, a, b any) bool {
	op = trimCase(strings.ToLower(strings.TrimLeft(op, "-")))
	switch op {
	case "in", "notin", "contains", "notcontains":
		list, x := b, a
		if strings.HasSuffix(op, "contains") {
			list, x = a, b
		}
		hit := false
		for _, y := range psList(list) {
			if op == "in" || op == "notin" {
				hit = hit || psCmp("eq", x, y)
			} else {
				hit = hit || psCmp("eq", y, x)
			}
		}
		return hit != strings.HasPrefix(op, "not")
	case "like", "notlike":
		return fnmatch(textOf(a), textOf(b), true) != (op == "notlike")
	case "match", "notmatch":
		return compileSafe(textOf(b), "i").MatchString(clip(textOf(a), maxLine)) != (op == "notmatch")
	}
	c := 0
	switch {
	case isNum(a):
		n, ok := tryNumber(b)
		if !ok {
			return op == "ne"
		}
		if x, y := toF(a), toF(n); x < y {
			c = -1
		} else if x > y {
			c = 1
		}
	default:
		_, ba := a.(bool)
		_, bb := b.(bool)
		if ba || bb {
			x, y := truthy(a), truthy(b)
			if x != y {
				if c = -1; x {
					c = 1
				}
			}
		} else if a == nil || b == nil {
			return op == "eq" && a == nil && b == nil || op == "ne" && (a != nil || b != nil)
		} else {
			c = strings.Compare(strings.ToLower(textOf(a)), strings.ToLower(textOf(b)))
		}
	}
	switch op {
	case "eq":
		return c == 0
	case "ne":
		return c != 0
	case "gt":
		return c > 0
	case "ge":
		return c >= 0
	case "lt":
		return c < 0
	}
	return c <= 0
}

func unwrap(xs []any) any {
	if len(xs) == 0 {
		return nil
	}
	if len(xs) == 1 {
		return xs[0]
	}
	return xs
}

func getProp(v any, name string) any {
	low := strings.ToLower(name)
	switch x := v.(type) {
	case *psObj:
		hit := x.prop(name)
		if hit == nil && low == "count" {
			if x.typ != "Hashtable" {
				return int64(1)
			}
			return int64(len(x.keys))
		}
		return hit
	case []any:
		if low == "count" || low == "length" {
			return int64(len(x))
		}
		var got []any
		for _, y := range x {
			if p := getProp(y, name); p != nil {
				got = append(got, p)
			}
		}
		return unwrap(got)
	case string:
		if low == "length" {
			return int64(len([]rune(x)))
		}
	}
	if low == "count" {
		if v == nil {
			return int64(0)
		}
		return int64(1)
	}
	return nil
}

func strs(xs []string) []any {
	out := make([]any, len(xs))
	for i, x := range xs {
		out[i] = x
	}
	return out
}

func psMethod(v any, name string, args []any) any {
	s := textOf(v)
	a := make([]string, len(args))
	for i, x := range args {
		a[i] = textOf(x)
	}
	bad := func() { fail("Метод ", name, ": неверные аргументы") }
	need := func(n int) {
		if len(a) < n {
			bad()
		}
	}
	num := func(i int) int {
		n, err := strconv.Atoi(strings.TrimSpace(a[i]))
		if err != nil {
			bad()
		}
		return n
	}
	switch strings.ToLower(name) {
	case "toupper":
		return strings.ToUpper(s)
	case "tolower":
		return strings.ToLower(s)
	case "trim":
		return strings.TrimSpace(s)
	case "tostring":
		return s
	case "split":
		if len(a) == 0 {
			return strs(strings.Fields(s))
		}
		if a[0] == "" {
			return []any{s}
		}
		var out []string
		cur := ""
		for _, c := range s {
			if strings.ContainsRune(a[0], c) {
				out = append(out, cur)
				cur = ""
			} else {
				cur += string(c)
			}
		}
		return strs(append(out, cur))
	case "replace":
		need(2)
		if a[0] != "" && strings.Count(s, a[0])*len(a[1]) > psMaxSize*4 {
			fail("Значение слишком большое для тренажёра")
		}
		return psSized(strings.ReplaceAll(s, a[0], a[1]))
	case "contains":
		need(1)
		return strings.Contains(s, a[0])
	case "startswith":
		need(1)
		return strings.HasPrefix(s, a[0])
	case "endswith":
		need(1)
		return strings.HasSuffix(s, a[0])
	case "indexof":
		need(1)
		i := strings.Index(s, a[0])
		if i > 0 {
			i = len([]rune(s[:i]))
		}
		return int64(i)
	case "substring":
		need(1)
		r := []rune(s)
		from := max(0, min(num(0), len(r)))
		to := len(r)
		if len(a) > 1 {
			to = max(from, min(from+num(1), len(r)))
		}
		return string(r[from:to])
	}
	typ := "str"
	switch v.(type) {
	case nil:
		typ = "NoneType"
	case bool:
		typ = "bool"
	case int64:
		typ = "int"
	case float64:
		typ = "float"
	case []any:
		typ = "list"
	case *psObj:
		typ = "Obj"
	}
	fail("Method invocation failed because [", typ, "] does not contain a method named '", name, "'.")
	return nil
}

func sameVal(a, b any) bool {
	switch x := a.(type) {
	case *psObj:
		y, ok := b.(*psObj)
		if !ok || len(x.keys) != len(y.keys) {
			return false
		}
		for _, k := range x.keys {
			if !y.has(k) || !sameVal(x.m[k], y.m[k]) {
				return false
			}
		}
		return true
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !sameVal(x[i], y[i]) {
				return false
			}
		}
		return true
	}
	if isNum(a) && isNum(b) {
		return toF(a) == toF(b)
	}
	switch b.(type) {
	case *psObj, []any:
		return false
	}
	return a == b
}

func containsVal(xs []any, x any) bool {
	for _, y := range xs {
		if sameVal(x, y) {
			return true
		}
	}
	return false
}

// ─── JSON ───

func quoteJSON(s string) string {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	_ = e.Encode(s)
	return strings.TrimSuffix(b.String(), "\n")
}

func toJSONText(v any, ind string) string {
	next := ind + "  "
	wrap := func(open, shut string, parts []string) string {
		if len(parts) == 0 {
			return open + shut
		}
		return open + "\n" + next + strings.Join(parts, ",\n"+next) + "\n" + ind + shut
	}
	switch x := v.(type) {
	case nil:
		return "null"
	case bool:
		return iif(x, "true", "false")
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		if x == math.Trunc(x) && math.Abs(x) < 1e16 {
			return strconv.FormatFloat(x, 'f', 1, 64)
		}
		return strconv.FormatFloat(x, 'g', -1, 64)
	case []any:
		parts := make([]string, len(x))
		for i, y := range x {
			parts[i] = toJSONText(y, next)
		}
		return wrap("[", "]", parts)
	case *psObj:
		parts := make([]string, len(x.keys))
		for i, k := range x.keys {
			parts[i] = quoteJSON(k) + ": " + toJSONText(x.m[k], next)
		}
		return wrap("{", "}", parts)
	}
	return quoteJSON(textOf(v))
}

func fromJSONText(s string) any {
	d := json.NewDecoder(strings.NewReader(s))
	d.UseNumber()
	bad := func(err error) { fail("Conversion from JSON failed: ", err.Error()) }
	var read func(depth int) any
	read = func(depth int) any {
		if depth > 100 {
			fail("Слишком глубокая вложенность")
		}
		t, err := d.Token()
		if err != nil {
			bad(err)
		}
		switch x := t.(type) {
		case json.Delim:
			if x == '{' {
				o := obj("Custom")
				for d.More() {
					k, err := d.Token()
					if err != nil {
						bad(err)
					}
					o.set(k.(string), read(depth+1))
				}
				if _, err := d.Token(); err != nil {
					bad(err)
				}
				return o
			}
			l := []any{}
			for d.More() {
				l = append(l, read(depth+1))
			}
			if _, err := d.Token(); err != nil {
				bad(err)
			}
			return l
		case json.Number:
			return jsonNum(x)
		default:
			return x
		}
	}
	v := read(0)
	if d.More() {
		fail("Conversion from JSON failed: Extra data")
	}
	return v
}

func jsonNum(x json.Number) any {
	if n, err := x.Int64(); err == nil {
		return n
	}
	f, _ := x.Float64()
	return f
}

// plainVal — значение, прочитанное из сохранённого состояния.
func plainVal(raw json.RawMessage) any {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var v any
	if d.Decode(&v) != nil {
		return nil
	}
	return fixNums(v)
}

func fixNums(v any) any {
	switch x := v.(type) {
	case json.Number:
		return jsonNum(x)
	case []any:
		for i := range x {
			x[i] = fixNums(x[i])
		}
	case map[string]any:
		return nil
	}
	return v
}

// ─── разбор ───

type psTok struct {
	kind, val  string
	glued      bool
	start, end int
}

var (
	rxPsWS    = regexp.MustCompile(`^(?:[ \t\r]+|#[^\n]*)`)
	rxPsNum   = regexp.MustCompile(`^\d+(?:\.\d+)?(?:[kmgKMG][bB])?`)
	rxPsSQ    = regexp.MustCompile(`^'(?:''|[^'])*'`)
	rxPsDQ    = regexp.MustCompile("^\"(?:`.|\"\"|[^\"`])*\"")
	rxPsVar   = regexp.MustCompile(`(?i)^\$(?:env:[\p{L}\p{N}_]+|\{[\p{L}\p{N}_]+\}|[\p{L}\p{N}_]+|\?)`)
	rxPsPunct = regexp.MustCompile(`^(?:&&|\|\||>>|2>|[|(){},=>]|@\{|@\(|\$\(|\+=)`)
	rxPsOper  = regexp.MustCompile(`(?i)^-(?:[ic]?(?:notcontains|contains|notmatch|notlike|notin|match|like|eq|ne|gt|ge|lt|le|in|and|or|not|replace|split|join))`)
	rxPsParam = regexp.MustCompile(`(?i)^-[A-Z][\p{L}\p{N}_]*:?`)
	rxPsWord  = regexp.MustCompile(`^[^\s|(){},;=>'"$]+`)
)

func wordChar(s string) bool {
	for _, r := range s {
		return r == '_' || r >= '0' && r <= '9' || r|32 >= 'a' && r|32 <= 'z' || r > 127
	}
	return false
}

func psLex(text string) []psTok {
	var out []psTok
	for i := 0; i < len(text); {
		s := text[i:]
		kind, val := "", ""
		take := func(k string, rx *regexp.Regexp, ok func(rest string) bool) bool {
			m := rx.FindString(s)
			if m == "" || ok != nil && !ok(s[len(m):]) {
				return false
			}
			kind, val = k, m
			return true
		}
		switch {
		case take("ws", rxPsWS, nil):
		case s[0] == '\n' || s[0] == ';':
			kind, val = "nl", s[:1]
		case take("num", rxPsNum, func(r string) bool {
			return !(wordChar(r) || r != "" && strings.IndexByte(`*\:-`, r[0]) >= 0 || strings.HasPrefix(r, ".") && !strings.HasPrefix(r, ".."))
		}):
		case take("sq", rxPsSQ, nil), take("dq", rxPsDQ, nil), take("var", rxPsVar, nil):
		case strings.HasPrefix(s, ".."):
			kind, val = "range", ".."
		case take("punct", rxPsPunct, nil):
		case take("oper", rxPsOper, func(r string) bool { return !wordChar(r) && !strings.HasPrefix(r, "-") }):
		case take("param", rxPsParam, nil), take("word", rxPsWord, nil):
		default:
			fail("Не закрыта кавычка или лишний символ возле: ", clip(s, 15))
		}
		glued := i > 0 && !space(text[i-1])
		if kind != "ws" {
			out = append(out, psTok{kind, val, glued, i, i + len(val)})
		}
		i += len(val)
	}
	return out
}
