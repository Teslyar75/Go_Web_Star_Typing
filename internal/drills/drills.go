// Package drills — тренажёры скорочтения: задания из книги пилота и подсчёт результата.
//
// Порт backend/app/drill_core.py из Wed_Star_Typing_Version.
package drills

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// M — JSON-объект ответа.
type M = map[string]any

//go:embed data.json
var raw []byte

var data = func() (d struct {
	Groups [][]string        `json:"groups"`
	Drills [][]any           `json:"drills"`
	Texts  map[string]string `json:"texts"`
}) {
	if err := json.Unmarshal(raw, &d); err != nil {
		panic(err)
	}
	return d
}()

// Codes — коды тренажёров по порядку каталога.
func Codes() []string {
	out := make([]string, len(data.Drills))
	for i, d := range data.Drills {
		out[i] = d[0].(string)
	}
	return out
}

// Kind — вид экрана; пустая строка — тренажёра нет.
func Kind(code string) string {
	for _, d := range data.Drills {
		if d[0] == code {
			return d[2].(string)
		}
	}
	return ""
}

// Catalog — группы и тренажёры с лучшими результатами.
func Catalog(best, last map[string]float64) M {
	groups, list := []M{}, []M{}
	for _, g := range data.Groups {
		groups = append(groups, M{"id": g[0], "title": g[1], "about": g[2]})
	}
	for _, d := range data.Drills {
		x := M{"best": nil}
		for i, k := range []string{"code", "group", "kind", "minutes", "title", "short", "why", "how"} {
			x[k] = d[i]
		}
		if b, ok := best[d[0].(string)]; ok {
			x["best"] = b
		}
		list = append(list, x)
	}
	today := []string{}
	for _, g := range []string{"read", "word", "scan"} {
		pick := ""
		for _, d := range data.Drills {
			if c := d[0].(string); d[1] == g && (pick == "" || last[c] < last[pick]) {
				pick = c
			}
		}
		today = append(today, pick)
	}
	return M{"groups": groups, "drills": list, "today": today}
}

const vowels = "аеёиоуыэюяіїєaeiouyäöüàâéèêëîïôùûáíóúìò"

var (
	cons    = map[bool]string{true: "бвгджзклмнпрстфхцчшщ", false: "bcdfghjklmnpqrstvwxz"}
	letters = map[string]string{"ru": "АБВГДЕЖЗИКЛМНОПРСТУФХЦЧШЭЮЯ", "uk": "АБВГДЕЄЖЗИІЇКЛМНОПРСТУФХЦЧШЮЯ"}
	sizes   = map[string]int{"E-WPM": 180, "E-RR": 120, "E-PCR": 160, "E-SKM": 230, "E-FND": 170}
	rounds  = map[string]int{"E-TAC": 20, "E-PYR": 18, "E-LEX": 30, "E-GAP": 12, "E-EYE": 24, "E-FND": 8}
	// Flash — ступени «Вспышки»: слов в фразе и показ в мс.
	Flash = [][2]int{{1, 300}, {1, 200}, {2, 350}, {2, 250}, {3, 400}, {3, 300}, {4, 450}, {4, 350}, {5, 500}, {5, 400}}
	// Widths — ступени «Пирамиды» в знаках.
	Widths = []int{8, 12, 16, 20, 24, 28, 32, 36, 40}

	rxWord = regexp.MustCompile(`\p{L}+(?:['’-]\p{L}+)*`)
	rxEnd  = regexp.MustCompile(`([.!?…]["'»”’)\]]*)\s+`)
	rxPara = regexp.MustCompile(`\n\s*\n`)
)

const peekMS = 170

func core(tok string) string { return strings.ToLower(rxWord.FindString(tok)) }

func alpha(s string) bool {
	for _, r := range s {
		if !unicode.IsLetter(r) {
			return false
		}
	}
	return s != ""
}

