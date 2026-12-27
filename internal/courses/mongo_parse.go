package courses

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Учебный MongoDB: язык mongosh поверх документов в памяти. Ни сети, ни eval.

const (
	mongoMaxDocs  = 20000
	mongoMaxSteps = 400000
)

type mongoError string

func (e mongoError) Error() string { return string(e) }

func mfail(format string, a ...any) { panic(mongoError(fmt.Sprintf(format, a...))) }

type (
	objectID  string
	mongoDate string
	missingT  struct{}
	mregex    struct {
		re  *regexp.Regexp
		src string
	}
	// mdoc — документ с порядком полей.
	mdoc struct {
		keys []string
		m    map[string]any
	}
	mcall struct {
		name string
		args []any
	}
	mstmt struct {
		coll  string
		calls []mcall
	}
)

var missing = missingT{}

func newDoc(kv ...any) *mdoc {
	d := &mdoc{m: map[string]any{}}
	for i := 0; i+1 < len(kv); i += 2 {
		d.set(kv[i].(string), kv[i+1])
	}
	return d
}

func (d *mdoc) set(k string, v any) {
	if _, ok := d.m[k]; !ok {
		d.keys = append(d.keys, k)
	}
	d.m[k] = v
}

func (d *mdoc) del(k string) {
	if _, ok := d.m[k]; !ok {
		return
	}
	delete(d.m, k)
	for i, x := range d.keys {
		if x == k {
			d.keys = append(d.keys[:i:i], d.keys[i+1:]...)
			return
		}
	}
}

func (d *mdoc) has(k string) bool { _, ok := d.m[k]; return ok }

func mcopy(v any) any {
	switch x := v.(type) {
	case *mdoc:
		d := &mdoc{keys: append([]string(nil), x.keys...), m: make(map[string]any, len(x.m))}
		for k, y := range x.m {
			d.m[k] = mcopy(y)
		}
		return d
	case []any:
		out := make([]any, len(x))
		for i, y := range x {
			out[i] = mcopy(y)
		}
		return out
	}
	return v
}

var (
	rxEscaped = regexp.MustCompile(`\\.|\[(?:\\.|[^\]])*\]`)
	rxGroups  = regexp.MustCompile(`\)\s*[*+{]`)
	rxRepeats = regexp.MustCompile(`[*+]|\{\d*,\d*\}`)
)

func newMregex(src, flags string) *mregex {
	bare := rxEscaped.ReplaceAllString(src, "x")
	if len(src) > 200 || rxGroups.MatchString(bare) || len(rxRepeats.FindAllString(bare, -1)) > 3 {
		mfail("регулярное выражение слишком сложное: не больше трёх повторов и без повтора групп")
	}
	pre := ""
	if strings.Contains(flags, "i") {
		pre = "(?i)"
	}
	re, err := regexp.Compile(pre + src)
	if err != nil {
		mfail("регулярное выражение: %v", err)
	}
	return &mregex{re, "/" + src + "/" + flags}
}

type mtok struct {
	kind string // num str name punct regex end
	val  any
}

func (t mtok) text() string {
	if s, ok := t.val.(string); ok {
		return s
	}
	return mongoShow(t.val, 0, func() {})
}

var (
	mWS    = regexp.MustCompile(`(?s)^(?:\s+|//[^\n]*|/\*.*?\*/)`)
	mNum   = regexp.MustCompile(`^-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?`)
	mStr   = regexp.MustCompile(`(?s)^(?:"(?:\\.|[^"\\\n])*"|'(?:\\.|[^'\\\n])*')`)
	mName  = regexp.MustCompile(`^[\p{L}_$][\p{L}\p{N}_$]*`)
	mRegex = regexp.MustCompile(`^/((?:\\.|[^/\\\n])+)/([a-z]*)`)
	mEsc   = regexp.MustCompile(`(?s)\\(.)`)
)

func mtokens(text string) []mtok {
	var out []mtok
	for i := 0; i < len(text); {
		s := text[i:]
		if s[0] == '/' && !strings.HasPrefix(s, "//") && !strings.HasPrefix(s, "/*") {
			ok := len(out) == 0
			if !ok {
				switch out[len(out)-1].val {
				case "(", ":", ",", "[":
					ok = true
				}
			}
			if m := mRegex.FindStringSubmatch(s); ok && m != nil {
				out = append(out, mtok{"regex", newMregex(m[1], m[2])})
				i += len(m[0])
				continue
			}
		}
		if m := mWS.FindString(s); m != "" {
			i += len(m)
		} else if m := mNum.FindString(s); m != "" {
			i += len(m)
			if n, err := strconv.ParseInt(m, 10, 64); err == nil && !strings.ContainsAny(m, ".eE") {
				out = append(out, mtok{"num", n})
			} else {
				f, _ := strconv.ParseFloat(m, 64)
				out = append(out, mtok{"num", f})
			}
		} else if m := mStr.FindString(s); m != "" {
			i += len(m)
			out = append(out, mtok{"str", mEsc.ReplaceAllStringFunc(m[1:len(m)-1], func(e string) string {
				switch e[1:] {
				case "n":
					return "\n"
				case "t":
					return "\t"
				}
				return e[1:]
			})})
		} else if m := mName.FindString(s); m != "" {
			i += len(m)
			out = append(out, mtok{"name", m})
		} else if strings.IndexByte("{}[]():,.;", s[0]) >= 0 {
			i++
			out = append(out, mtok{"punct", s[:1]})
		} else {
			r, _ := utf8.DecodeRuneInString(s)
			mfail("не понимаю символ «%c» возле: '%s'", r, cutRunes(s, 20))
		}
	}
	return out
}

