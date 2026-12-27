package api

import (
	"sort"
	"strings"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/content"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/mylingo"
)

type tcWord struct {
	slug, word string
	rank       int
	sents      [][2]string
}

type tcCard struct {
	interval int
	due      string
}

type tcData struct {
	order []string
	marks map[string]string
	cOrd  []string
	cards map[string]tcCard
	wOrd  []string
	wh    map[string]string
	lists []tcList
	words func([]string) (map[string]tcWord, error)
}

type tcList struct {
	id, name string
	slugs    []string
}

func newTC() *tcData {
	return &tcData{marks: map[string]string{}, cards: map[string]tcCard{}, wh: map[string]string{}}
}

func (d *tcData) mark(s, m string) {
	if _, ok := d.marks[s]; !ok {
		d.order = append(d.order, s)
	}
	d.marks[s] = m
}

func (d *tcData) card(s string, c tcCard) {
	if _, ok := d.cards[s]; !ok {
		d.cOrd = append(d.cOrd, s)
	}
	d.cards[s] = c
}

func (d *tcData) shelf(s, st string) {
	if _, ok := d.wh[s]; !ok {
		d.wOrd = append(d.wOrd, s)
	}
	d.wh[s] = st
}

func tcClean(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if s == "" {
		return s
	}
	r := []rune(strings.TrimRight(s, "\"'»”)]"))
	if len(r) == 0 || !strings.ContainsRune(".!?…", r[len(r)-1]) {
		s += "."
	}
	return s
}

func uniq(xs ...[]string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, l := range xs {
		for _, x := range l {
			if !seen[x] {
				seen[x] = true
				out = append(out, x)
			}
		}
	}
	return out
}

func cardSents(w M) [][2]string {
	m := parseObj(str(w["meta"]))
	var out [][2]string
	ss := arr(m["sentences"])
	for _, v := range ss[:min(5, len(ss))] {
		s := obj(v)
		if en := strings.TrimSpace(str(s["en"])); en != "" {
			out = append(out, [2]string{en, strings.TrimSpace(str(s["ru"]))})
		}
	}
	if ex := strings.TrimSpace(str(w["example"])); len(out) == 0 && ex != "" {
		out = append(out, [2]string{ex, strings.TrimSpace(str(m["example_ru"]))})
	}
	return out
}

func (c *ctx) tcEnglish() (*tcData, error) {
	d := newTC()
	pid := c.pid()
	rs, err := c.rows(`SELECT p.known, p.mark, p.returned_at, p.reps, p.interval, p.due, p.wh_state, v.slug, v.word
		FROM card_progress p JOIN vocab_words v ON v.id=p.word_id WHERE p.pilot_id=? ORDER BY p.id`, pid)
	if err != nil {
		return nil, err
	}
	for _, r := range rs {
		s := orS(r["slug"], r["word"])
		sr := cardSort(r)
		m, st := sr.mark(), str(r["wh_state"])
		d.mark(s, m)
		if integer(r["reps"]) != 0 || integer(r["interval"]) != 0 || m == "" && sr.ReturnedAt == 0 && st == "" {
			d.card(s, tcCard{integer(r["interval"]), cut(str(r["due"]), 10)})
		}
		if st != "" {
			d.shelf(s, st)
		}
	}
	items := map[string][]string{}
	rs, err = c.rows(`SELECT i.list_id, v.slug, v.word FROM english_list_items i JOIN vocab_words v ON v.id=i.word_id
		JOIN english_lists l ON l.id=i.list_id WHERE l.pilot_id=? ORDER BY i.id`, pid)
	if err != nil {
		return nil, err
	}
	for _, r := range rs {
		k := str(r["list_id"])
		items[k] = append(items[k], orS(r["slug"], r["word"]))
	}
	if rs, err = c.rows(`SELECT id, name FROM english_lists WHERE pilot_id=? ORDER BY id`, pid); err != nil {
		return nil, err
	}
	for _, r := range rs {
		id := str(r["id"])
		d.lists = append(d.lists, tcList{id, str(r["name"]), items[id]})
	}
	d.words = func(slugs []string) (map[string]tcWord, error) {
		out := map[string]tcWord{}
		for i := 0; i < len(slugs); i += 500 {
			part := slugs[i:min(len(slugs), i+500)]
			args := make([]any, len(part))
			for j, s := range part {
				args[j] = s
			}
			ws, err := c.rows(`SELECT `+enWordCols+` FROM vocab_words WHERE slug IN (`+placeholders(len(part))+`)`, args...)
			if err != nil {
				return nil, err
			}
			for _, w := range ws {
				if ss := cardSents(w); len(ss) > 0 {
					s := str(w["slug"])
					out[s] = tcWord{s, str(w["word"]), integer(w["rank"]), ss}
				}
			}
		}
		return out, nil
	}
	return d, nil
}

