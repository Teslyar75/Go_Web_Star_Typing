package api

import (
	"context"
	"encoding/json"
	"errors"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
)

var qtTemplates = map[string][]string{
	"en": {"QoD"},
	"de": {"Zitat des Tages"},
	"fr": {"Citation du jour"},
	"es": {"Cita del día", "Cita del dia"},
	"it": {"Qotd", "Citazione del giorno"},
	"ru": {"Избранная цитата", "Цитата дня"},
	"uk": {"Цитата дня"},
}

const qtSpace = `[\s\p{Z}\x{85}\x{1c}-\x{1f}]`

func qtRe(s string) *regexp.Regexp { return regexp.MustCompile(strings.ReplaceAll(s, `\s`, qtSpace)) }

var (
	qtFile    = qtRe(`(?i)\[\[(?:File|Image|Bild|Fichier|Файл|Изображение):[^\]]*\]\]`)
	qtSpan    = qtRe(`(?is)<span\b[^>]*>(.*?)</span>`)
	qtTag     = qtRe(`<[^>]+>`)
	qtLink    = qtRe(`\[\[([^\]|]+)(?:\|([^\]]+))?\]\]`)
	qtTpl     = qtRe(`\{\{[^{}]*\}\}`)
	qtWS      = qtRe(`\s+`)
	qtAnyTag  = qtRe(`<([^>]*)>`)
	qtFloat   = qtRe(`(?is)<div[^>]*float\s*:\s*right[^>]*>(.*?)</div>`)
	qtBlock   = qtRe(`(?is)<blockquote\b[^>]*>(.*?)</blockquote>`)
	qtSkip    = qtRe(`(?i)^(modifier|modificar|edit|citation au hasard|pour le|selected|featured)`)
	qtMagic   = qtRe(`__[A-Z_]+__`)
	qtTail    = qtRe(`\s*[„”»]\s+.*$`)
	qtCite    = qtRe(`(?is)<cite[^>]*>(.*?)</cite>`)
	qtDash    = qtRe(`(?is)(?:—|–)\s*(?:&nbsp;|\s)*\[\[([^\]|]+)(?:\|([^\]]+))?\]\]`)
	qtBr      = qtRe(`(?is)\[\[([^\]|]+)(?:\|([^\]]+))?\]\]\s*,<br`)
	qtNotAuth = qtRe(`(?i)(citation|citazione|zitat|цитат|quote of the day)`)
	qtNone    = qtRe(`(?i)(ще не обрано|не обрано|no quote.*chosen|not yet chosen|noch nicht gewählt|pas encore choisi)`)
	qtSplit   = qtRe(`[„”]\s*|\s+[—–]\s+`)
)

func qtLinkText(m []string) string {
	if m[2] != "" {
		return m[2]
	}
	return m[1]
}

func qtPlain(raw string) string {
	t := qtFile.ReplaceAllString(raw, " ")
	t = qtSpan.ReplaceAllString(t, "$1")
	t = qtTag.ReplaceAllString(t, " ")
	t = qtLink.ReplaceAllStringFunc(t, func(s string) string { return qtLinkText(qtLink.FindStringSubmatch(s)) })
	t = qtTpl.ReplaceAllString(t, " ")
	t = strings.ReplaceAll(strings.ReplaceAll(t, "'''", ""), "''", "")
	t = strings.ReplaceAll(html.UnescapeString(t), "\u00a0", " ")
	return strings.TrimSpace(qtWS.ReplaceAllString(t, " "))
}

func qtLines(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		switch r {
		case '\n', '\r', '\v', '\f', 0x1c, 0x1d, 0x1e, 0x85, 0x2028, 0x2029:
			return true
		}
		return false
	})
}

func qtFits(s string) bool { n := rlen(s); return n >= 40 && n <= 800 }

func qtLongest(xs []string) string {
	best := ""
	for _, x := range xs {
		if rlen(x) > rlen(best) {
			best = x
		}
	}
	return best
}

// qtSentences делит текст после .!? и по кавычкам и тире.
func qtSentences(s string) []string {
	rs := []rune(s)
	var out []string
	start := 0
	for i := 0; i < len(rs); i++ {
		if i > 0 && strings.ContainsRune(".!?", rs[i-1]) && unicode.IsSpace(rs[i]) {
			out = append(out, string(rs[start:i]))
			for i < len(rs) && unicode.IsSpace(rs[i]) {
				i++
			}
			start = i
		}
	}
	out = append(out, string(rs[start:]))
	var parts []string
	for _, o := range out {
		parts = append(parts, qtSplit.Split(o, -1)...)
	}
	return parts
}

func qtAuthor(s string) string {
	return strings.Trim(strings.TrimLeft(s, "—–-"), " ,")
}

