package textproc

import (
	"bytes"
	"compress/gzip"
	"embed"
	"io"
	"math"
	"sort"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

//go:embed tx_lexicon/*.txt.gz
var txLexFS embed.FS

type txLex struct {
	rank  map[string]int32
	rare  map[string]struct{}
	short map[string]bool
	base  float64
}

var (
	txShortOK = map[string]string{
		"en": "a i an as at be by do go he if in is it me my no of on or so to up us we am",
		"ru": "а и в о у с к я ж б во во за из на не ни но об от по до же ли бы мы вы он то ко со да",
	}
	txSuffixes = map[string][]string{
		"en": strings.Fields("s es ed d ing er ers est ly ily ness ful fully less ish wise like y ies ied ier iest ment able ably"),
	}
	txPrefixes = map[string][]string{
		"en": strings.Fields("re un mis in dis non pre im ir il over under mal tele ante"),
	}
	txUnits = txSet("st nd rd th s x d k m g kg km cm mm ml am pm")

	txLexMu sync.Mutex
	txLexes = map[string]*txLex{}
)

const (
	txPartPenalty  = 4.0
	txShortPenalty = 2.5
	txPartRank     = 60_000
	txBookTrust    = 3
)

func txLexWords(name string) []string {
	b, err := txLexFS.ReadFile("tx_lexicon/" + name + ".txt.gz")
	if err != nil {
		return nil
	}
	z, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil
	}
	defer z.Close()
	data, err := io.ReadAll(z)
	if err != nil {
		return nil
	}
	return txFields(string(data))
}

func txLexicon(lang string) *txLex {
	if _, ok := txShortOK[lang]; !ok {
		return nil
	}
	txLexMu.Lock()
	defer txLexMu.Unlock()
	if l := txLexes[lang]; l != nil {
		return l
	}
	words := txLexWords(lang)
	l := &txLex{rank: make(map[string]int32, len(words)), short: txSet(txShortOK[lang])}
	for i, w := range words {
		l.rank[w] = int32(i)
	}
	rare := txLexWords(lang + "_rare")
	l.rare = make(map[string]struct{}, len(rare))
	for _, w := range rare {
		l.rare[w] = struct{}{}
	}
	l.base = math.Log(float64(max(len(l.rank), 3)))
	txLexes[lang] = l
	return l
}

func (l *txLex) has(w string) bool {
	_, ok := l.rank[w]
	return ok
}

// GlueFix — найденная склейка; Start и End — позиции в символах.
type GlueFix struct {
	Token, Split string
	Start, End   int
	from, to     int
}

type txToken struct {
	tok, low     string
	start, end   int
	bstart, bend int
}

func txTokens(text string) []txToken {
	var out []txToken
	i, pos := 0, 0
	next := func(at int) (rune, int) { return utf8.DecodeRuneInString(text[at:]) }
	for i < len(text) {
		r, n := next(i)
		if !txWord(r) {
			i += n
			pos++
			continue
		}
		t := txToken{bstart: i, start: pos}
		for i < len(text) {
			r, n = next(i)
			if txWord(r) {
				i += n
				pos++
				continue
			}
			if (r == '\'' || r == '’' || r == '-') && i+n < len(text) {
				if r2, _ := next(i + n); txWord(r2) {
					i += n
					pos++
					continue
				}
			}
			break
		}
		t.bend, t.end = i, pos
		t.tok = text[t.bstart:t.bend]
		t.low = txLower(t.tok)
		out = append(out, t)
	}
	return out
}

func txCyr(r rune) bool { return r >= 'а' && r <= 'я' || r == 'ё' }

func txLangOf(text string) string {
	end, n := len(text), 0
	for i := range text {
		if n == 20000 {
			end = i
			break
		}
		n++
	}
	cyr, lat := 0, 0
	for _, r := range txLower(text[:end]) {
		if txCyr(r) {
			cyr++
		} else if r >= 'a' && r <= 'z' {
			lat++
		}
	}
	if cyr > lat {
		return "ru"
	}
	return "en"
}

func txRankLimit(n int) int32 {
	switch {
	case n <= 3:
		return 3_000
	case n < 6:
		return txPartRank
	}
	return 150_000
}

type txSeg struct {
	ok    bool
	cost  float64
	parts []string
}

