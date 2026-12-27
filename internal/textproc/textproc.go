// Package textproc — подготовка текста для набора и разбор на абзацы/предложения.
package textproc

import (
	"encoding/json"
	"regexp"
	"strings"
	"unicode"
)

var DefaultOpts = map[string]bool{
	"lower": true, "punct": true, "spaces": true, "translit": false, "yo": false, "glue": true,
}

var (
	punctSet = map[rune]bool{}
	typo     = map[rune]string{
		'«': `"`, '»': `"`, '“': `"`, '”': `"`, '„': `"`, '‟': `"`,
		'‘': "'", '’': "'", '‚': "'", '‛': "'", '‹': "'", '›': "'",
		'—': "-", '–': "-", '−': "-", '…': "...", '\u00a0': " ", '\u202f': " ",
	}
	innerKeep  = map[rune]bool{'\u2019': true, '\u02bc': true, '\u2010': true, '\u2011': true, '-': true, '\'': true}
	numberSep  = map[rune]bool{'.': true, ',': true, '-': true, '/': true, ':': true, '\u2013': true, '\u2014': true}
	dashRun    = regexp.MustCompile(`[-\x{2010}\x{2011}\x{2012}\x{2013}\x{2014}\x{2015}\x{2212}]{2,}`)
	lineHyphen = regexp.MustCompile(`(\p{L}+)[ \t]?[-\x{00ad}\x{2010}]\s*\r?\n\s*(\p{L}+)`)
	// RE2 не умеет lookbehind — нормализуем украинский апостроф вручную в removePunctuation.
	hardHyphen = regexp.MustCompile(`(\w)-\n(\w)`)
	sentEnd    = regexp.MustCompile(`([.!?…]+)(["»”')\]]*)(\s+|$)`)
	abbrev     = map[string]bool{
		"mr": true, "mrs": true, "ms": true, "dr": true, "prof": true, "sr": true, "jr": true,
		"st": true, "vs": true, "etc": true, "e.g": true, "i.e": true, "u.s": true, "u.k": true,
		"no": true, "vol": true, "pp": true, "fig": true, "al": true, "approx": true,
		"г": true, "ул": true, "т": true, "стр": true, "рис": true, "см": true, "др": true,
		"т.д": true, "т.п": true, "т.е": true,
	}
)

func init() {
	for _, r := range `!"#$%&'()*+,-./:;<=>?@[\]^_` + "`" + `{|}~«»“”„‟‹›—–−…·•№§¶©®™¿¡` {
		punctSet[r] = true
	}
}

func NormOpts(opts map[string]bool) map[string]bool {
	out := map[string]bool{}
	for k, v := range DefaultOpts {
		out[k] = v
	}
	for k, v := range opts {
		if _, ok := DefaultOpts[k]; ok {
			out[k] = v
		}
	}
	return out
}

func OptsJSON(opts map[string]bool) string {
	b, _ := json.Marshal(NormOpts(opts))
	return string(b)
}

func Process(text string, opts map[string]bool) string {
	o := NormOpts(opts)
	t := dehyphenate(text)
	if o["yo"] {
		t = strings.ReplaceAll(strings.ReplaceAll(t, "ё", "е"), "Ё", "Е")
	}
	if o["translit"] {
		for _, p := range [][2]string{{"ä", "ae"}, {"ö", "oe"}, {"ü", "ue"}, {"Ä", "Ae"}, {"Ö", "Oe"}, {"Ü", "Ue"}, {"ß", "ss"}} {
			t = strings.ReplaceAll(t, p[0], p[1])
		}
	}
	if o["punct"] {
		t = removePunctuation(t)
	}
	t = normalizeTypography(t)
	if o["lower"] {
		t = strings.ToLower(t)
	}
	if o["spaces"] {
		t = normalizeSpaces(t)
	}
	t = strings.TrimSpace(t)
	if o["glue"] {
		t, _ = RepairGlue(t, "")
		if o["spaces"] {
			t = normalizeSpaces(t)
		}
	}
	return t
}

// Prepare — подготовка «своего текста» с отчётом об исправленных склейках.
func Prepare(text string, opts map[string]bool) (string, []GlueFix) {
	o := NormOpts(opts)
	glue := o["glue"]
	o["glue"] = false
	t := Process(text, o)
	if !glue {
		return t, nil
	}
	t, fixes := RepairGlue(t, "")
	if o["spaces"] {
		t = normalizeSpaces(t)
	}
	return t, fixes
}

func normalizeSpaces(s string) string { return strings.Join(strings.Fields(s), " ") }

func dehyphenate(text string) string {
	if !strings.Contains(text, "\n") {
		return text
	}
	return lineHyphen.ReplaceAllStringFunc(text, func(m string) string {
		p := lineHyphen.FindStringSubmatch(m)
		return txJoinHyphenated(p[1], p[2], m)
	})
}