func qtParse(wiki string) (string, string) {
	wiki = qtAnyTag.ReplaceAllStringFunc(wiki, func(s string) string {
		return "<" + qtWS.ReplaceAllString(s[1:len(s)-1], " ") + ">"
	})
	author := ""
	if m := qtFloat.FindStringSubmatch(wiki); m != nil {
		author = qtAuthor(qtPlain(m[1]))
	}
	quote := ""
	if m := qtBlock.FindStringSubmatch(wiki); m != nil {
		quote = qtPlain(m[1])
	}
	if quote == "" {
		var cells []string
		for _, line := range qtLines(wiki) {
			line = strings.TrimSpace(line)
			if !strings.HasPrefix(line, "|") {
				continue
			}
			last := ""
			for _, p := range strings.Split(line, "|") {
				if strings.TrimSpace(p) != "" {
					last = p
				}
			}
			if cand := qtPlain(last); qtFits(cand) {
				cells = append(cells, cand)
			}
		}
		quote = qtLongest(cells)
	}
	if quote == "" {
		for _, line := range qtLines(wiki) {
			if cand := qtPlain(line); qtFits(cand) && !qtSkip.MatchString(cand) {
				quote = cand
				break
			}
		}
	}
	if quote == "" {
		cleaned := qtPlain(wiki)
		for _, mk := range []string{"Citazione del giorno", "Citation du jour", "Zitat des Tages", "Цитата дня", "Избранная цитата", "Qotd"} {
			cleaned = strings.ReplaceAll(cleaned, mk, " ")
		}
		cleaned = qtMagic.ReplaceAllString(cleaned, " ")
		var cands []string
		for _, p := range qtSentences(cleaned) {
			if strings.TrimSpace(p) == "" {
				continue
			}
			if p = strings.Trim(p, ` "“”„'`); qtFits(p) {
				cands = append(cands, p)
			}
		}
		quote = qtLongest(cands)
	}
	quote = strings.TrimSpace(qtTail.ReplaceAllString(quote, ""))
	if author != "" && strings.HasSuffix(quote, author) {
		quote = strings.Trim(strings.TrimSuffix(quote, author), ` —–.,"“”„`)
	}
	if quote == "" {
		return "", ""
	}
	if author == "" {
		for i, re := range []*regexp.Regexp{qtCite, qtDash, qtBr} {
			m := re.FindStringSubmatch(wiki)
			if m == nil {
				continue
			}
			if i == 0 {
				v := qtPlain(m[1])
				if rlen(v) > 80 || strings.HasPrefix(quote, v) {
					continue
				}
				author = v
			} else {
				author = qtPlain(qtLinkText(m))
			}
			if author = qtAuthor(author); author != "" {
				break
			}
		}
	}
	if author == "" {
		if _, tail, ok := strings.Cut(qtPlain(wiki), quote); ok {
			tail = strings.Trim(qtMagic.ReplaceAllString(tail, " "), " \n—–\"“”„")
			if n := rlen(tail); n >= 2 && n <= 80 && !qtNotAuth.MatchString(tail) {
				author = tail
			}
		}
	}
	return quote, author
}

var qtFetch = func(cx context.Context, u string) (any, error) {
	cx, cancel := context.WithTimeout(cx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(cx, "GET", u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "StarTypingQuoteOfDay/0.2 (educational, no key)")
	req.Header.Set("Accept", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, errors.New(resp.Status)
	}
	var v any
	err = json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&v)
	return v, err
}

type qtQuote struct {
	ID            string `json:"id"`
	Text          string `json:"text"`
	Author        string `json:"author"`
	Lang          string `json:"lang"`
	RequestedLang string `json:"requested_lang"`
	Source        string `json:"source"`
	SourceURL     string `json:"source_url"`
	License       string `json:"license"`
	Date          string `json:"date"`
	Note          string `json:"note"`
}

var (
	qtMu    sync.Mutex
	qtCache = map[string]qtQuote{}
)

func qtDay() string { return time.Now().UTC().Format("2006-01-02") }

func qtWiki(cx context.Context, lang string) (qtQuote, bool) {
	host := "https://" + lang + ".wikiquote.org/"
	for _, tpl := range qtTemplates[lang] {
		q := url.Values{"action": {"expandtemplates"}, "text": {"{{" + tpl + "}}"}, "prop": {"wikitext"}, "format": {"json"}, "formatversion": {"2"}}
		data, err := qtFetch(cx, host+"w/api.php?"+q.Encode())
		if err != nil {
			continue
		}
		text, author := qtParse(str(obj(obj(data)["expandtemplates"])["wikitext"]))
		if text == "" || qtNone.MatchString(text) {
			continue
		}
		d := qtDay()
		return qtQuote{ID: lang + "-" + d, Text: text, Author: author, Lang: lang, RequestedLang: lang,
			Source: "wikiquote", SourceURL: host, License: "CC BY-SA 4.0 · Wikiquote", Date: d}, true
	}
	return qtQuote{}, false
}