func sentences(text string) []string {
	var out []string
	text = strings.NewReplacer("\r", "", "_", "").Replace(text)
	for _, p := range rxPara.Split(text, -1) {
		p = strings.Join(strings.Fields(p), " ")
		for _, s := range strings.Split(rxEnd.ReplaceAllString(p, "$1\n"), "\n") {
			if n := len(strings.Fields(s)); n >= 4 && n <= 45 && !strings.Contains(s, "[") {
				out = append(out, strings.TrimSpace(s))
			}
		}
	}
	if len(out) < 20 { // текст без точек: режем на равные куски
		if w := strings.Fields(text); len(w) >= 400 {
			out = nil
			for i := 0; i < len(w)-11; i += 12 {
				out = append(out, strings.Join(w[i:i+12], " "))
			}
		}
	}
	return out
}

type material struct {
	rng   *rand.Rand
	sents []string
	own   bool
	near  int
	vocab map[string]bool
	pool  []string
	in    map[string]bool
	cyr   bool
}

func cutWords(text string, start, size int) string {
	i, n, from := 0, 0, -1
	for i < len(text) {
		for i < len(text) {
			r, k := utf8.DecodeRuneInString(text[i:])
			if !unicode.IsSpace(r) {
				break
			}
			i += k
		}
		if i >= len(text) {
			break
		}
		if n == start {
			from = i
		}
		if n == start+size {
			return text[from:i]
		}
		for i < len(text) {
			r, k := utf8.DecodeRuneInString(text[i:])
			if unicode.IsSpace(r) {
				break
			}
			i += k
		}
		n++
	}
	if from < 0 {
		return ""
	}
	return text[from:]
}

func newMaterial(text, lang string, rng *rand.Rand, place int) *material {
	m := &material{rng: rng, vocab: map[string]bool{}, in: map[string]bool{}}
	words := strings.Fields(text)
	lo := max(0, min(place, len(words))-20_000)
	if len(words) > 40_000 {
		lo = min(lo, len(words)-40_000)
		text = cutWords(text, lo, 40_000)
	}
	m.sents = sentences(text)
	m.own = len(m.sents) >= 20
	if !m.own {
		t, ok := data.Texts[lang]
		if !ok {
			t = data.Texts["en"]
		}
		m.sents = sentences(t)
	}
	if m.own && place > lo {
		seen := 0
		for i, s := range m.sents {
			if seen += len(strings.Fields(s)); seen >= place-lo {
				m.near = i
				break
			}
		}
	}
	count := map[string]int{}
	var order []string
	for _, s := range m.sents {
		for i, tok := range strings.Fields(s) {
			w := core(tok)
			m.vocab[w] = true
			first, _ := utf8.DecodeRuneInString(strings.TrimLeft(tok, "\"'«“‘("))
			if w != "" && i > 0 && unicode.IsLower(first) && alpha(w) {
				if count[w] == 0 {
					order = append(order, w)
				}
				count[w]++
			}
		}
	}
	var all, often []string
	cyr := 0
	for _, w := range order {
		if n := utf8.RuneCountInString(w); n >= 4 && n <= 10 {
			all = append(all, w)
			if count[w] > 1 {
				often = append(often, w)
			}
		}
	}
	if m.pool = all; len(often) >= 150 {
		m.pool = often
	}
	if len(m.pool) == 0 { // текст из одних чисел и имён: берём запасной
		return newMaterial("", lang, rng, 0)
	}
	for _, w := range m.pool {
		m.in[w] = true
		if r, _ := utf8.DecodeRuneInString(w); unicode.Is(unicode.Cyrillic, r) {
			cyr++
		}
	}
	m.cyr = cyr*2 > len(m.pool)
	return m
}

func (m *material) passage(size int) (inside, outside []string) {
	last, tail := 0, 0
	total := make([]int, len(m.sents))
	for i, s := range m.sents {
		total[i] = len(strings.Fields(s))
	}
	for i := len(total) - 1; i >= 0; i-- {
		if tail += total[i]; tail >= size {
			last = i
			break
		}
	}
	lo, hi := 0, last
	if m.own {
		lo, hi = max(0, m.near-250), min(last, m.near+60)
	}
	lo, hi = min(lo, hi), max(lo, hi)
	start := lo + m.rng.IntN(hi-lo+1)
	end, n := start, 0
	for end < len(m.sents) && n < size {
		n += total[end]
		end++
	}
	if !m.own && end-start > len(m.sents)-6 {
		end = len(m.sents) - 6 // запасной текст короткий: оставить фразы для вопросов
	}
	inside = m.sents[start:max(end, start+1)]
	have := map[string]bool{}
	for _, s := range inside {
		have[s] = true
	}
	for _, s := range m.sents {
		if !have[s] {
			outside = append(outside, s)
		}
	}
	return inside, outside
}

