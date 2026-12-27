package mylingo

import (
	"crypto/sha1"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

const (
	Dictation = "dictation"
	Gender    = "gender"
	Sounds    = "sounds"
	Meaning   = "meaning"
	Shadow    = "shadow"
)

var drillSize = map[string]int{Dictation: 10, Gender: 20, Sounds: 20, Meaning: 10, Shadow: 8}

func IsChoice(n string) bool { return n == Gender || n == Sounds || n == Meaning }

func DrillNames(lang string, lesson int) []string {
	out := []string{Dictation, Shadow}
	if lang != "en" {
		out = append(out, Gender)
	}
	if lesson == 0 {
		out = append(out, Sounds, Meaning)
	}
	return out
}

func WordsOf(lessons []Lesson, n int) []*Item {
	seen := map[string]bool{}
	var out []*Item
	for _, l := range lessons {
		if n != 0 && l.Index != n {
			continue
		}
		for _, b := range l.Blocks {
			if b.Kind != "words" {
				continue
			}
			for _, it := range b.Items {
				if !seen[it.Slug] {
					seen[it.Slug] = true
					out = append(out, it)
				}
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return rankOr(out[i].Rank) < rankOr(out[j].Rank) })
	return out
}

func Session(cards []M, recs M, name string) []M {
	size := drillSize[name]
	var again, once, fresh, known []M
	for _, c := range cards {
		r := obj(recs[s(c["key"])])
		switch {
		case len(r) == 0:
			fresh = append(fresh, c)
		case truthy(r["known"]):
			known = append(known, c)
		case truthy(r["sortUnknown"]):
			again = append(again, c)
		default:
			once = append(once, c)
		}
	}
	for _, rows := range [][]M{again, once, known} {
		sort.SliceStable(rows, func(i, j int) bool {
			return Num(obj(recs[s(rows[i]["key"])])["at"]) < Num(obj(recs[s(rows[j]["key"])])["at"])
		})
	}
	third := size / 3
	head := func(xs []M) []M { return xs[:min(third, len(xs))] }
	tail := func(xs []M) []M { return xs[min(third, len(xs)):] }
	out := append(append([]M{}, head(again)...), head(once)...)
	for _, rest := range [][]M{fresh, tail(again), tail(once), known} {
		out = append(out, rest[:min(len(rest), size-len(out))]...)
	}
	return out
}

func Stats(cards []M, recs M) M {
	started, known, again := 0, 0, 0
	for _, c := range cards {
		r := obj(recs[s(c["key"])])
		if len(r) == 0 {
			continue
		}
		started++
		if truthy(r["known"]) {
			known++
		} else if truthy(r["sortUnknown"]) {
			again++
		}
	}
	return M{"total": len(cards), "known": known, "again": again, "started": started}
}

func RecordDrill(old M, name string, score int, at int64) M {
	good := score >= PassScore
	sure := !IsChoice(name) || Num(old["wordBest"]) >= PassScore && !truthy(old["sortUnknown"])
	out := clone(old)
	ex := obj(old["examples"])
	if ex == nil {
		ex = M{}
	}
	out["examples"] = ex
	out["wordBest"] = math.Max(Num(old["wordBest"]), float64(score))
	out["known"] = good && (sure || truthy(old["known"]))
	out["sortUnknown"] = !good
	out["at"] = at
	return out
}

var (
	limits  = map[string][2]int{"A1": {12, 45}, "A2": {12, 60}, "B1": {18, 80}, "B2": {22, 100}}
	wordRe  = regexp.MustCompile(`[\p{L}\p{Nl}\p{No}]+(?:['’\-][\p{L}\p{Nl}\p{No}]+)*['’]?`)
	Letters = map[string]string{"de": "äöüß", "fr": "éèêëàâçîïôùûœ", "es": "áéíóúüñ", "it": "àèéìòù"}
)

func badText(t string) bool {
	for _, r := range t {
		if unicode.IsDigit(r) || r == '_' {
			return true
		}
		if unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsSpace(r) || strings.ContainsRune(`.,!?¿¡;:'’"«»„“”…()-–—`, r) {
			continue
		}
		return true
	}
	return false
}

func isUpper(t string) bool {
	cased := false
	for _, r := range t {
		if unicode.IsLower(r) || unicode.IsTitle(r) {
			return false
		}
		cased = cased || unicode.IsUpper(r)
	}
	return cased
}

func dictID(t string) string {
	h := sha1.Sum([]byte(t))
	return hex.EncodeToString(h[:])[:12]
}

// spans — границы слов в рунах.
func spans(t string) [][2]int {
	var out [][2]int
	prev, pos := 0, 0
	for _, m := range wordRe.FindAllStringIndex(t, -1) {
		a := pos + utf8.RuneCountInString(t[prev:m[0]])
		b := a + utf8.RuneCountInString(t[m[0]:m[1]])
		out = append(out, [2]int{a, b})
		prev, pos = m[1], b
	}
	return out
}

func Sentences(lang, level string, words []*Item, kind string) []M {
	lim, ok := limits[BaseLevel(level)]
	if !ok {
		lim = [2]int{22, 120}
	}
	most := 0
	for _, w := range words {
		most = max(most, len(w.Examples))
	}
	seen := map[string]bool{}
	out := []M{}
	for i := 0; i < most; i++ {
		for _, w := range words {
			if i >= len(w.Examples) {
				continue
			}
			t := strings.Join(strings.Fields(w.Examples[i].EN), " ")
			n := utf8.RuneCountInString(t)
			if n < lim[0] || n > lim[1] || badText(t) || len(wordRe.FindAllString(t, -1)) < 3 || isUpper(t) {
				continue
			}
			low := strings.ToLower(t)
			if seen[low] {
				continue
			}
			seen[low] = true
			id := dictID(t)
			out = append(out, M{"id": id, "key": Prefix(lang) + kind + ":" + id, "text": t, "ru": w.Examples[i].RU, "slug": w.Slug, "word": w.Label})
		}
	}
	return out
}

type letter struct {
	c  rune
	at int
}

func letters(t []rune) []letter {
	var out []letter
	for i, ch := range t {
		if strings.ContainsRune("’‘`´", ch) {
			ch = '\''
		} else {
			ch = unicode.ToLower(ch)
		}
		switch {
		case unicode.IsLetter(ch) || unicode.IsNumber(ch) || ch == '\'':
			out = append(out, letter{ch, i})
		case (unicode.IsSpace(ch) || strings.ContainsRune("-–—", ch)) && len(out) > 0 && out[len(out)-1].c != ' ':
			out = append(out, letter{' ', i})
		}
	}
	for len(out) > 0 && out[len(out)-1].c == ' ' {
		out = out[:len(out)-1]
	}
	return out
}

func align(a, b []letter) [][2]int {
	n, m := len(a), len(b)
	swap := func(x, y rune) int {
		switch {
		case x == y:
			return 0
		case x == ' ' || y == ' ':
			return 3
		}
		return 1
	}
	cost := make([]int32, (n+1)*(m+1))
	at := func(i, j int) int { return i*(m+1) + j }
	for i := 0; i <= n; i++ {
		for j := 0; j <= m; j++ {
			if i == 0 || j == 0 {
				cost[at(i, j)] = int32(i + j)
				continue
			}
			cost[at(i, j)] = min(cost[at(i-1, j-1)]+int32(swap(a[i-1].c, b[j-1].c)), cost[at(i-1, j)]+1, cost[at(i, j-1)]+1)
		}
	}
	out := make([][2]int, 0, max(n, m))
	for i, j := n, m; i > 0 || j > 0; {
		if i > 0 && j > 0 && cost[at(i, j)] == cost[at(i-1, j-1)]+int32(swap(a[i-1].c, b[j-1].c)) {
			i, j = i-1, j-1
			out = append(out, [2]int{i, j})
			continue
		}
		if i > 0 && cost[at(i, j)] == cost[at(i-1, j)]+1 {
			i--
			out = append(out, [2]int{i, -1})
		} else {
			j--
			out = append(out, [2]int{-1, j})
		}
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

type Checked struct {
	Score int         `json:"score"`
	OK    bool        `json:"ok"`
	Marks [][2]string `json:"marks"`
	Words []string    `json:"words"`
}

func Check(text, typed string) Checked {
	t, y := []rune(text), []rune(norm.NFC.String(typed))
	a, b := letters(t), letters(y)
	state := make([]string, len(t))
	for i := range state {
		state[i] = "ok"
	}
	extra := map[int]string{}
	good, bad, place := 0, 0, 0
	for _, p := range align(a, b) {
		i, j := p[0], p[1]
		if i < 0 {
			bad++
			if b[j].c != ' ' {
				extra[place] += string(y[b[j].at])
			} else {
				extra[place] += "␣"
			}
			continue
		}
		ch, at := a[i].c, a[i].at
		place = at + 1
		if j >= 0 && ch == b[j].c {
			if ch != ' ' {
				good++
			}
		} else {
			bad++
			if j < 0 {
				state[at] = "miss"
			} else {
				state[at] = "wrong"
			}
		}
	}
	marks := [][2]string{}
	put := func(part, st string) {
		if k := len(marks) - 1; k >= 0 && marks[k][1] == st {
			marks[k][0] += part
			return
		}
		marks = append(marks, [2]string{part, st})
	}
	for i, ch := range t {
		if e, ok := extra[i]; ok {
			put(e, "extra")
		}
		put(string(ch), state[i])
	}
	if e, ok := extra[len(t)]; ok {
		put(e, "extra")
	}
	words := []string{}
	for _, sp := range spans(text) {
		wrong := false
		for _, st := range state[sp[0]:sp[1]] {
			wrong = wrong || st != "ok"
		}
		for p := range extra {
			wrong = wrong || sp[0] <= p && p <= sp[1]
		}
		if wrong {
			words = append(words, string(t[sp[0]:sp[1]]))
		}
	}
	score := 0
	if good+bad > 0 {
		score = int(math.RoundToEven(100 * float64(good) / float64(good+bad)))
	}
	if bad > 0 {
		score = min(score, 99)
	}
	return Checked{score, score >= PassScore, marks, words}
}

func Gaps(item M) [][2]int {
	text := s(item["text"])
	t := []rune(text)
	all := spans(text)
	var pool [][2]int
	for _, sp := range all {
		if sp[1]-sp[0] >= 3 {
			pool = append(pool, sp)
		}
	}
	if len(pool) == 0 {
		pool = all
	}
	want := min(5, max(1, int(math.RoundToEven(float64(len(all))/3))))
	out := [][2]int{}
	main := -1
	for i, sp := range pool {
		if sameWord(s(item["word"]), string(t[sp[0]:sp[1]])) {
			main = i
			out = append(out, sp)
			break
		}
	}
	type cand struct {
		sp [2]int
		h  string
	}
	var rest []cand
	for i, sp := range pool {
		if i != main {
			rest = append(rest, cand{sp, dictID(s(item["id"]) + strconv.Itoa(sp[0]))})
		}
	}
	sort.SliceStable(rest, func(i, j int) bool { return rest[i].h < rest[j].h })
	for _, c := range rest {
		if len(out) >= want {
			break
		}
		out = append(out, c.sp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i][0] < out[j][0] })
	return out
}

func CheckGaps(item M, answers []string) Checked {
	t := []rune(s(item["text"]))
	res := Checked{Marks: [][2]string{}, Words: []string{}}
	at, good, total := 0, 0, 0
	for k, g := range Gaps(item) {
		ans := ""
		if k < len(answers) {
			ans = answers[k]
		}
		got := Check(string(t[g[0]:g[1]]), ans)
		if g[0] > at {
			res.Marks = append(res.Marks, [2]string{string(t[at:g[0]]), "given"})
		}
		res.Marks = append(res.Marks, got.Marks...)
		res.Words = append(res.Words, got.Words...)
		good += got.Score * (g[1] - g[0])
		total += g[1] - g[0]
		at = g[1]
	}
	if at < len(t) {
		res.Marks = append(res.Marks, [2]string{string(t[at:]), "given"})
	}
	if total > 0 {
		res.Score = int(float64(good)/float64(total) + 0.5)
	}
	if len(res.Words) > 0 {
		res.Score = min(res.Score, 99)
	}
	res.OK = res.Score >= PassScore
	return res
}

func apos(w string) string { return strings.ReplaceAll(strings.ToLower(w), "’", "'") }

func lastPart(w string) string {
	if i := strings.LastIndex(w, "'"); i >= 0 {
		return w[i+1:]
	}
	return w
}

func sameWord(word, form string) bool {
	a, b := apos(word), apos(form)
	if !strings.Contains(a, "'") {
		b = or(lastPart(b), b)
	}
	if a == b {
		return true
	}
	ra, rb := []rune(a), []rune(b)
	return len(ra) >= 4 && strings.HasPrefix(b, string(ra[:max(4, len(ra)-2)])) && len(rb) <= len(ra)+3
}

func MissedSlugs(item M, wrong []string, words []*Item) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, w := range wrong {
		if sameWord(s(item["word"]), w) {
			out = append(out, s(item["slug"]))
			seen[s(item["slug"])] = true
			break
		}
	}
	bad := map[string]bool{}
	for _, w := range wrong {
		x := apos(w)
		bad[x], bad[lastPart(x)] = true, true
	}
	for _, w := range words {
		if bad[strings.ToLower(w.Label)] && !seen[w.Slug] {
			out = append(out, w.Slug)
		}
	}
	return out[:min(6, len(out))]
}

var Options = map[string][][2]string{
	"de": {{"m", "der"}, {"f", "die"}, {"n", "das"}},
	"es": {{"m", "el"}, {"f", "la"}},
	"fr": {{"m", "le"}, {"f", "la"}, {"lm", "l’"}, {"lf", "l’"}},
	"it": {{"m", "il"}, {"lo", "lo"}, {"f", "la"}, {"lm", "l’"}, {"lf", "l’"}},
}

func article(lang, opt string) string {
	for _, o := range Options[lang] {
		if o[0] == opt {
			return o[1]
		}
	}
	return ""
}

const vowels = "aeiouàâäáæèéêëìíîïòóôöœùúûü"

func set(line string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(line) {
		m[w] = true
	}
	return m
}

var (
	hFull = set(`hache haine hall hamster hanche handicap hangar harcèlement haricot harnais hasard hauteur haut-parleur
 hernie héros hibou hic hiérarchie hobby hockey hold-up homard honte horde hurlement hâte`)
	hSilent = set(`habileté habit habitant habitude haleine hallucination hameçon harmonie hébreu hélicoptère hématome
 hémorragie hépatite herbe hercule héritage héritier héroïsme herpès hésitation heure hippopotame histoire hiver
 holocauste hologramme hommage homme homosexualité honneur honnêteté hôpital horaire horizon horloge horreur
 hospice hospitalité hostilité hosto hôte hôtel huile huissier humanité humeur humidité humiliation humilité
 humour hydrogène hygiène hypocrisie hypothèque hypothèse`)
	elAgua = set(`agua águila ala alba alga alma alza ama ancla arca área arma arpa asa asma aula ave acta aura habla hacha
 hada hambre haya`)
	itLo    = regexp.MustCompile(`^(?:s[^aeiouhàèéìòù]|z|gn|ps|pn|x|y|i[aeiou])`)
	itHardI = regexp.MustCompile(`^(?:i[aeiou]|j|w|y)`)
)

//go:embed genders.json
var gendersRaw []byte

var genders = sync.OnceValue(func() map[string]map[string]string {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(gendersRaw, &raw); err != nil {
		panic(err)
	}
	out := map[string]map[string]string{}
	for lang := range Options {
		var g map[string]string
		_ = json.Unmarshal(raw[lang], &g)
		m := map[string]string{}
		for gender, line := range g {
			for _, w := range strings.Fields(line) {
				m[w+"-noun"] = gender
			}
		}
		out[lang] = m
	}
	return out
})

func GenderOf(lang, slug string) string { return genders()[lang][slug] }

func OptionOf(lang, word, gender string) string {
	w := strings.ToLower(word)
	first, _ := utf8.DecodeRuneInString(w)
	switch lang {
	case "fr":
		if first == 'h' {
			switch {
			case hSilent[w]:
				return "l" + gender
			case hFull[w]:
				return gender
			}
			return ""
		}
		if strings.ContainsRune(vowels, first) && w != "onze" {
			return "l" + gender
		}
	case "it":
		if gender == "m" && itLo.MatchString(w) {
			return "lo"
		}
		if (strings.ContainsRune(vowels, first) || first == 'h') && !itHardI.MatchString(w) {
			return "l" + gender
		}
	}
	return gender
}

func WithArticle(lang, word, opt string) string {
	if lang == "es" && opt == "f" && elAgua[strings.ToLower(word)] {
		return "el " + word
	}
	a := article(lang, opt)
	if strings.HasSuffix(a, "’") {
		return a + word
	}
	return a + " " + word
}

var endings = func() map[string][][2]string {
	src := map[string][][2]string{
		"de": {{"f", "ung heit keit schaft tion ion tät ik ei enz ie age e"}, {"m", "ling ismus or eur ang"}, {"n", "chen ment"}},
		"es": {{"f", "ción sión dad tad tud ía a"}, {"m", "aje or ismo r o"}},
		"fr": {{"f", "tion sion té ette ure ence ance ade esse ille elle ise ine ière aine ude ie ée"}, {"m", "age ment eau isme oir et ier al eil er in i u"}},
		"it": {{"f", "zione sione tà a"}, {"m", "ore ale o"}},
	}
	out := map[string][][2]string{}
	for lang, gs := range src {
		var rows [][2]string
		for _, g := range gs {
			for _, e := range strings.Fields(g[1]) {
				rows = append(rows, [2]string{e, g[0]})
			}
		}
		sort.SliceStable(rows, func(i, j int) bool { return utf8.RuneCountInString(rows[i][0]) > utf8.RuneCountInString(rows[j][0]) })
		out[lang] = rows
	}
	return out
}()

func Hint(lang, word string) M {
	w := strings.ToLower(word)
	for _, r := range endings[lang] {
		if strings.HasSuffix(w, r[0]) && utf8.RuneCountInString(w) > utf8.RuneCountInString(r[0])+1 {
			return M{"end": r[0], "gender": r[1], "article": article(lang, r[1])}
		}
	}
	return nil
}

func hintJSON(h M) any {
	if h == nil {
		return nil
	}
	return h
}

func isWordRune(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r) }

func hasWord(text, w string) bool {
	if w == "" {
		return false
	}
	fw, _ := utf8.DecodeRuneInString(w)
	lw, _ := utf8.DecodeLastRuneInString(w)
	for off := 0; off <= len(text); {
		i := strings.Index(text[off:], w)
		if i < 0 {
			return false
		}
		a := off + i
		b := a + len(w)
		before, _ := utf8.DecodeLastRuneInString(text[:a])
		after, _ := utf8.DecodeRuneInString(text[b:])
		if isWordRune(before) != isWordRune(fw) && isWordRune(after) != isWordRune(lw) {
			return true
		}
		_, n := utf8.DecodeRuneInString(text[a:])
		off = a + n
	}
	return false
}

func Nouns(lang string, words []*Item) []M {
	out := []M{}
	for _, w := range words {
		g := GenderOf(lang, w.Slug)
		if g == "" || w.Label == "" {
			continue
		}
		opt := OptionOf(lang, w.Label, g)
		if opt == "" {
			continue
		}
		ex := Example{}
		for _, x := range w.Examples {
			if hasWord(x.EN, w.Label) {
				ex = x
				break
			}
		}
		out = append(out, M{"id": w.Slug, "key": Prefix(lang) + "a:" + w.Slug, "word": w.Label, "ru": w.RU, "example": ex, "gender": g, "option": opt})
	}
	return out
}

func Answer(lang string, card M, opt string) M {
	word, want, g := s(card["word"]), s(card["option"]), s(card["gender"])
	rule := Hint(lang, word)
	full := WithArticle(lang, word, want)
	return M{"ok": opt == want, "option": want, "gender": g, "full": full, "hint": hintJSON(rule),
		"exception": rule != nil && rule["gender"] != g, "el": lang == "es" && g == "f" && strings.HasPrefix(full, "el ")}
}

//go:embed contrasts.json
var contrastsRaw []byte

type contrast struct {
	Title string      `json:"title"`
	Why   string      `json:"why"`
	Pairs [][4]string `json:"pairs"`
}

var contrasts = sync.OnceValue(func() (d struct {
	Sounds  map[string][]contrast            `json:"sounds"`
	Meaning map[string]map[string][]contrast `json:"meaning"`
}) {
	if err := json.Unmarshal(contrastsRaw, &d); err != nil {
		panic(err)
	}
	return d
})

func coin(t string) int { return int(sha1.Sum([]byte(t))[0] & 1) }

func twoRounds(pairs [][2]M) []M {
	out := make([]M, 0, 2*len(pairs))
	for r := 0; r < 2; r++ {
		for _, p := range pairs {
			out = append(out, p[coin(s(p[0]["id"]))^r])
		}
	}
	return out
}

func SoundCards(lang string) []M {
	groups := contrasts().Sounds[lang]
	most := 0
	for _, g := range groups {
		most = max(most, len(g.Pairs))
	}
	var pairs [][2]M
	for i := 0; i < most; i++ {
		for _, g := range groups {
			if i >= len(g.Pairs) {
				continue
			}
			p := g.Pairs[i]
			var two [2]M
			for n := 0; n < 2; n++ {
				id := fmt.Sprintf("%s|%s|%d", p[0], p[2], n)
				two[n] = M{"id": id, "key": Prefix(lang) + "s:" + id, "text": p[n*2], "options": []string{p[0], p[2]},
					"means": []string{p[1], p[3]}, "right": n, "title": g.Title}
			}
			pairs = append(pairs, two)
		}
	}
	return twoRounds(pairs)
}

func Meanings(lang, level string) []M {
	lv := contrasts().Meaning[lang]
	rules := lv[BaseLevel(level)]
	if len(rules) == 0 {
		rules = lv["B2"]
	}
	var pairs [][2]M
	for _, r := range rules {
		for _, p := range r.Pairs {
			swap := coin(p[0] + p[2])
			opts := []string{p[swap*2+1], p[(1-swap)*2+1]}
			var two [2]M
			for n := 0; n < 2; n++ {
				id := dictID(p[n*2])
				o := (1 - n) * 2
				two[n] = M{"id": id, "key": Prefix(lang) + "m:" + id, "text": p[n*2], "options": opts, "right": n ^ swap, "why": r.Why,
					"mate": M{"text": p[o], "ru": p[o+1]}}
			}
			pairs = append(pairs, two)
		}
	}
	return twoRounds(pairs)
}

func Choose(card M, opt string) M {
	out := M{"ok": opt == s(card["right"]), "right": card["right"]}
	for _, k := range []string{"why", "mate"} {
		if v, ok := card[k]; ok {
			out[k] = v
		}
	}
	return out
}

func Heard(text string, variants []string) M {
	best := M{"score": 0, "ok": false, "heard": "", "words": []string{}}
	for _, v := range variants {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		got := Check(text, v)
		if got.Score > best["score"].(int) || best["heard"] == "" {
			best = M{"score": got.Score, "ok": got.OK, "heard": v, "words": got.Words}
		}
	}
	return best
}

func Pick(lang, level, name string, words []*Item) []M {
	switch name {
	case Sounds:
		return SoundCards(lang)
	case Meaning:
		return Meanings(lang, level)
	case Gender:
		return Nouns(lang, words)
	case Dictation:
		return Sentences(lang, level, words, "d")
	}
	return Sentences(lang, level, words, "v")
}

func Public(lang, name string, card, rec M) M {
	out := M{"again": truthy(rec["sortUnknown"]), "known": truthy(rec["known"])}
	keys := []string{"id", "text", "ru"}
	switch {
	case name == Gender:
		keys = []string{"id", "word", "ru", "example"}
		out["hint"] = hintJSON(Hint(lang, s(card["word"])))
	case IsChoice(name):
		keys = []string{"id", "text", "options", "means", "title"}
	case name == Dictation:
		out["gaps"] = Gaps(card)
	}
	for _, k := range keys {
		if v, ok := card[k]; ok {
			out[k] = v
		}
	}
	return out
}
