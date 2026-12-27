package api

import (
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/store"
)

const epBig = math.MaxInt

// epIn — проверка полей тела запроса в духе pydantic.
type epIn struct {
	m   M
	err error
}

func (c *ctx) epBody() (*epIn, error) {
	m, err := c.body()
	if err != nil {
		return nil, err
	}
	return &epIn{m: m}, nil
}

func (b *epIn) bad(k string) {
	if b.err == nil {
		b.err = herr(422, "invalid "+k)
	}
}

func (b *epIn) has(k string) bool {
	_, ok := b.m[k]
	return ok
}

// s — строка; required — поле обязательно.
func (b *epIn) s(k, def string, required bool, lo, hi int) string {
	v, ok := b.m[k]
	if !ok {
		if required {
			b.bad(k)
		}
		return def
	}
	s, isStr := v.(string)
	if !isStr {
		b.bad(k)
		return def
	}
	if n := rlen(s); n < lo || hi > 0 && n > hi {
		b.bad(k)
	}
	return s
}

func (b *epIn) optS(k string, hi int) *string {
	if b.m[k] == nil {
		return nil
	}
	s := b.s(k, "", true, 0, hi)
	return &s
}

func (b *epIn) i(k string, def int, required bool, lo, hi int) int {
	v, ok := b.m[k]
	if !ok {
		if required {
			b.bad(k)
		}
		return def
	}
	n, valid := epInt(v)
	if !valid || n < lo || n > hi {
		b.bad(k)
		return def
	}
	return n
}

func (b *epIn) optI(k string, lo, hi int) *int {
	if b.m[k] == nil {
		return nil
	}
	n := b.i(k, 0, true, lo, hi)
	return &n
}

func (b *epIn) flag(k string, def, required bool) bool {
	v, ok := b.m[k]
	if !ok {
		if required {
			b.bad(k)
		}
		return def
	}
	switch x := v.(type) {
	case bool:
		return x
	case float64:
		if x == 0 || x == 1 {
			return x == 1
		}
	case string:
		switch strings.ToLower(x) {
		case "1", "true", "yes", "on", "t", "y":
			return true
		case "0", "false", "no", "off", "f", "n":
			return false
		}
	}
	b.bad(k)
	return def
}

func (b *epIn) list(k string, hi int) []any {
	v, ok := b.m[k]
	if !ok {
		return nil
	}
	xs, isList := v.([]any)
	if !isList || hi > 0 && len(xs) > hi {
		b.bad(k)
		return nil
	}
	return xs
}

func epInt(v any) (int, bool) {
	switch x := v.(type) {
	case float64:
		if x == math.Trunc(x) && math.Abs(x) < 1e15 {
			return int(x), true
		}
	case int:
		return x, true
	case int64:
		return int(x), true
	case bool:
		return b2i(x), true
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(x))
		return n, err == nil
	}
	return 0, false
}

func (c *ctx) epQHas(k string) bool {
	_, ok := c.r.URL.Query()[k]
	return ok
}

func (c *ctx) epQInt(k string, def int) (int, error) {
	if !c.epQHas(k) {
		return def, nil
	}
	n, err := strconv.Atoi(strings.TrimSpace(c.q(k)))
	if err != nil {
		return 0, herr(422, "invalid "+k)
	}
	return n, nil
}

func (c *ctx) epQOpt(k string) (*int, error) {
	if !c.epQHas(k) {
		return nil, nil
	}
	n, err := c.epQInt(k, 0)
	return &n, err
}

func (c *ctx) epQBool(k string, def bool) (bool, error) {
	if !c.epQHas(k) {
		return def, nil
	}
	b := &epIn{m: M{k: c.q(k)}}
	v := b.flag(k, def, true)
	return v, b.err
}

func (c *ctx) epQStr(k string, hi int) (string, error) {
	v := c.q(k)
	if rlen(v) > hi {
		return "", herr(422, "invalid "+k)
	}
	return v, nil
}

func epLower(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

func epSorted(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func epSet(words string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(words) {
		out[w] = true
	}
	return out
}

func epMarks(n int) string { return strings.TrimSuffix(strings.Repeat("?,", n), ",") }

func epID(v any) int64 { return int64(num(v)) }

// epPyStr — str() Python для скаляров JSON.
func epPyStr(v any) string {
	switch x := v.(type) {
	case bool:
		if x {
			return "True"
		}
		return "False"
	case nil:
		return "None"
	}
	return str(v)
}

func epOr(v any) string {
	if !truthy(v) {
		return ""
	}
	return epPyStr(v)
}

func epOrAny(v any, def any) any {
	if truthy(v) {
		return v
	}
	return def
}

func epDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

func epFold(s string) string {
	return strings.ReplaceAll(strings.ToLower(s), "ß", "ss")
}

func epWordRune(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r) }

func epRepTarget(n int) bool { return n == 5 || n == 10 || n == 15 || n == 20 }

func (c *ctx) epLog(section, ref string, score *int, ok bool) error {
	_, err := c.log(store.StudyEvent{Section: section, Lang: "en", Ref: ref, Score: score, OK: store.Bool(ok)})
	return err
}