func qtZen(cx context.Context, lang string) (qtQuote, error) {
	data, err := qtFetch(cx, "https://zenquotes.io/api/today")
	if err != nil {
		return qtQuote{}, herr(503, "both quote sources unavailable")
	}
	rows := arr(data)
	if len(rows) == 0 {
		return qtQuote{}, herr(503, "quote source returned nothing")
	}
	r := obj(rows[0])
	text := strings.TrimSpace(str(r["q"]))
	if text == "" {
		return qtQuote{}, herr(503, "quote source returned nothing")
	}
	d := str(r["date"])
	if d == "" {
		d = qtDay()
	}
	return qtQuote{ID: "zen-" + d, Text: text, Author: strings.TrimSpace(str(r["a"])), Lang: "en", RequestedLang: lang,
		Source: "zenquotes", SourceURL: "https://zenquotes.io/", License: "ZenQuotes free tier · атрибуция обязательна", Date: d,
		Note: "Для этого языка цитата дня пока недоступна — показана английская."}, nil
}

func qtMyMemory(cx context.Context, text, src, dst string) (string, error) {
	q := url.Values{"q": {cut(text, 480)}, "langpair": {src + "|" + dst}}
	req, err := http.NewRequestWithContext(cx, "GET", "https://api.mymemory.translated.net/get?"+q.Encode(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "StarTypingWeb/0.8")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", errors.New(resp.Status)
	}
	var data M
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&data); err != nil {
		return "", err
	}
	res := strings.TrimSpace(str(obj(data["responseData"])["translatedText"]))
	if getI(data, "responseStatus", 200) != 200 || res == "" || strings.Contains(strings.ToUpper(res), "MYMEMORY WARNING") {
		return "", errors.New("mymemory unavailable")
	}
	return res, nil
}

func qtTranslate(cx context.Context, text, src, dst string) string {
	stub := "[" + dst + "] " + text
	if locOffline() {
		return stub
	}
	sl := src
	if sl == "" || sl == "und" {
		sl = "auto"
	}
	try := func(fn func(context.Context, string, string, string) (string, error)) string {
		t, cancel := context.WithTimeout(cx, 8*time.Second)
		defer cancel()
		out, err := fn(t, text, sl, dst)
		if err != nil {
			return ""
		}
		return out
	}
	if out := try(func(c context.Context, t, s, d string) (string, error) {
		return locGoogle(c, t, url.QueryEscape(s), url.QueryEscape(d))
	}); out != "" {
		return out
	}
	if sl != "auto" {
		if out := try(qtMyMemory); out != "" {
			return out
		}
	}
	return stub
}

func (c *ctx) qtParam(k, def string, lo, hi int) (string, error) {
	v := c.qs(k, def)
	if n := rlen(v); n < lo || n > hi {
		return "", herr(422, "invalid "+k)
	}
	return v, nil
}

func init() {
	on("GET", "/api/quotes/daily", func(c *ctx) (any, error) {
		lang, err := c.qtParam("lang", "en", 2, 2)
		if err != nil {
			return nil, err
		}
		lang = cut(strings.ToLower(strings.TrimSpace(lang)), 2)
		if qtTemplates[lang] == nil {
			lang = "en"
		}
		day := qtDay()
		key := lang + "|" + day
		if !c.qb("refresh") {
			qtMu.Lock()
			q, ok := qtCache[key]
			qtMu.Unlock()
			if ok {
				return q, nil
			}
		}
		q, ok := qtWiki(c, lang)
		if !ok {
			if q, err = qtZen(c, lang); err != nil {
				return nil, err
			}
		}
		qtMu.Lock()
		for k := range qtCache {
			if !strings.HasSuffix(k, day) {
				delete(qtCache, k)
			}
		}
		qtCache[key] = q
		qtMu.Unlock()
		return q, nil
	})
	on("GET", "/api/quotes/translate", func(c *ctx) (any, error) {
		text, err := c.qtParam("text", "", 1, 900)
		if err != nil {
			return nil, err
		}
		src, err := c.qtParam("src", "en", 2, 8)
		if err != nil {
			return nil, err
		}
		dst, err := c.qtParam("dst", "uk", 2, 8)
		if err != nil {
			return nil, err
		}
		clean := strings.TrimSpace(text)
		src, dst = cut(strings.ToLower(strings.TrimSpace(src)), 8), cut(strings.ToLower(strings.TrimSpace(dst)), 8)
		if clean == "" {
			return nil, herr(400, "text is empty")
		}
		if src == dst {
			return M{"tr": clean, "approximate": false}, nil
		}
		mark := "[" + dst + "] "
		dig := locDigest(clean)
		hit, err := c.row(`SELECT text FROM translations WHERE digest=? AND src_lang=? AND dst_lang=?`, dig, src, dst)
		if err != nil {
			return nil, err
		}
		if hit != nil {
			t := str(hit["text"])
			return M{"tr": t, "approximate": strings.HasPrefix(t, mark)}, nil
		}
		t := qtTranslate(c, clean, src, dst)
		if t != "" {
			if err := c.exec(`INSERT OR IGNORE INTO translations(digest, src_lang, dst_lang, text, created_at) VALUES(?,?,?,?,?)`, dig, src, dst, t, nowStamp()); err != nil {
				return nil, err
			}
		}
		return M{"tr": t, "approximate": t == "" || strings.HasPrefix(t, mark)}, nil
	})
}