func txSegment(low, lang string, allowShort bool) []string {
	l := txLexicon(lang)
	if l == nil || len(l.rank) == 0 || l.has(low) {
		return nil
	}
	// Границы символов в байтах.
	idx := make([]int, 0, len(low)+1)
	for i := range low {
		idx = append(idx, i)
	}
	n := len(idx)
	idx = append(idx, len(low))
	short := map[string]bool{}
	if allowShort {
		short = l.short
	}
	best := make([]txSeg, n+1)
	best[0].ok = true
	for i := 1; i <= n; i++ {
		for j := max(0, i-24); j < i; j++ {
			b := best[j]
			if !b.ok || len(b.parts) >= 3 {
				continue
			}
			part := low[idx[j]:idx[i]]
			size := i - j
			r, ok := l.rank[part]
			if !ok || r > txRankLimit(size) || size < 3 && !short[part] {
				continue
			}
			c := b.cost + math.Log(float64(r+1)*l.base) + txPartPenalty
			if size < 3 {
				c += txShortPenalty
			}
			if !best[i].ok || c < best[i].cost {
				parts := make([]string, 0, len(b.parts)+1)
				parts = append(append(parts, b.parts...), part)
				best[i] = txSeg{true, c, parts}
			}
		}
	}
	res := best[n]
	if !res.ok || len(res.parts) < 2 {
		return nil
	}
	parts := res.parts
	if len(parts) == 3 {
		any := false
		for _, p := range parts {
			any = any || short[p]
		}
		if !any {
			return nil
		}
	}
	if allowShort {
		for _, p := range parts {
			if txLen(p) < 3 {
				if alt := txSegment(low, lang, false); alt != nil {
					return alt
				}
				break
			}
		}
	}
	return parts
}

type txBook struct {
	lang   string
	lex    *txLex
	counts map[string]int
	family map[string]int
	toks   []txToken
	where  map[string][]int
}

func (bk *txBook) spaced(parts []string) bool {
	if bk.where == nil {
		bk.where = map[string][]int{}
		for i, t := range bk.toks {
			bk.where[t.low] = append(bk.where[t.low], i)
		}
	}
outer:
	for _, i := range bk.where[parts[0]] {
		if i+len(parts) > len(bk.toks) {
			break
		}
		for k := 1; k < len(parts); k++ {
			if bk.toks[i+k].low != parts[k] {
				continue outer
			}
		}
		return true
	}
	return false
}

func txFindGlue(text, lang string) []GlueFix {
	if lang == "" {
		lang = txLangOf(text)
	}
	l := txLexicon(lang)
	if l == nil || len(l.rank) == 0 {
		return nil
	}
	toks := txTokens(text)
	bk := &txBook{lang: lang, lex: l, counts: map[string]int{}, family: map[string]int{}, toks: toks}
	var order []string
	for _, t := range toks {
		if bk.counts[t.low] == 0 {
			order = append(order, t.low)
		}
		bk.counts[t.low]++
	}
	words := append([]string(nil), order...)
	sort.Strings(words)
	for i, w := range words {
		if txLen(w) < 6 {
			continue
		}
		total := 0
		for k := i; k < len(words) && strings.HasPrefix(words[k], w); k++ {
			total += bk.counts[words[k]]
			if total >= txBookTrust {
				break
			}
		}
		bk.family[w] = total
	}
	cache := map[string]string{}
	heads := map[string]int{}
	for _, low := range order {
		if sp := bk.split(low); sp != "" {
			cache[low] = sp
			heads[strings.SplitN(sp, " ", 2)[0]]++
		}
	}
	for low, sp := range cache {
		h := strings.SplitN(sp, " ", 2)[0]
		if heads[h] >= 2 && bk.counts[h] < 3 && !strings.ContainsFunc(low, txDigit) {
			delete(cache, low)
		}
	}
	var out []GlueFix
	for _, t := range toks {
		sp, ok := cache[t.low]
		if !ok {
			continue
		}
		if t.tok != t.low && unicode.IsUpper(txFirst(t.tok)) {
			r, n := utf8.DecodeRuneInString(sp)
			sp = strings.ToUpper(string(r)) + sp[n:]
		}
		out = append(out, GlueFix{t.tok, sp, t.start, t.end, t.bstart, t.bend})
	}
	return out
}

func txDigitParts(low string) []string {
	var parts []string
	start, kind := 0, 0
	flush := func(end int) {
		if kind != 0 {
			parts = append(parts, low[start:end])
		}
	}
	for i, r := range low {
		k := 0
		if unicode.IsDigit(r) {
			k = 1
		} else if txWord(r) {
			k = 2
		}
		if k != kind {
			flush(i)
			start, kind = i, k
		}
	}
	flush(len(low))
	return parts
}