type mparser struct {
	toks  []mtok
	i     int
	depth int
}

func (p *mparser) peek() mtok {
	if p.i < len(p.toks) {
		return p.toks[p.i]
	}
	return mtok{"end", "конец"}
}
func (p *mparser) next() mtok { t := p.peek(); p.i++; return t }
func (p *mparser) is(ch string) bool {
	t := p.peek()
	return t.kind == "punct" && t.val == ch
}
func (p *mparser) expect(ch string) {
	if t := p.next(); t.kind != "punct" || t.val != ch {
		mfail("ожидалось «%s», а встретилось «%s»: проверь скобки и запятые", ch, t.text())
	}
}

func (p *mparser) value() any {
	p.depth++
	defer func() { p.depth-- }()
	if p.depth > 200 {
		mfail("слишком глубокая вложенность")
	}
	t := p.next()
	switch t.kind {
	case "num", "str", "regex":
		return t.val
	case "name":
		switch v := t.val.(string); v {
		case "true":
			return true
		case "false":
			return false
		case "null", "undefined":
			return nil
		case "new":
			return p.value()
		case "ObjectId", "ISODate", "Date", "NumberInt", "NumberLong", "NumberDecimal":
			args := p.args()
			var arg any = "2026-11-21T10:00:00Z"
			if len(args) > 0 {
				arg = args[0]
			}
			switch v {
			case "ObjectId":
				return objectID(mstr(arg))
			case "ISODate", "Date":
				return mongoDate(mstr(arg))
			}
			return arg
		default:
			mfail("неизвестное слово «%s»: строки пишут в кавычках", v)
		}
	}
	switch t.val {
	case "{":
		d := newDoc()
		for !p.is("}") {
			k := p.next()
			if k.kind != "name" && k.kind != "str" && k.kind != "num" {
				mfail("ожидалось имя поля, а встретилось «%s»", k.text())
			}
			if k.kind == "name" && p.is(".") {
				mfail("поле с точкой берут в кавычки: \"%s....\"", k.text())
			}
			p.expect(":")
			d.set(k.text(), p.value())
			if !p.is("}") {
				p.expect(",")
			}
		}
		p.next()
		return d
	case "[":
		a := []any{}
		for !p.is("]") {
			a = append(a, p.value())
			if !p.is("]") {
				p.expect(",")
			}
		}
		p.next()
		return a
	}
	mfail("неожиданное «%s»", t.text())
	return nil
}

func (p *mparser) args() []any {
	p.expect("(")
	var out []any
	for !p.is(")") {
		out = append(out, p.value())
		if !p.is(")") {
			p.expect(",")
		}
	}
	p.next()
	return out
}

func (p *mparser) statements() []mstmt {
	var out []mstmt
	for p.i < len(p.toks) {
		if p.is(";") {
			p.next()
			continue
		}
		t := p.next()
		if t.kind == "name" && t.val == "show" {
			if w := p.next().text(); w != "collections" && w != "tables" {
				mfail("поддерживается show collections")
			}
			out = append(out, mstmt{"", []mcall{{"getCollectionNames", nil}}})
			continue
		}
		if t.kind != "name" || t.val != "db" {
			mfail("команда начинается с db.<коллекция>, а не с «%s»", t.text())
		}
		p.expect(".")
		path := []string{p.next().text()}
		var calls []mcall
		for {
			if p.is("(") {
				name := path[len(path)-1]
				path = path[:len(path)-1]
				calls = append(calls, mcall{name, p.args()})
				if p.is(".") {
					p.next()
					path = append(path, p.next().text())
					continue
				}
				break
			}
			if p.is(".") {
				p.next()
				path = append(path, p.next().text())
				continue
			}
			mfail("у db.%s нет вызова метода: добавь ()", strings.Join(path, "."))
		}
		coll := strings.Join(path, ".")
		if coll == "" && calls[0].name == "getCollection" && len(calls[0].args) > 0 && len(calls) > 1 {
			coll = mstr(calls[0].args[0])
			calls = calls[1:]
		}
		out = append(out, mstmt{coll, calls})
	}
	return out
}