func (m *material) swap(word string, n int) string {
	vow := "aeiou"
	if m.cyr {
		vow = "аеиоуыя"
	}
	r := []rune(word)
	for _, i := range m.rng.Perm(len(r))[:min(n, len(r))] {
		low := unicode.ToLower(r[i])
		group := cons[m.cyr]
		if strings.ContainsRune(vowels, low) {
			group = vow
		}
		var c []rune
		for _, x := range group {
			if x != low {
				c = append(c, x)
			}
		}
		r[i] = c[m.rng.IntN(len(c))]
	}
	return string(r)
}

func (m *material) fake(word string) string {
	for i := 0; i < 30; i++ {
		if w := m.swap(word, 2); !m.vocab[w] {
			return w
		}
	}
	r := []rune(word)
	for i, j := 0, len(r)-1; i < j; i, j = i+1, j-1 {
		r[i], r[j] = r[j], r[i]
	}
	return string(r)
}

func shuffle[T any](rng *rand.Rand, xs []T) {
	rng.Shuffle(len(xs), func(i, j int) { xs[i], xs[j] = xs[j], xs[i] })
}

func sample[T any](rng *rand.Rand, xs []T, n int) []T {
	out := make([]T, 0, n)
	for _, i := range rng.Perm(len(xs))[:min(n, len(xs))] {
		out = append(out, xs[i])
	}
	return out
}

func (m *material) like(word string, n int, skip map[string]bool) []string {
	var pool []string
	for _, w := range m.pool {
		if w != word && !skip[w] {
			pool = append(pool, w)
		}
	}
	shuffle(m.rng, pool)
	size := utf8.RuneCountInString(word)
	end, _ := utf8.DecodeLastRuneInString(word)
	cost := func(w string) int {
		d := utf8.RuneCountInString(w) - size
		if d < 0 {
			d = -d
		}
		if e, _ := utf8.DecodeLastRuneInString(w); e != end {
			d += 2
		}
		return d
	}
	sort.SliceStable(pool, func(i, j int) bool { return cost(pool[i]) < cost(pool[j]) })
	return pool[:min(n, len(pool))]
}

func pick(rng *rand.Rand, right string, wrong []string) ([]string, int) {
	opts := append([]string{right}, wrong...)
	shuffle(rng, opts)
	for i, o := range opts {
		if o == right {
			return opts, i
		}
	}
	return opts, 0
}

func short(s string) string {
	if w := strings.Fields(s); len(w) > 16 {
		return strings.Join(w[:16], " ") + "…"
	}
	return s
}

func (m *material) cloze(sentence string, skip map[string]bool) M {
	toks := strings.Fields(sentence)
	have := map[string]bool{}
	var where []int
	for i, t := range toks {
		w := core(t)
		have[w] = true
		if i >= 2 && utf8.RuneCountInString(w) >= 4 && m.in[w] && !skip[w] {
			where = append(where, i)
		}
	}
	if len(where) == 0 {
		return nil
	}
	i := where[m.rng.IntN(len(where))]
	word := core(toks[i])
	wrong := m.like(word, 3, have)
	if len(wrong) < 3 {
		return nil
	}
	if at := regexp.MustCompile("(?i)" + regexp.QuoteMeta(word)).FindStringIndex(toks[i]); at != nil {
		toks[i] = toks[i][:at[0]] + "_____" + toks[i][at[1]:]
	}
	opts, answer := pick(m.rng, word, wrong)
	return M{"text": strings.Join(toks, " "), "options": opts, "answer": answer}
}

