package mylingo

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// M — JSON-объект.
type M = map[string]any

var Levels = []string{"A1", "A2", "B1.1", "B1.2", "B2.1", "B2.2", "C1", "C2"}

const (
	lessonSize     = 30
	minTopic       = 8
	verbsPerLesson = 6
	PassScore      = 80
	reviewDays     = 7
	Tenses         = 12
	NotStarted     = "not_started"
	InProgress     = "in_progress"
	Mastered       = "mastered"
	NeedsReview    = "needs_review"
)

//go:embed topics.json
var topicsRaw []byte

var (
	openTopics map[string][]string
	hints      []struct {
		rx   *regexp.Regexp
		mods map[string]bool
	}
	posTopics = map[string]string{"Существительные": "существительные", "Прилагательные": "прилагательные", "Глаголы": "глаголы",
		"Наречия": "наречия", "Служебные и другие": "служебные слова"}
)

func init() {
	var d struct {
		Topics map[string][]string `json:"topics"`
		Hints  [][2]json.RawMessage
	}
	if err := json.Unmarshal(topicsRaw, &d); err != nil {
		panic(err)
	}
	openTopics = d.Topics
	for _, h := range d.Hints {
		var rx string
		var mods []string
		_ = json.Unmarshal(h[0], &rx)
		_ = json.Unmarshal(h[1], &mods)
		set := map[string]bool{}
		for _, m := range mods {
			set[m] = true
		}
		hints = append(hints, struct {
			rx   *regexp.Regexp
			mods map[string]bool
		}{regexp.MustCompile("(?i)" + rx), set})
	}
}

func s(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	}
	return ""
}

// Num — число прогресса; всё остальное — 0.
func Num(v any) float64 {
	var f float64
	switch x := v.(type) {
	case float64:
		f = x
	case int:
		f = float64(x)
	case int64:
		f = float64(x)
	default:
		return 0
	}
	if math.IsNaN(f) || math.Abs(f) >= 1e15 {
		return 0
	}
	return f
}

func inum(v any) int {
	if t, ok := v.(string); ok {
		n, _ := strconv.Atoi(strings.TrimSpace(t))
		return n
	}
	return int(Num(v))
}

func obj(v any) M {
	m, _ := v.(M)
	return m
}

func list(v any) []M {
	switch x := v.(type) {
	case []M:
		return x
	case []any:
		out := make([]M, 0, len(x))
		for _, e := range x {
			if m, ok := e.(M); ok {
				out = append(out, m)
			}
		}
		return out
	}
	return nil
}

func truthy(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		return x != ""
	case M:
		return len(x) > 0
	case []any:
		return len(x) > 0
	}
	return Num(v) != 0
}

func clone(m M) M {
	out := make(M, len(m)+2)
	for k, v := range m {
		out[k] = v
	}
	return out
}