func (bk *txBook) split(low string) string {
	if strings.ContainsAny(low, "-'’") {
		return ""
	}
	if strings.ContainsFunc(low, txDigit) {
		if !strings.ContainsFunc(low, func(r rune) bool { return !txDigit(r) }) {
			return ""
		}
		rest := strings.TrimLeftFunc(low, unicode.IsDigit)
		if len(rest) < len(low) && txUnits[rest] {
			return ""
		}
		if parts := txDigitParts(low); len(parts) > 1 {
			return strings.Join(parts, " ")
		}
		return ""
	}
	runes := []rune(low)
	// Три части по 24 буквы — предел разбиения.
	if len(runes) < 4 || len(runes) > 72 {
		return ""
	}
	l := bk.lex
	if l.has(low) {
		return ""
	}
	if _, ok := l.rare[low]; ok {
		return ""
	}
	if bk.counts[low] >= txBookTrust {
		parts := txSegment(low, bk.lang, true)
		if parts == nil {
			return ""
		}
		if !bk.spaced(parts) {
			return ""
		}
		return strings.Join(parts, " ")
	}
	if bk.family[low] >= txBookTrust {
		return ""
	}
	for k := 6; k < len(runes)-1; k++ {
		pre := string(runes[:k])
		if bk.family[pre] >= txBookTrust && !l.has(pre) {
			return ""
		}
	}
	if bk.inflected(runes) {
		return ""
	}
	parts := txSegment(low, bk.lang, true)
	if parts == nil {
		return ""
	}
	for _, p := range parts {
		if bk.counts[p] == 0 && l.rank[p] > txPartRank {
			return ""
		}
	}
	return strings.Join(parts, " ")
}

func (bk *txBook) known(stem string) bool { return txLen(stem) >= 3 && bk.lex.has(stem) }

func (bk *txBook) inflected(low []rune) bool {
	for _, suf := range txSuffixes[bk.lang] {
		s := []rune(suf)
		if len(low) <= len(s)+2 || string(low[len(low)-len(s):]) != suf {
			continue
		}
		st := low[:len(low)-len(s)]
		stem := string(st)
		if bk.known(stem) || bk.known(stem+"e") || st[len(st)-1] == 'i' && bk.known(string(st[:len(st)-1])+"y") {
			return true
		}
		if len(st) > 3 && st[len(st)-1] == st[len(st)-2] && bk.known(string(st[:len(st)-1])) {
			return true
		}
		if bk.inflectedOnce(st) {
			return true
		}
	}
	for _, pre := range txPrefixes[bk.lang] {
		p := []rune(pre)
		if len(low) >= len(p) && string(low[:len(p)]) == pre {
			rest := low[len(p):]
			if bk.known(string(rest)) || bk.inflectedOnce(rest) {
				return true
			}
		}
	}
	return false
}

func (bk *txBook) inflectedOnce(stem []rune) bool {
	for _, suf := range txSuffixes[bk.lang] {
		s := []rune(suf)
		if len(stem) <= len(s)+2 || string(stem[len(stem)-len(s):]) != suf {
			continue
		}
		st := stem[:len(stem)-len(s)]
		w := string(st)
		if bk.lex.has(w) || bk.lex.has(w+"e") || st[len(st)-1] == 'i' && bk.lex.has(string(st[:len(st)-1])+"y") {
			return true
		}
	}
	return false
}

// RepairGlue разделяет сросшиеся слова. lang — "en", "ru" или "" (определить по тексту).
func RepairGlue(text, lang string) (string, []GlueFix) {
	fixes := txFindGlue(text, lang)
	if len(fixes) == 0 {
		return text, nil
	}
	var b strings.Builder
	b.Grow(len(text) + len(fixes)*2)
	last := 0
	for _, f := range fixes {
		b.WriteString(text[last:f.from])
		b.WriteString(f.Split)
		last = f.to
	}
	b.WriteString(text[last:])
	return b.String(), fixes
}

// GlueExamples — первые n разных исправлений вида «было → стало».
func GlueExamples(fixes []GlueFix, n int) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, f := range fixes {
		low := txLower(f.Token)
		if !seen[low] {
			seen[low] = true
			out = append(out, f.Token+" → "+f.Split)
		}
		if len(out) >= n {
			break
		}
	}
	return out
}

func txJoinHyphenated(left, right, raw string) string {
	if strings.ContainsRune(raw, '\u00ad') {
		return left + right
	}
	whole := txLower(left + right)
	lang := "en"
	if strings.ContainsFunc(whole, txCyr) {
		lang = "ru"
	}
	l := txLexicon(lang)
	if l.has(whole) {
		return left + right
	}
	if l.has(txLower(left)) && l.has(txLower(right)) {
		return left + "-" + right
	}
	return left + right
}