func wordSet(sents []string) map[string]bool {
	out := map[string]bool{}
	for _, s := range sents {
		for _, t := range strings.Fields(s) {
			out[core(t)] = true
		}
	}
	return out
}

func (m *material) quiz(inside, outside []string, phrases, gaps int, topic bool) []M {
	rng, out := m.rng, []M{}
	if topic {
		mine := wordSet(inside)
		keys := func(sents []string, skip map[string]bool) string {
			var ws []string
			for w := range wordSet(sents) {
				if m.in[w] && !skip[w] && utf8.RuneCountInString(w) >= 5 {
					ws = append(ws, w)
				}
			}
			sort.Slice(ws, func(i, j int) bool {
				a, b := utf8.RuneCountInString(ws[i]), utf8.RuneCountInString(ws[j])
				return a > b || a == b && ws[i] < ws[j]
			})
			return strings.Join(sample(rng, ws[:min(14, len(ws))], 4), " · ")
		}
		size := max(3, len(inside))
		var others []string
		for k := 0; k < 12 && len(outside) >= 4 && len(others) < 3; k++ {
			i := rng.IntN(max(1, len(outside)-size))
			w := keys(outside[i:min(len(outside), i+size)], mine)
			dup := w == ""
			for _, o := range others {
				dup = dup || o == w
			}
			if !dup {
				others = append(others, w)
			}
		}
		if right := keys(inside, nil); right != "" && len(others) == 3 {
			opts, a := pick(rng, right, others)
			out = append(out, M{"q": "Какие слова из этого отрывка?", "text": "", "options": opts, "answer": a, "tr": false})
		}
	}
	yes := sample(rng, inside, (phrases+1)/2)
	near := outside
	if len(near) > 80 {
		near = sample(rng, outside, 80)
	}
	type row struct {
		s string
		a int
	}
	var rows []row
	used := map[string]bool{}
	for _, s := range yes {
		rows = append(rows, row{s, 0})
		used[s] = true
	}
	for _, s := range sample(rng, near, phrases-len(yes)) {
		rows = append(rows, row{s, 1})
	}
	shuffle(rng, rows)
	for _, r := range rows {
		out = append(out, M{"q": "Была ли в отрывке эта фраза?", "text": short(r.s), "options": []string{"ДА, БЫЛА", "НЕТ, НЕ БЫЛА"}, "answer": r.a, "tr": true})
	}
	var rest []string
	for _, s := range inside {
		if !used[s] {
			rest = append(rest, s)
		}
	}
	if len(rest) == 0 {
		rest = append(rest, inside...)
	}
	shuffle(rng, rest)
	for _, s := range rest {
		if gaps <= 0 {
			break
		}
		if g := m.cloze(s, nil); g != nil {
			gaps--
			g["q"], g["tr"] = "Какое слово здесь стояло?", false
			out = append(out, g)
		}
	}
	return out
}

func (m *material) phrase(n int) string {
next:
	for k := 0; k < 200; k++ {
		toks := strings.Fields(m.sents[m.rng.IntN(len(m.sents))])
		if len(toks) <= n {
			continue
		}
		i := m.rng.IntN(len(toks) - n)
		words, longest := make([]string, n), 0
		for j, t := range toks[i : i+n] {
			words[j] = core(t)
			if words[j] == "" || j < n-1 && !alpha(t) {
				continue next
			}
			longest = max(longest, utf8.RuneCountInString(words[j]))
		}
		if s := strings.Join(words, " "); longest >= 4 && utf8.RuneCountInString(s) <= 36 {
			return s
		}
	}
	words := make([]string, n)
	for i := range words {
		words[i] = m.pool[m.rng.IntN(len(m.pool))]
	}
	return strings.Join(words, " ")
}