func or(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func BaseLevel(l string) string { b, _, _ := strings.Cut(l, "."); return strings.ToUpper(b) }

func Prefix(lang string) string {
	if lang == "en" {
		return ""
	}
	return lang + ":"
}

func FreqTag(rank int) string {
	for _, top := range []int{1000, 3000, 10000, 20000} {
		if rank > 0 && rank <= top {
			return fmt.Sprintf("top-%d", top)
		}
	}
	return ""
}

type Example struct {
	EN string `json:"en"`
	RU string `json:"ru"`
}

type Item struct {
	Key, Kind, Slug, Label, IPA, RU, Pos, Topic, Tag string
	Source, SourceID, Num, Detail, Level, Module     string
	Say, Affix, V2, V3                               string
	Irregular                                        bool
	Rank, N                                          int
	Examples                                         []Example
}

type Block struct {
	Kind  string
	Items []*Item
}

type Lesson struct {
	ID, Topic, Style string
	Index, Part      int
	Blocks           []Block
}

func examples(v any) []Example {
	out := []Example{}
	for _, r := range list(v) {
		if en := strings.TrimSpace(s(r["en"])); en != "" {
			out = append(out, Example{en, strings.TrimSpace(s(r["ru"]))})
		}
	}
	return out
}

func WordItem(lang string, w M, keyID int) *Item {
	slug := or(s(w["slug"]), s(w["word"]))
	ex := examples(w["sentences"])
	rank := inum(w["freq_rank"])
	id := slug
	if keyID != 0 {
		id = strconv.Itoa(keyID)
	}
	it := &Item{Key: Prefix(lang) + "w:" + id, Kind: "word", Slug: slug, Label: or(s(w["word"]), slug),
		IPA: s(w["ipa"]), RU: s(w["ru"]), Pos: s(w["pos"]), Topic: strings.TrimSpace(s(w["topic"])), Rank: rank, Examples: ex, N: len(ex)}
	if lang == "en" {
		it.Tag, it.N = FreqTag(rank), 0
	}
	return it
}

func GrammarItem(lang string, g M) *Item {
	src := "murphy"
	if s(g["source"]) == "advanced" {
		src = "advanced"
	}
	var num string
	switch n := g["n"].(type) {
	case int, float64, int64:
		if lang == "en" {
			num = "U" + s(n)
		} else {
			num = strings.TrimSpace(s(g["level"]) + " #" + s(n))
		}
	default:
		num = strings.ToUpper(s(n))
	}
	id := s(g["id"])
	return &Item{Key: Prefix(lang) + "g:" + src + ":" + id, Kind: "grammar", Source: src, SourceID: id,
		Label: s(g["title"]), Num: num, Detail: or(s(g["summary"]), s(g["en"])), Level: s(g["level"]), Module: s(g["module"]), Examples: []Example{}}
}

func PhrasalItems(verbs []M, base string) []*Item {
	var out []*Item
	for _, v := range verbs {
		for _, e := range list(v["entries"]) {
			lv := strings.ToUpper(s(e["level"]))
			if lv == base || lv == "" && base == "B1" {
				ex := examples(e["examples"])
				id := s(e["id"])
				out = append(out, &Item{Key: "p:" + id, Kind: "phrasal", SourceID: id, Label: s(e["phrase"]), RU: s(e["meaning_ru"]),
					Level: s(e["level"]), Examples: ex, N: len(ex)})
			}
		}
	}
	return out
}

func FormationItems(entries []M, base string) []*Item {
	var out []*Item
	for _, e := range entries {
		if strings.ToUpper(s(e["level"])) != base {
			continue
		}
		a, b := s(e["base"]), s(e["derived"])
		id := s(e["id"])
		if id == "" {
			cat := "wf"
			if c, ok := e["category"]; ok {
				cat = s(c)
			}
			id = cat + "__" + a + "__" + b
		}
		ex := examples([]M{{"en": e["example_en"], "ru": e["example_ru"]}})
		label := or(b, a, id)
		if a != "" && b != "" {
			label = a + " → " + b
		}
		out = append(out, &Item{Key: "f:" + id, Kind: "formation", SourceID: id, Label: label, Say: or(b, a), RU: s(e["meaning_ru"]),
			Affix: s(e["affix"]), Detail: s(e["rule"]), IPA: s(e["ipa"]), Level: s(e["level"]), Examples: ex, N: len(ex)})
	}
	return out
}

func IsIrregular(lemma, v2, v3 string) bool {
	l := strings.ToLower(strings.TrimSpace(lemma))
	ok := map[string]bool{l + "ed": true}
	if strings.HasSuffix(l, "e") {
		ok[l+"d"] = true
	}
	r := []rune(l)
	if strings.HasSuffix(l, "y") {
		ok[l[:len(l)-1]+"ied"] = true
	}
	if len(r) > 2 {
		ok[l+string(r[len(r)-1])+"ed"] = true
	}
	if strings.HasSuffix(l, "c") {
		ok[l+"ked"] = true
	}
	for _, v := range []string{v2, v3} {
		for _, p := range strings.Split(v, "/") {
			if f := strings.ToLower(strings.TrimSpace(p)); f != "" && !ok[f] {
				return true
			}
		}
	}
	return false
}

func VerbItem(v M) *Item {
	l := strings.ToLower(strings.TrimSpace(s(v["lemma"])))
	v2, v3 := s(v["v2"]), s(v["v3"])
	return &Item{Key: "v:" + l, Kind: "verb", SourceID: l, Label: l, IPA: s(v["ipa"]), RU: s(v["ru"]), Level: s(v["cefr"]),
		V2: v2, V3: v3, Irregular: IsIrregular(l, v2, v3), Rank: inum(v["rank"]), Examples: []Example{}}
}

func rankOr(r int) int {
	if r == 0 {
		return 1_000_000_000
	}
	return r
}

func VerbsForLevel(verbs []M, level string) []M {
	cefr := map[string]int{"A1": 0, "A2": 1, "B1": 2, "B2": 3, "C1": 4, "C2": 5}
	c := func(v M) int {
		if n, ok := cefr[strings.ToUpper(s(v["cefr"]))]; ok {
			return n
		}
		return 3
	}
	rows := append([]M(nil), verbs...)
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if x, y := c(a), c(b); x != y {
			return x < y
		}
		if x, y := rankOr(inum(a["rank"])), rankOr(inum(b["rank"])); x != y {
			return x < y
		}
		return s(a["lemma"]) < s(b["lemma"])
	})
	i := 0
	for k, l := range Levels {
		if l == level {
			i = k
		}
	}
	n := len(Levels)
	return rows[len(rows)*i/n : len(rows)*(i+1)/n]
}