func sortedKeys(m M) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

func (c *ctx) tcPlugin(code string) (*tcData, error) {
	d := newTC()
	p, err := c.loadProgress(code)
	if err != nil {
		return nil, err
	}
	rs, err := c.rows(`SELECT slug, known, mark, returned_at FROM language_word_progress WHERE pilot_id=? AND language=? ORDER BY id`, c.pid(), code)
	if err != nil {
		return nil, err
	}
	for _, r := range rs {
		d.mark(str(r["slug"]), cardSort(r).mark())
	}
	cards := obj(p.data["cards"])
	for _, s := range sortedKeys(cards) {
		if cd, ok := cards[s].(M); ok {
			d.card(s, tcCard{integer(cd["interval"]), str(cd["due_date"])})
		}
	}
	words := obj(p.data["words"])
	for _, s := range sortedKeys(words) {
		if st := str(obj(words[s])["wh_state"]); st != "" {
			d.shelf(s, st)
		}
	}
	for _, v := range arr(p.data["lists"]) {
		l, ok := v.(M)
		if !ok {
			continue
		}
		var ss []string
		for _, s := range strList(l["slugs"]) {
			if s != "" {
				ss = append(ss, s)
			}
		}
		d.lists = append(d.lists, tcList{str(l["id"]), str(l["name"]), ss})
	}
	dict := content.Dict(code)
	d.words = func(slugs []string) (map[string]tcWord, error) {
		out := map[string]tcWord{}
		for _, s := range slugs {
			w := dict.Word(s)
			if w == nil {
				continue
			}
			var ss [][2]string
			for _, e := range w.Ex {
				if e[0] != "" && len(ss) < 5 {
					ss = append(ss, e)
				}
			}
			if len(ss) > 0 {
				out[s] = tcWord{s, w.Lemma, w.Rank, ss}
			}
		}
		return out, nil
	}
	return d, nil
}

// next — номер первого непройденного урока.
func (p *pathPilot) next(ls []mylingo.Lesson) int {
	infos := make([]mylingo.Info, len(ls))
	for i, l := range ls {
		infos[i] = p.view.Lesson(l)
	}
	return mylingo.NextOf(infos)
}

// tcLesson — урок «Пути», на котором стоит пилот, и его слова с примерами.
// Место в «Пути» браузер присылает сам; без него — первый непройденный урок первого уровня.
func (c *ctx) tcLesson(code, level string, n int) (M, []tcWord, error) {
	levels, err := pathLevels(code)
	if err != nil || len(levels) == 0 {
		return nil, nil, nil //nolint:nilerr // у языка нет материалов
	}
	open := false
	for _, l := range levels {
		open = open || l == level
	}
	if open {
		g, err := c.pathGate(code, level)
		if err != nil {
			return nil, nil, err
		}
		open = truthy(g["unlocked"])
	}
	if !open {
		level, n = levels[0], 0
	}
	ls, err := pathLessons(code, level)
	if err != nil || len(ls) == 0 {
		return nil, nil, nil //nolint:nilerr // то же
	}
	if n < 1 || n > len(ls) {
		p, err := c.pathPilot(code, ls)
		if err != nil {
			return nil, nil, err
		}
		n = max(0, p.next(ls)) + 1
	}
	lesson := ls[n-1]
	var out []tcWord
	seen := map[string]bool{}
	for _, b := range lesson.Blocks {
		for _, it := range b.Items {
			if seen[it.Key] || it.Kind == "grammar" {
				continue
			}
			seen[it.Key] = true
			var ss [][2]string
			if it.Kind == "verb" {
				v := epFindVerb(it.SourceID)
				if v == nil {
					v = &epVerb{Lemma: it.SourceID}
				}
				for _, t := range epVerbTenses(v) {
					if ex := obj(t["example"]); truthy(ex["en"]) {
						ss = append(ss, [2]string{str(ex["en"]), str(ex["ru"])})
					}
				}
			} else {
				for _, e := range it.Examples {
					ss = append(ss, [2]string{e.EN, e.RU})
				}
			}
			if len(ss) > 0 {
				out = append(out, tcWord{orS(it.Slug, it.Key), it.Label, 0, ss})
			}
		}
	}
	info := pathTopic(lesson)
	info["level"], info["count"] = level, len(out)
	return info, out, nil
}