func (m *material) flash(n int) M {
	text := m.phrase(n)
	words := strings.Fields(text)
	have := map[string]bool{}
	for _, w := range words {
		have[w] = true
	}
	var wrong []string
	if n == 1 {
		wrong = m.like(words[0], 3, nil)
	} else {
		for k := 0; k < 3 && len(wrong) < 3; k++ {
			for _, i := range m.rng.Perm(len(words)) {
				for _, w := range m.like(words[i], 12, have) {
					v := append([]string{}, words...)
					v[i] = w
					s := strings.Join(v, " ")
					if !contains(wrong, s) {
						wrong = append(wrong, s)
						break
					}
				}
				if len(wrong) == 3 {
					break
				}
			}
		}
	}
	for len(wrong) < 3 {
		v := make([]string, len(words))
		for i, w := range words {
			v[i] = m.swap(w, 1)
		}
		wrong = append(wrong, strings.Join(v, " "))
	}
	opts, a := pick(m.rng, text, wrong)
	return M{"text": text, "options": opts, "answer": a}
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if x == y {
			return true
		}
	}
	return false
}

func sides(rng *rand.Rand, abc string) M {
	all := []rune(abc)
	l := sample(rng, all, 4)
	seen := map[string]bool{string(l): true}
	show := func(r []rune) string { return string(r[:2]) + "   " + string(r[2:]) }
	var wrong []string
	for len(wrong) < 3 {
		v := append([]rune{}, l...)
		v[rng.IntN(4)] = all[rng.IntN(len(all))]
		if !seen[string(v)] {
			seen[string(v)] = true
			wrong = append(wrong, show(v))
		}
	}
	opts, a := pick(rng, show(l), wrong)
	return M{"left": string(l[:2]), "right": string(l[2:]), "options": opts, "answer": a}
}

func rint(f float64) int { return int(math.RoundToEven(f)) }

// Make собирает задание целиком; вид grid рисует сам экран.
func Make(code, text, lang string, wpm float64, place int, rng *rand.Rand) M {
	kind := Kind(code)
	if wpm == 0 {
		wpm = 200
	}
	base := math.Max(100, math.Min(900, wpm))
	m := newMaterial(text, lang, rng, place)
	out := M{"code": code, "kind": kind, "own": m.own}
	switch {
	case kind == "read":
		inside, outside := m.passage(sizes[code])
		body := strings.Join(inside, " ")
		n := len(strings.Fields(body))
		out["text"], out["words"], out["passes"], out["limit"], out["pace"] = body, n, 1, 0, 0
		if code == "E-RR" {
			out["passes"] = 3
		}
		if code == "E-SKM" {
			out["limit"] = rint(float64(n) / (base * 3) * 60)
			out["quiz"] = m.quiz(inside, outside, 4, 0, true)
		} else {
			out["quiz"] = m.quiz(inside, outside, 4, 2, false)
		}
		if code == "E-PCR" {
			out["pace"] = rint(base/5) * 5
		}
	case kind == "find":
		inside, _ := m.passage(sizes[code])
		toks := strings.Fields(strings.Join(inside, " "))
		cores := make([]string, len(toks))
		var uniq []string
		for i, t := range toks {
			w := core(t)
			cores[i] = w
			if utf8.RuneCountInString(w) >= 5 && alpha(w) && !contains(uniq, w) {
				uniq = append(uniq, w)
			}
		}
		out["tokens"], out["cores"], out["targets"] = toks, cores, sample(rng, uniq, rounds[code])
	case code == "E-TAC" || code == "E-PYR":
		levels := []M{}
		add := func(ms, size, score int, item func() M) {
			items := make([]M, 8)
			for i := range items {
				items[i] = item()
			}
			levels = append(levels, M{"ms": ms, "size": size, "score": score, "items": items})
		}
		out["rounds"] = rounds[code]
		if code == "E-TAC" {
			out["layout"] = "center"
			for _, f := range Flash {
				add(f[1], f[0], f[0]*1000-f[1], func() M { return m.flash(f[0]) })
			}
		} else {
			abc, ok := letters[lang]
			if !ok {
				abc = "ABCDEFGHKLMNOPRSTUVXYZ"
			}
			out["layout"] = "sides"
			for _, w := range Widths {
				add(peekMS, w, w, func() M { return sides(rng, abc) })
			}
		}
		out["levels"] = levels
	default:
		n, items := rounds[code], []M{}
		out["layout"] = "text"
		if code == "E-GAP" {
			used := map[string]bool{}
			var good []string
			for _, s := range m.sents {
				if k := len(strings.Fields(s)); k >= 5 && k <= 18 {
					good = append(good, s)
				}
			}
			shuffle(rng, good)
			for _, s := range good {
				if g := m.cloze(s, used); g != nil {
					used[g["options"].([]string)[g["answer"].(int)]] = true
					items = append(items, g)
				}
				if len(items) == n {
					break
				}
			}
		} else {
			var words []string
			for _, w := range m.pool {
				if utf8.RuneCountInString(w) >= 5 {
					words = append(words, w)
				}
			}
			if len(words) == 0 {
				words = m.pool
			}
			if len(words) >= n {
				words = sample(rng, words, n)
			} else {
				few := words
				words = make([]string, n)
				for i := range words {
					words[i] = few[rng.IntN(len(few))]
				}
			}
			flags := make([]int, n)
			for i := range flags {
				flags[i] = i % 2
			}
			shuffle(rng, flags)
			for i, w := range words {
				alt := w
				if code == "E-LEX" {
					if flags[i] == 1 {
						alt = m.fake(w)
					}
					items = append(items, M{"text": alt, "answer": flags[i]})
				} else {
					if flags[i] == 1 {
						alt = m.swap(w, 1)
					}
					items = append(items, M{"left": w, "right": alt, "answer": flags[i]})
				}
			}
			if out["options"] = []string{"СЛОВО", "НЕ СЛОВО"}; code != "E-LEX" {
				out["options"], out["layout"] = []string{"ОДИНАКОВЫЕ", "РАЗНЫЕ"}, "sides"
			}
		}
		out["items"] = items
	}
	return out
}