func chunk[T any](xs []T, size int) [][]T {
	var out [][]T
	for i := 0; i < len(xs); i += size {
		out = append(out, xs[i:min(len(xs), i+size)])
	}
	return out
}

func ceilDiv(a, b int) int { return (a + b - 1) / b }

type draft struct {
	topic, style string
	part         int
	words        []*Item
}

type groups struct {
	keys []string
	m    map[string][]*Item
}

func (g *groups) add(k string, w *Item) {
	if _, ok := g.m[k]; !ok {
		g.keys = append(g.keys, k)
	}
	g.m[k] = append(g.m[k], w)
}

func splitLessons(level string, words []*Item) []draft {
	themed, pos := groups{m: map[string][]*Item{}}, groups{m: map[string][]*Item{}}
	var rest []*Item
	for _, w := range words {
		switch {
		case w.Topic == "":
			rest = append(rest, w)
		case posTopics[w.Topic] != "":
			pos.add(w.Topic, w)
		default:
			themed.add(w.Topic, w)
		}
	}
	var out []draft
	add := func(topic string, parts [][]*Item) {
		for i, p := range parts {
			d := draft{topic: topic, style: "part", words: p}
			if len(parts) > 1 {
				d.part = i + 1
			}
			out = append(out, d)
		}
	}
	sort.SliceStable(themed.keys, func(i, j int) bool { return len(themed.m[themed.keys[i]]) > len(themed.m[themed.keys[j]]) })
	var misc []*Item
	for _, t := range themed.keys {
		items := themed.m[t]
		if len(items) < minTopic {
			misc = append(misc, items...)
			continue
		}
		size := lessonSize
		if len(items) < lessonSize+5 {
			size = len(items)
		}
		add(t, chunk(items, size))
	}
	add("Разные темы", chunk(misc, lessonSize))
	for _, t := range pos.keys {
		add("Лексика: "+posTopics[t], chunk(pos.m[t], lessonSize))
	}
	if len(rest) > 0 {
		names := openTopics[level]
		if len(names) == 0 {
			names = openTopics[level+".1"]
		}
		if len(names) == 0 {
			names = []string{"Тематический урок"}
		}
		count := max(1, ceilDiv(len(rest), lessonSize))
		for i, p := range chunk(rest, ceilDiv(len(rest), count)) {
			d := draft{topic: names[i%len(names)], style: "num", words: p}
			if turn := i / len(names); turn > 0 {
				d.part = turn + 1
			}
			out = append(out, d)
		}
	}
	return out
}

func (d draft) title() string {
	if d.part == 0 {
		return d.topic
	}
	if d.style == "part" {
		return fmt.Sprintf("%s · часть %d", d.topic, d.part)
	}
	return fmt.Sprintf("%s · %d", d.topic, d.part)
}

func grammarPool(level string, rows []M) []M {
	var pool []M
	for _, g := range rows {
		if strings.HasPrefix(strings.ToUpper(s(g["level"])), BaseLevel(level)) {
			pool = append(pool, g)
		}
	}
	if (strings.HasSuffix(level, ".1") || strings.HasSuffix(level, ".2")) && len(pool) > 2 {
		mid := ceilDiv(len(pool), 2)
		if strings.HasSuffix(level, ".1") {
			return pool[:mid]
		}
		return pool[mid:]
	}
	return pool
}