func normalizeTypography(text string) string {
	var b strings.Builder
	for _, r := range text {
		if r == '\r' || r == '\n' || r == '\t' || r == '\v' || r == '\f' {
			b.WriteByte(' ')
			continue
		}
		if s, ok := typo[r]; ok {
			b.WriteString(s)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func wordish(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

func cyrillicLetter(r rune) bool {
	switch {
	case r >= 'а' && r <= 'я', r >= 'А' && r <= 'Я', r == 'ё' || r == 'Ё':
		return true
	case r == 'і' || r == 'І' || r == 'ї' || r == 'Ї' || r == 'є' || r == 'Є' || r == 'ґ' || r == 'Ґ':
		return true
	}
	return false
}

func removePunctuation(text string) string {
	text = dehyphenate(text)
	text = dashRun.ReplaceAllString(text, " ")
	runes := []rune(text)
	out := make([]rune, 0, len(runes))
	for i, ch := range runes {
		// украинский апостроф между буквами — часть слова
		if (ch == '\'' || ch == '’' || ch == 'ʼ') && i > 0 && i+1 < len(runes) &&
			cyrillicLetter(runes[i-1]) && cyrillicLetter(runes[i+1]) {
			out = append(out, '\'')
			continue
		}
		if !punctSet[ch] {
			out = append(out, ch)
			continue
		}
		var prev, nxt rune
		if len(out) > 0 {
			prev = out[len(out)-1]
		}
		if i+1 < len(runes) {
			nxt = runes[i+1]
		}
		wp := prev != 0 && wordish(prev)
		wn := nxt != 0 && wordish(nxt)
		switch {
		case innerKeep[ch] && wp && wn:
			out = append(out, ch)
		case numberSep[ch] && unicode.IsDigit(prev) && unicode.IsDigit(nxt):
			out = append(out, ch)
		case wp && wn:
			out = append(out, ' ')
		}
	}
	return string(out)
}

type Para struct {
	Idx, CharStart, CharEnd int
	Body                    string
}

type Sent struct {
	Idx, ParaIdx, CharStart, CharEnd int
	Body                             string
}

type Segmented struct {
	Lang       string
	Paragraphs []Para
	Sentences  []Sent
	Plain      string
}

func Segment(text, lang string) Segmented {
	paras := splitParagraphs(text)
	var sents []Sent
	for _, p := range paras {
		sents = append(sents, splitSentences(p.Body, p.Idx, p.CharStart, len(sents))...)
	}
	parts := make([]string, len(paras))
	for i, p := range paras {
		parts[i] = p.Body
	}
	return Segmented{Lang: lang, Paragraphs: paras, Sentences: sents, Plain: strings.Join(parts, "\n\n")}
}

func splitParagraphs(text string) []Para {
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	for {
		n := hardHyphen.ReplaceAllString(text, "$1$2")
		if n == text {
			break
		}
		text = n
	}
	var parts, buf []string
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == "" {
			if len(buf) > 0 {
				parts = append(parts, strings.Join(buf, " "))
				buf = nil
			}
			continue
		}
		buf = append(buf, strings.TrimSpace(line))
	}
	if len(buf) > 0 {
		parts = append(parts, strings.Join(buf, " "))
	}
	out := make([]Para, 0, len(parts))
	pos := 0
	for _, body := range parts {
		if body == "" {
			continue
		}
		if len(out) > 0 {
			pos += 2
		}
		start := pos
		end := start + len(body)
		out = append(out, Para{Idx: len(out), Body: body, CharStart: start, CharEnd: end})
		pos = end
	}
	return out
}

func isAbbrev(token string) bool {
	t := strings.TrimRight(strings.ToLower(strings.TrimSpace(token)), ".")
	if abbrev[t] {
		return true
	}
	runes := []rune(t)
	return len(runes) == 1 && unicode.IsLetter(runes[0])
}

func splitSentences(paragraph string, paraIdx, base, startIdx int) []Sent {
	text := strings.TrimSpace(paragraph)
	if text == "" {
		return nil
	}
	var out []Sent
	start := 0
	for _, m := range sentEnd.FindAllStringSubmatchIndex(text, -1) {
		punctStart, end := m[2], m[1]
		before := strings.TrimSpace(text[start:punctStart])
		last := ""
		if before != "" {
			fields := strings.Fields(before)
			last = fields[len(fields)-1]
		}
		punct := text[m[2]:m[3]]
		if punct == "." && isAbbrev(last) {
			continue
		}
		raw := text[start:end]
		chunk := strings.TrimSpace(raw)
		if chunk == "" {
			start = end
			continue
		}
		lead := len(raw) - len(strings.TrimLeft(raw, " \t"))
		cs := base + start + lead
		out = append(out, Sent{Idx: startIdx + len(out), ParaIdx: paraIdx, Body: chunk, CharStart: cs, CharEnd: cs + len(chunk)})
		start = end
	}
	restRaw := text[start:]
	rest := strings.TrimSpace(restRaw)
	if rest != "" {
		lead := len(restRaw) - len(strings.TrimLeft(restRaw, " \t"))
		cs := base + start + lead
		out = append(out, Sent{Idx: startIdx + len(out), ParaIdx: paraIdx, Body: rest, CharStart: cs, CharEnd: cs + len(rest)})
	}
	return out
}