func init() {
	on("GET", "/api/typing-cards/{code}", func(c *ctx) (any, error) {
		code := c.param("code")
		switch code {
		case "en", "de", "fr", "es", "it":
		default:
			return nil, herr(404, "unknown language")
		}
		per, err := c.qr("per_word", 1, 1, 5)
		if err != nil {
			return nil, err
		}
		off, err := c.qr("offset", 0, 0, 1<<30)
		if err != nil {
			return nil, err
		}
		lim, err := c.qr("limit", 20, 1, 100)
		if err != nil {
			return nil, err
		}
		level := c.q("level")
		n, err := c.qr("n", 0, 0, 1<<30)
		if err != nil || rlen(level) > 8 {
			return nil, herr(422, "invalid lesson")
		}
		var d *tcData
		if code == "en" {
			d, err = c.tcEnglish()
		} else {
			d, err = c.tcPlugin(code)
		}
		if err != nil {
			return nil, err
		}
		var unknown, known, review, away, shelf []string
		for _, s := range d.order {
			switch d.marks[s] {
			case "unknown":
				unknown = append(unknown, s)
			case "known":
				known = append(known, s)
			}
		}
		learned := func(s string) bool { return d.cards[s].interval >= 21 }
		for _, s := range d.cOrd {
			if d.marks[s] != "known" && !learned(s) {
				review = append(review, s)
			}
		}
		sort.SliceStable(review, func(i, j int) bool { return d.cards[review[i]].due < d.cards[review[j]].due })
		for _, s := range d.wOrd {
			if d.wh[s] == "away" {
				away = append(away, s)
			}
		}
		for _, s := range uniq(known, d.cOrd) {
			st := d.wh[s]
			if (d.marks[s] == "known" || learned(s)) && st != "away" && st != "done" && st != "set" {
				shelf = append(shelf, s)
			}
		}
		ids := []string{"study", "unknown", "review", "warehouse", "known"}
		groups := map[string][]string{"study": uniq(unknown, review, away), "unknown": unknown, "review": review, "warehouse": shelf, "known": known}
		names := map[string]string{}
		for _, l := range d.lists {
			k := "list:" + l.id
			if _, ok := groups[k]; !ok {
				ids = append(ids, k)
			}
			groups[k], names[k] = l.slugs, l.name
		}
		source := c.qs("source", "study")
		lesson, lessonWords, err := c.tcLesson(code, level, n)
		if err != nil {
			return nil, err
		}
		if _, ok := groups[source]; !ok && !(source == "lesson" && len(lessonWords) > 0) {
			source = "study"
		}
		var all []string
		for _, id := range ids {
			all = append(all, groups[id]...)
		}
		have, err := d.words(uniq(all))
		if err != nil {
			return nil, err
		}
		var chosen []tcWord
		for _, s := range groups[source] {
			if w, ok := have[s]; ok {
				chosen = append(chosen, w)
			}
		}
		if source == "lesson" {
			chosen = lessonWords
		}
		if source == "unknown" || source == "known" || source == "warehouse" {
			sort.SliceStable(chosen, func(i, j int) bool {
				a, b := orInt(chosen[i].rank, 1e9), orInt(chosen[j].rank, 1e9)
				if a != b {
					return a < b
				}
				return strings.ToLower(chosen[i].word) < strings.ToLower(chosen[j].word)
			})
		}
		rows := []M{}
		seen := map[string]bool{}
		for _, w := range chosen {
			for _, s := range w.sents[:min(per, len(w.sents))] {
				if en := tcClean(s[0]); en != "" && !seen[en] {
					seen[en] = true
					rows = append(rows, M{"slug": w.slug, "word": w.word, "en": en, "ru": strings.Join(strings.Fields(s[1]), " "), "tr_lang": "ru"})
				}
			}
		}
		sources := []M{}
		for _, id := range ids {
			n := 0
			for _, s := range groups[id] {
				if _, ok := have[s]; ok {
					n++
				}
			}
			sources = append(sources, M{"id": id, "name": names[id], "count": n})
		}
		var about any
		if len(lessonWords) > 0 {
			about = lesson
		}
		return M{"lang": code, "source": source, "lesson": about, "sources": sources, "total": len(rows), "offset": off, "items": page(rows, off, lim)}, nil
	})
}