func pickGrammar(title string, pool []M, cursor int) ([]M, int) {
	if len(pool) == 0 {
		return nil, cursor
	}
	var mods map[string]bool
	for _, h := range hints {
		if h.rx.MatchString(title) {
			mods = h.mods
			break
		}
	}
	var picked []int
	has := map[int]bool{}
	for i, g := range pool {
		if len(picked) < 2 && mods[s(g["module"])] {
			picked = append(picked, i)
			has[i] = true
		}
	}
	c := cursor
	for len(picked) < 2 && c < cursor+len(pool) {
		i := c % len(pool)
		if !has[i] {
			picked = append(picked, i)
			has[i] = true
		}
		c++
	}
	out := make([]M, len(picked))
	for k, i := range picked {
		out[k] = pool[i]
	}
	return out, c
}

func verbsForLesson(pool []*Item, n, i int) []*Item {
	if n == 0 || len(pool) == 0 {
		return nil
	}
	total := len(pool)
	start := i * total / n
	if total >= n*5 {
		size := min(8, ceilDiv(total, n))
		end := min(total, max(start+size, (i+1)*total/n))
		return pool[start:min(end, start+8)]
	}
	var out []*Item
	for k := 0; k < min(total, verbsPerLesson); k++ {
		out = append(out, pool[(start+k)%total])
	}
	return out
}

func every(xs []*Item, i, n int) []*Item {
	var out []*Item
	for k := i; k < len(xs); k += n {
		out = append(out, xs[k])
	}
	return out
}

// BuildLevel собирает уроки уровня.
func BuildLevel(lang, level string, words []*Item, grammar, verbs, phrasal, formation []M) []Lesson {
	drafts := splitLessons(level, words)
	pool := grammarPool(level, grammar)
	cursor, n := 0, len(drafts)
	var vp []*Item
	for _, v := range VerbsForLevel(verbs, level) {
		vp = append(vp, VerbItem(v))
	}
	phr, frm := PhrasalItems(phrasal, BaseLevel(level)), FormationItems(formation, BaseLevel(level))
	out := make([]Lesson, 0, n)
	for i, d := range drafts {
		var picked []M
		picked, cursor = pickGrammar(d.title(), pool, cursor)
		freq := append([]*Item(nil), d.words...)
		sort.SliceStable(freq, func(a, b int) bool { return rankOr(freq[a].Rank) < rankOr(freq[b].Rank) })
		var gr []*Item
		for _, g := range picked {
			gr = append(gr, GrammarItem(lang, g))
		}
		l := Lesson{ID: fmt.Sprintf("%s%s-L%d", Prefix(lang), level, i+1), Index: i + 1, Topic: d.topic, Part: d.part, Style: d.style}
		for _, b := range []Block{{"words", d.words}, {"frequency", freq}, {"grammar", gr}, {"verbs", verbsForLesson(vp, n, i)},
			{"phrasal", every(phr, i, n)}, {"formation", every(frm, i, n)}} {
			if len(b.Items) > 0 {
				l.Blocks = append(l.Blocks, b)
			}
		}
		out = append(out, l)
	}
	return out
}

func NowMS() int64 { return time.Now().UnixMilli() }

type Info struct {
	Status string  `json:"status"`
	Pct    float64 `json:"pct"`
	Done   int     `json:"done"`
	Total  int     `json:"total"`
}

func info(st string, pct float64, done, total int) Info { return Info{st, pct, done, total} }

func ExampleStatus(rec M, index int, now int64) Info {
	p := obj(obj(rec["examples"])[strconv.Itoa(index)])
	if p == nil {
		return info(NotStarted, 0, 0, 1)
	}
	best, last := Num(p["best"]), Num(p["last"])
	switch s(p["manual"]) {
	case "known":
		return info(Mastered, 100, 1, 1)
	case "review":
		return info(NeedsReview, best, 0, 1)
	}
	if Num(p["attempts"]) == 0 {
		return info(NotStarted, 0, 0, 1)
	}
	if best >= PassScore {
		if last < PassScore && float64(now)-Num(p["at"]) > reviewDays*86_400_000 {
			return info(NeedsReview, best, 0, 1)
		}
		return info(Mastered, 100, 1, 1)
	}
	return info(NeedsReview, best, 0, 1)
}

