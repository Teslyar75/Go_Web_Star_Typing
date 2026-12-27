package api

import (
	"encoding/json"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/content"
)

func llLang(code string) (*content.Language, *content.Vocab, error) {
	if l := content.Lang(code); l != nil {
		return l, content.Dict(code), nil
	}
	if content.Lang(strings.ToLower(code)) != nil {
		return nil, nil, herr(503, M{"code": "language_plugin_unavailable", "message": "Плагин языка " + code + " не загрузился."})
	}
	return nil, nil, herr(404, "unknown learning language")
}

func (c *ctx) llLang() (*content.Language, *content.Vocab, error) { return llLang(c.param("code")) }

// llBody — тело запроса с проверкой полей как у pydantic.
type llBody struct {
	m   M
	err error
}

func (c *ctx) llBody() (*llBody, error) {
	defer c.r.Body.Close()
	var m M
	if err := json.NewDecoder(c.r.Body).Decode(&m); err != nil || m == nil {
		if err == io.EOF {
			return nil, herr(422, "body required")
		}
		return nil, herr(422, "invalid json")
	}
	return &llBody{m: m}, nil
}

func (b *llBody) bad(k string) {
	if b.err == nil {
		b.err = herr(422, "invalid "+k)
	}
}

func (b *llBody) field(k string, required bool) (any, bool) {
	v, ok := b.m[k]
	if !ok {
		if required {
			b.bad(k)
		}
		return nil, false
	}
	return v, true
}

func (b *llBody) str(k, def string, required bool) string {
	v, ok := b.field(k, required)
	if !ok {
		return def
	}
	s, isStr := v.(string)
	if !isStr {
		b.bad(k)
		return def
	}
	return s
}

func (b *llBody) sized(k string, lo, hi int) string {
	s := b.str(k, "", true)
	if n := rlen(s); n < lo || n > hi {
		b.bad(k)
	}
	return s
}

func llInt(v any) (int, bool) {
	switch x := v.(type) {
	case float64:
		if x != math.Trunc(x) || math.Abs(x) > 1<<53 {
			return 0, false
		}
		return int(x), true
	case bool:
		return b2i(x), true
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(x))
		return n, err == nil
	}
	return 0, false
}

func (b *llBody) int(k string, def int, required bool) int {
	v, ok := b.field(k, required)
	if !ok {
		return def
	}
	n, valid := llInt(v)
	if !valid {
		b.bad(k)
		return def
	}
	return n
}

func (b *llBody) optInt(k string) *int {
	v, ok := b.m[k]
	if !ok || v == nil {
		return nil
	}
	n := b.int(k, 0, false)
	return &n
}

func llBool(v any) (bool, bool) {
	switch x := v.(type) {
	case bool:
		return x, true
	case float64:
		if x == 0 || x == 1 {
			return x == 1, true
		}
	case string:
		switch strings.ToLower(x) {
		case "1", "true", "yes", "on", "t", "y":
			return true, true
		case "0", "false", "no", "off", "f", "n":
			return false, true
		}
	}
	return false, false
}

func (b *llBody) bool(k string, def bool) bool {
	v, ok := b.field(k, false)
	if !ok {
		return def
	}
	r, valid := llBool(v)
	if !valid {
		b.bad(k)
		return def
	}
	return r
}

func (b *llBody) strs(k string) []string {
	v, ok := b.field(k, false)
	if !ok {
		return []string{}
	}
	xs, isList := v.([]any)
	if !isList {
		b.bad(k)
		return nil
	}
	out := make([]string, 0, len(xs))
	for _, x := range xs {
		s, isStr := x.(string)
		if !isStr {
			b.bad(k)
			return nil
		}
		out = append(out, s)
	}
	return out
}

// llQInt — целое из query без границ.
func (c *ctx) llQInt(k string, def int) (int, error) {
	v, ok := c.r.URL.Query()[k]
	if !ok || len(v) == 0 {
		return def, nil
	}
	n, err := strconv.Atoi(strings.TrimSpace(v[0]))
	if err != nil {
		return 0, herr(422, "invalid "+k)
	}
	return n, nil
}

func (c *ctx) llQRange(k string, def, lo, hi int) (int, error) {
	n, err := c.llQInt(k, def)
	if err != nil {
		return 0, err
	}
	if n < lo || n > hi {
		return 0, herr(422, "invalid "+k)
	}
	return n, nil
}

func llCasefold(s string) string { return strings.ReplaceAll(strings.ToLower(s), "ß", "ss") }

func llNeedle(s string) string { return llCasefold(strings.TrimSpace(s)) }

func llPct(have, total int) int {
	return int(math.RoundToEven(float64(have*100) / float64(total)))
}

func llHave(slugs []string, known map[string]bool) int {
	n := 0
	for _, s := range slugs {
		if known[s] {
			n++
		}
	}
	return n
}

func llKeys(m M) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func llNonNil[T any](xs []T) []T {
	if xs == nil {
		return []T{}
	}
	return xs
}

func llGet(m M, k string, def any) any {
	if v, ok := m[k]; ok {
		return v
	}
	return def
}

// llGlossLang — язык перевода карточек; сервер держит интерфейс движка на русском.
func llGlossLang(settings M) string {
	want := orS(settings["gloss_lang"], "ui")
	switch want {
	case "ru", "uk", "en", "de", "es", "fr", "it":
		return want
	}
	return "ru"
}

func llGlosses(w *content.Word, lang string) []string {
	for _, code := range []string{lang, "ru", "en"} {
		out := []string{}
		for _, v := range w.Tr[code] {
			if v != "" && len(out) < 3 {
				if lang == "ru" {
					v = strings.TrimSpace(v)
				}
				out = append(out, v)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	return []string{}
}