// Stats — цифры экрана.
type Stats struct {
	Words, Right, Total, Level, Found, Errors int
	Secs                                      []float64
	Pace                                      float64
}

func stars(v float64, a, b, c float64, lower bool) int {
	for i, s := range []float64{a, b, c} {
		if lower && v <= s || !lower && v >= s {
			return 3 - i
		}
	}
	return 0
}

// Finish превращает цифры экрана в результат, звёзды и совет.
func Finish(code string, s Stats) M {
	lines := [][]string{}
	line := func(k, v string) { lines = append(lines, []string{k, v}) }
	out := M{}
	var result float64
	st, lower, advice := 0, false, ""
	secs := func(i int) float64 {
		if i < len(s.Secs) {
			return s.Secs[i]
		}
		return 0
	}
	slow := "Понимание просело: читайте чуть медленнее, скорость без смысла не считается."
	switch Kind(code) {
	case "read":
		comp := 0.0
		if s.Total > 0 {
			comp = float64(s.Right) / float64(s.Total)
		}
		if len(s.Secs) == 0 {
			s.Secs = []float64{60}
		}
		var speeds []int
		var shown []string
		for _, x := range s.Secs {
			v := rint(float64(s.Words) / math.Max(1, x) * 60)
			speeds, shown = append(speeds, v), append(shown, strconv.Itoa(v))
		}
		pct := fmt.Sprintf("%.0f%%", comp*100)
		switch code {
		case "E-WPM":
			result = float64(rint(float64(speeds[0]) * comp))
			if comp >= 0.5 {
				st = stars(result, 240, 170, 110, false)
			}
			line("Скорость, сл/мин", shown[0])
			line("Понимание", pct)
			line("С учётом понимания, сл/мин", strconv.Itoa(int(result)))
			if advice = "Это ваша точка отсчёта. Потренируйтесь неделю и повторите замер."; comp < 0.6 {
				advice = slow
			}
			out["wpm"] = speeds[0]
		case "E-RR":
			last := speeds[len(speeds)-1]
			gain := float64(last)/float64(max(1, speeds[0])) - 1
			result = float64(last)
			if st = stars(gain, 0.35, 0.2, 0.08, false); comp < 0.5 {
				st = min(1, st)
			}
			line("По проходам, сл/мин", strings.Join(shown, " → "))
			line("Прирост", fmt.Sprintf("%+.0f%%", gain*100))
			line("Понимание", pct)
			switch {
			case comp < 0.5:
				advice = slow
			case gain >= 0.08:
				advice = "Хорошо. Начните новый отрывок с темпа второго прохода."
			default:
				advice = "Разница мала: на втором и третьем проходе ведите взгляд заметно быстрее."
			}
		case "E-PCR":
			pace := s.Pace
			if pace == 0 {
				pace = float64(speeds[0])
			}
			k := 0.9
			advice = "Слишком быстро: следующий темп ниже."
			if comp >= 0.8 {
				k, advice = 1.07, "Темп по силам — в следующий раз он вырастет."
			} else if comp >= 0.6 {
				k, advice = 1, "Темп на пределе: повторите на нём же."
			}
			next := rint(pace*k/5) * 5
			result, st, out["pace"] = float64(rint(pace*comp)), stars(comp, 0.8, 0.65, 0.5, false), next
			line("Темп, сл/мин", fmt.Sprintf("%.0f", pace))
			line("Понимание", pct)
			line("Следующий темп, сл/мин", strconv.Itoa(next))
		default:
			result, st = float64(rint(comp*100)), stars(comp, 0.8, 0.6, 0.4, false)
			line("Суть схвачена", pct)
			line("Время просмотра, с", fmt.Sprintf("%.0f", math.Max(1, secs(0))))
			if advice = "Не читайте подряд: только начало предложений, имена и длинные слова."; comp >= 0.6 {
				advice = "Суть поймана за треть обычного времени."
			}
		}
	case "ladder":
		if code == "E-TAC" {
			n, ms, shown := 0, 0, "—"
			if s.Level >= 0 && s.Level < len(Flash) {
				n, ms = Flash[s.Level][0], Flash[s.Level][1]
				shown = strconv.Itoa(ms)
			}
			result, st = float64(n*1000-ms), stars(float64(s.Level), 7, 4, 1, false)
			line("Слов одним взглядом", strconv.Itoa(n))
			line("Показ, мс", shown)
			advice = "Старайтесь видеть фразу целиком, а не по словам."
		} else {
			if s.Level >= 0 && s.Level < len(Widths) {
				result = float64(Widths[s.Level])
			}
			st = stars(result, 28, 20, 12, false)
			line("Ширина взгляда, знаков", strconv.Itoa(int(result)))
			advice = "Держите взгляд на крестике: если он прыгает к буквам, результат падает."
		}
	case "trial":
		total, t := max(1, s.Total), math.Max(1, secs(0))
		wrong := float64(total - s.Right)
		a, b, c := 36.0, 25.0, 14.0
		switch code {
		case "E-GAP":
			wrong /= 3 // угаданное вычитаем: наугад верна четверть ответов
			a, b, c = 12, 8, 4
		case "E-LEX":
			a, b, c = 45, 32, 18
		}
		result = math.Max(0, float64(rint((float64(s.Right)-wrong)/t*60)))
		st = stars(result, a, b, c, false)
		line("Верно", fmt.Sprintf("%d/%d", s.Right, total))
		line("Среднее время ответа, с", fmt.Sprintf("%.1f", t/float64(total)))
		line("Верных в минуту", strconv.Itoa(int(result)))
		if advice = "Точность высокая — теперь отвечайте быстрее."; float64(s.Right)/float64(total) < 0.8 {
			advice = "Много ошибок: сначала точность, скорость придёт."
		}
	default:
		result, _ = strconv.ParseFloat(strconv.FormatFloat((secs(0)+float64(s.Errors)*2)/float64(max(1, s.Found)), 'f', 1, 64), 64)
		lower, st = true, stars(result, 4, 7, 12, true)
		v := strconv.FormatFloat(result, 'f', 1, 64)
		line("Секунд на слово", v)
		line("Ошибки", strconv.Itoa(s.Errors))
		advice = "Не читайте строки: держите в голове вид слова и скользите взглядом сверху вниз."
	}
	out["code"], out["result"], out["lower"], out["stars"], out["lines"], out["advice"] = code, result, lower, st, lines, advice
	return out
}