func Aggregate(children []Info) Info {
	total := len(children)
	if total == 0 {
		return info(NotStarted, 0, 0, 0)
	}
	done, sum := 0, 0.0
	review, started := false, false
	for _, c := range children {
		if c.Status == Mastered {
			done++
			sum += 100
		} else {
			sum += c.Pct
		}
		review = review || c.Status == NeedsReview
		started = started || c.Status != NotStarted
	}
	pct := float64(int(sum/float64(total) + 0.5))
	switch {
	case review:
		return info(NeedsReview, pct, done, total)
	case done == total:
		return info(Mastered, 100, done, total)
	case started:
		return info(InProgress, pct, done, total)
	}
	return info(NotStarted, pct, done, total)
}

func slotsInfo(p M, n int, now int64) Info {
	xs := make([]Info, n)
	for i := range xs {
		xs[i] = ExampleStatus(p, i, now)
	}
	return Aggregate(xs)
}

func isDigits(k string) bool {
	if k == "" {
		return false
	}
	for _, r := range k {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func ItemStatus(it *Item, p M, known bool, verbMark string, now int64) Info {
	_, hasWord := p["wordBest"]
	word := Num(p["wordBest"])
	if n := it.N; n > 0 {
		agg := slotsInfo(p, n, now)
		switch {
		case agg.Status != NotStarted:
			return agg
		case truthy(p["sortUnknown"]):
			return info(NeedsReview, 0, 0, n)
		case hasWord && word >= PassScore:
			return info(InProgress, 50, 0, n)
		case hasWord:
			return info(NeedsReview, word, 0, n)
		case truthy(p["known"]) || known:
			return info(InProgress, 50, 0, n)
		}
		return agg
	}
	if hasWord {
		if word >= PassScore {
			return info(Mastered, 100, 1, 1)
		}
		return info(NeedsReview, word, 0, 1)
	}
	ex := M{}
	for k, v := range obj(p["examples"]) {
		if m, ok := v.(M); ok {
			ex[k] = m
		}
	}
	if it.Kind == "verb" {
		slots := Tenses
		for k := range ex {
			if isDigits(k) {
				i, _ := strconv.Atoi(k)
				slots = max(slots, min(i+1, 1000))
			}
		}
		if len(ex) > 0 {
			if agg := slotsInfo(p, slots, now); agg.Status != NotStarted {
				return agg
			}
		}
		switch {
		case truthy(p["known"]):
			return info(Mastered, 100, slots, slots)
		case truthy(p["sortUnknown"]) || verbMark == "unknown":
			return info(NeedsReview, 0, 0, slots)
		case verbMark == "known" || known:
			return info(InProgress, 50, 0, slots)
		}
		return info(NotStarted, 0, 0, slots)
	}
	if len(ex) > 0 {
		var xs []Info
		for _, v := range ex {
			if b := Num(obj(v)["best"]); b >= PassScore {
				xs = append(xs, info(Mastered, 100, 1, 1))
			} else {
				xs = append(xs, info(NeedsReview, b, 0, 1))
			}
		}
		return Aggregate(xs)
	}
	switch {
	case truthy(p["known"]):
		return info(Mastered, 100, 1, 1)
	case truthy(p["sortUnknown"]):
		return info(NeedsReview, 0, 0, 1)
	case known:
		return info(InProgress, 50, 0, 1)
	}
	return info(NotStarted, 0, 0, 1)
}

func NextOf(infos []Info) int {
	for _, want := range []string{NeedsReview, InProgress, NotStarted} {
		for i, x := range infos {
			if x.Status == want {
				return i
			}
		}
	}
	return -1
}

func RecordExample(rec M, index, score int, now int64) M {
	out := clone(rec)
	ex := clone(obj(rec["examples"]))
	k := strconv.Itoa(index)
	old := obj(ex[k])
	ex[k] = M{"best": math.Max(Num(old["best"]), float64(score)), "last": score, "attempts": int(Num(old["attempts"])) + 1, "at": now}
	out["examples"], out["at"] = ex, now
	return out
}

func withExamples(rec M) M {
	out := clone(rec)
	if _, ok := out["examples"]; !ok {
		out["examples"] = M{}
	}
	return out
}

func RecordWord(rec M, score int, now int64) M {
	out := withExamples(rec)
	out["wordBest"], out["at"] = math.Max(Num(rec["wordBest"]), float64(score)), now
	return out
}

func SetKnown(rec M, known bool, now int64) M {
	out := withExamples(rec)
	out["known"], out["at"] = known, now
	return out
}

func SetManual(rec M, index int, mark string, now int64) M {
	out := clone(rec)
	ex := clone(obj(rec["examples"]))
	k := strconv.Itoa(index)
	row := M{"best": 0, "last": 0, "attempts": 0}
	for a, b := range obj(ex[k]) {
		row[a] = b
	}
	row["at"] = now
	delete(row, "manual")
	if mark != "" {
		row["manual"] = mark
	}
	ex[k] = row
	out["examples"], out["at"] = ex, now
	return out
}

func mergeExample(a, b M) M {
	out := clone(a)
	if len(a) == 0 || Num(b["at"]) > Num(a["at"]) {
		out = clone(b)
	}
	out["best"] = math.Max(Num(a["best"]), Num(b["best"]))
	out["attempts"] = math.Max(Num(a["attempts"]), Num(b["attempts"]))
	out["last"], out["at"] = Num(out["last"]), Num(out["at"])
	return out
}

// MergeItem сливает прогресс карточки с двух устройств.
func MergeItem(mine, theirs M) M {
	newer := mine
	if len(mine) == 0 || Num(theirs["at"]) > Num(mine["at"]) {
		newer = theirs
	}
	ex := clone(obj(mine["examples"]))
	for idx, v := range obj(theirs["examples"]) {
		if e, ok := v.(M); ok && isDigits(idx) {
			ex[idx] = mergeExample(obj(ex[idx]), e)
		}
	}
	out := M{"examples": ex}
	for _, k := range []string{"known", "sortUnknown"} {
		if b, ok := newer[k].(bool); ok {
			out[k] = b
		}
	}
	_, a := mine["wordBest"]
	_, b := theirs["wordBest"]
	if a || b {
		out["wordBest"] = math.Max(Num(mine["wordBest"]), Num(theirs["wordBest"]))
	}
	if at := math.Max(Num(mine["at"]), Num(theirs["at"])); at != 0 {
		out["at"] = at
	}
	return out
}

// MergeMarks сливает сортировку набора.
func MergeMarks(mine, theirs M) M {
	marks := clone(obj(mine["marks"]))
	for k, v := range obj(theirs["marks"]) {
		if m, ok := v.(string); ok && (m == "" || m == "known" || m == "unknown") {
			marks[k] = m
		}
	}
	ret, ok := theirs["returned"].([]any)
	if !ok {
		ret, _ = mine["returned"].([]any)
	}
	out := []string{}
	for _, x := range ret {
		k := s(x)
		if m, has := marks[k]; !has || m == "" {
			out = append(out, k)
		}
	}
	return M{"marks": marks, "returned": out}
}

// View — уроки вместе с прогрессом пилота.
type View struct {
	Rec   func(*Item) M
	Known func(*Item) bool
	Mark  func(*Item) string
	Now   int64
	hit   map[string]Info
}

func (v *View) Item(it *Item) Info {
	if v.hit == nil {
		v.hit = map[string]Info{}
	}
	if h, ok := v.hit[it.Key]; ok {
		return h
	}
	mark := ""
	if it.Kind == "verb" {
		mark = v.Mark(it)
	}
	h := ItemStatus(it, v.Rec(it), v.Known(it), mark, v.Now)
	v.hit[it.Key] = h
	return h
}

func (v *View) Block(b Block) Info {
	xs := make([]Info, len(b.Items))
	for i, it := range b.Items {
		xs[i] = v.Item(it)
	}
	return Aggregate(xs)
}

func (v *View) Lesson(l Lesson) Info {
	xs := make([]Info, len(l.Blocks))
	for i, b := range l.Blocks {
		xs[i] = v.Block(b)
	}
	return Aggregate(xs)
}
