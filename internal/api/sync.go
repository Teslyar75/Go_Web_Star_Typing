package api

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/mylingo"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/store"
)

var syncLangs = []string{"en", "de", "es", "fr", "it"}

type syncLang struct {
	Known, NotKnown, Unsure []string
	Back, Tr, Cards, Done   M
	Lists                   []M
	Scores, MarksBack       M
	Marks                   map[string]string
	Phrasal, WF, Grammar    []string
	PhrasalReps, WFReps     M
	XP                      int
}

func newSyncLang() *syncLang {
	return &syncLang{Known: []string{}, NotKnown: []string{}, Unsure: []string{}, Back: M{}, Tr: M{}, Cards: M{}, Done: M{},
		Lists: []M{}, Scores: M{}, MarksBack: M{}, Marks: map[string]string{}, Phrasal: []string{}, WF: []string{}, Grammar: []string{},
		PhrasalReps: M{}, WFReps: M{}}
}

func (l *syncLang) mark(r sortRow, slug string) {
	m := r.mark()
	if m == "known" {
		l.Known = append(l.Known, slug)
		return
	}
	l.NotKnown = append(l.NotKnown, slug)
	if m == "unknown" {
		l.Unsure = append(l.Unsure, slug)
	} else if r.ReturnedAt != 0 {
		l.Back[slug] = r.ReturnedAt
	}
}

func (l *syncLang) json() M {
	return M{"known": l.Known, "not_known": l.NotKnown, "unsure": l.Unsure, "back": l.Back, "tr": l.Tr, "cards": l.Cards,
		"lists": l.Lists, "done": l.Done, "scores": l.Scores, "marks": l.Marks, "marks_back": l.MarksBack, "phrasal": l.Phrasal,
		"phrasal_reps": l.PhrasalReps, "wf": l.WF, "wf_reps": l.WFReps, "grammar": l.Grammar, "xp": l.XP}
}

func easeOr(v any) float64 {
	if e := num(v); e != 0 {
		return e
	}
	return 2.5
}

func verbScores(in map[string]int) map[string]int {
	out := map[string]int{}
	for k, v := range in {
		if i := strings.LastIndex(k, ":"); i >= 0 {
			t := k[i+1:]
			if n, err := strconv.Atoi(t); err == nil && n >= 0 && n < len(epTenses) && strings.Trim(t, "0123456789") == "" {
				k = k[:i] + ":" + epTenses[n][0]
			}
		}
		out[k] = max(out[k], v)
	}
	return out
}

func (c *ctx) syncLessons(lang string) ([]string, error) {
	ks, err := c.workedKeys(lang, "lesson")
	out := []string{}
	for k := range ks {
		if _, id, ok := strings.Cut(k, ":"); ok {
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out, err
}

func (c *ctx) rawEnSettings() (M, error) {
	r, err := c.row(`SELECT data FROM english_settings WHERE pilot_id=?`, c.pid())
	return parseObj(str(r["data"])), err
}

func (c *ctx) syncEnglish() (M, error) {
	o, pid := newSyncLang(), c.pid()
	rs, err := c.rows(`SELECT p.*, v.slug, v.word FROM card_progress p JOIN vocab_words v ON v.id=p.word_id WHERE p.pilot_id=? ORDER BY p.id`, pid)
	if err != nil {
		return nil, err
	}
	for _, r := range rs {
		s := orS(r["slug"], r["word"])
		o.mark(cardSort(r), s)
		if t := str(r["my_tr"]); t != "" {
			o.Tr[s] = t
		}
		if reps, iv := integer(r["reps"]), integer(r["interval"]); reps != 0 || iv != 0 {
			o.Cards[s] = M{"ef": easeOr(r["ease"]), "interval": iv, "reps": reps, "due": cut(str(r["due"]), 10)}
		}
		if str(r["wh_state"]) == "done" {
			o.Done[s] = M{"stars": integer(r["wh_stars"]), "avg": num(r["wh_avg"])}
		}
		o.XP += integer(r["english_xp"])
	}
	items := map[string][]string{}
	if rs, err = c.rows(`SELECT i.list_id, v.slug, v.word FROM english_list_items i JOIN vocab_words v ON v.id=i.word_id
		JOIN english_lists l ON l.id=i.list_id WHERE l.pilot_id=? ORDER BY i.id`, pid); err != nil {
		return nil, err
	}
	for _, r := range rs {
		k := str(r["list_id"])
		items[k] = append(items[k], orS(r["slug"], r["word"]))
	}
	if rs, err = c.rows(`SELECT id, name, kind FROM english_lists WHERE pilot_id=? ORDER BY id`, pid); err != nil {
		return nil, err
	}
	for _, r := range rs {
		o.Lists = append(o.Lists, M{"name": r["name"], "fav": str(r["kind"]) == "favorite", "slugs": append([]string{}, items[str(r["id"])]...)})
	}
	if rs, err = c.rows(`SELECT score_key, best_score FROM verb_scores WHERE pilot_id=?`, pid); err != nil {
		return nil, err
	}
	sc := map[string]int{}
	for _, r := range rs {
		sc[str(r["score_key"])] = integer(r["best_score"])
	}
	for k, v := range verbScores(sc) {
		o.Scores[k] = v
	}
	if rs, err = c.rows(`SELECT lemma, mark, returned_at FROM verb_marks WHERE pilot_id=?`, pid); err != nil {
		return nil, err
	}
	for _, r := range rs {
		l, m := str(r["lemma"]), str(r["mark"])
		if m == "known" || m == "unknown" {
			o.Marks[l] = m
		} else if m == "" && num(r["returned_at"]) != 0 {
			o.MarksBack[l] = int64(num(r["returned_at"]))
		}
	}
	if o.Phrasal, err = c.strs(`SELECT entry_id FROM phrasal_known WHERE pilot_id=? ORDER BY entry_id`, pid); err != nil {
		return nil, err
	}
	if rs, err = c.rows(`SELECT entry_id, count FROM phrasal_reps WHERE pilot_id=?`, pid); err != nil {
		return nil, err
	}
	for _, r := range rs {
		o.PhrasalReps[str(r["entry_id"])] = integer(r["count"])
	}
	st, err := c.rawEnSettings()
	if err != nil {
		return nil, err
	}
	if wf, ok := st["wf_known"].([]any); ok {
		o.WF = strList(wf)
	}
	for k, v := range obj(st["wf_reps"]) {
		o.WFReps[k] = integer(v)
	}
	o.Grammar, err = c.syncLessons("en")
	return o.json(), err
}

func (c *ctx) syncLanguage(lang string) (M, error) {
	o := newSyncLang()
	rs, err := c.rows(`SELECT slug, known, mark, returned_at FROM language_word_progress WHERE pilot_id=? AND language=? ORDER BY id`, c.pid(), lang)
	if err != nil {
		return nil, err
	}
	for _, r := range rs {
		o.mark(cardSort(r), str(r["slug"]))
	}
	p, err := c.loadProgress(lang)
	if err != nil {
		return nil, err
	}
	for s, v := range p.words() {
		w := obj(v)
		if t := str(w["tr"]); t != "" {
			o.Tr[s] = t
		}
		if str(w["wh_state"]) == "done" {
			o.Done[s] = M{"stars": integer(w["wh_stars"]), "avg": 0.0}
		}
	}
	for s, v := range p.cards() {
		cd := obj(v)
		if reps, iv := integer(cd["repetitions"]), integer(cd["interval"]); reps != 0 || iv != 0 {
			o.Cards[s] = M{"ef": easeOr(cd["ease_factor"]), "interval": iv, "reps": reps, "due": str(cd["due_date"])}
		}
	}
	for _, v := range arr(p.data["lists"]) {
		l, ok := v.(M)
		if !ok {
			continue
		}
		ss := []string{}
		for _, s := range arr(l["slugs"]) {
			if t, ok := s.(string); ok {
				ss = append(ss, t)
			}
		}
		o.Lists = append(o.Lists, M{"name": str(l["name"]), "fav": str(l["id"]) == "favorites", "slugs": ss})
	}
	o.XP = p.totalXP()
	o.Grammar, err = c.syncLessons(lang)
	return o.json(), err
}

func (c *ctx) exportPath() (M, error) {
	p, err := c.pathProgress()
	if err != nil {
		return nil, err
	}
	var ids []any
	for k := range p {
		if n, ok := strings.CutPrefix(k, "w:"); ok && n != "" && strings.Trim(n, "0123456789") == "" {
			id, _ := strconv.ParseInt(n, 10, 64)
			ids = append(ids, id)
		}
	}
	names := map[string]string{}
	for i := 0; i < len(ids); i += 500 {
		part := ids[i:min(len(ids), i+500)]
		rs, err := c.rows(`SELECT id, slug, word FROM vocab_words WHERE id IN (`+placeholders(len(part))+`)`, part...)
		if err != nil {
			return nil, err
		}
		for _, r := range rs {
			names["w:"+str(r["id"])] = "w:" + orS(r["slug"], r["word"])
		}
	}
	out := M{}
	for _, k := range sortedKeys(p) {
		rec := obj(p[k])
		k = orS(names[k], k)
		out[k] = mylingo.MergeItem(obj(out[k]), rec)
	}
	return out, nil
}

func (c *ctx) importPath(in map[string]M) (int, error) {
	r, err := c.pathRow()
	if err != nil {
		return 0, err
	}
	p := parseObj(str(r["progress"]))
	var ws []M
	for k := range in {
		if s, ok := strings.CutPrefix(k, "w:"); ok {
			ws = append(ws, M{"slug": s, "word": s})
		}
	}
	if err := c.epAttachIDs(ws); err != nil {
		return 0, err
	}
	ids := map[string]int{}
	for _, w := range ws {
		if id := integer(w["id"]); id != 0 {
			ids["w:"+str(w["slug"])] = id
		}
	}
	n := 0
	for k, rec := range in {
		real := cut(k, 200)
		if id := ids[k]; id != 0 {
			real = "w:" + itoa(id)
		}
		m := mylingo.MergeItem(obj(p[real]), rec)
		if old, ok := p[real]; !ok || toJSON(old) != toJSON(m) {
			p[real] = m
			n++
		}
	}
	if len(p) > maxPathItems {
		return 0, herr(413, M{"code": "too_large"})
	}
	if n > 0 {
		err = c.savePath(p, parseObj(str(r["marks"])))
	}
	return n, err
}

type syncDelta struct {
	Known       []string          `json:"known"`
	Unmark      []string          `json:"unmark"`
	Unsure      []string          `json:"unsure"`
	UnsureOff   []string          `json:"unsure_off"`
	Back        map[string]int64  `json:"back"`
	Tr          map[string]string `json:"tr"`
	Cards       map[string]M      `json:"cards"`
	Lists       []M               `json:"lists"`
	Done        map[string]M      `json:"done"`
	Scores      map[string]int    `json:"scores"`
	Marks       map[string]string `json:"marks"`
	MarksBack   map[string]int64  `json:"marks_back"`
	Phrasal     []string          `json:"phrasal"`
	PhrasalUn   []string          `json:"phrasal_unmark"`
	PhrasalReps map[string]int    `json:"phrasal_reps"`
	WF          []string          `json:"wf"`
	WFUn        []string          `json:"wf_unmark"`
	WFReps      map[string]int    `json:"wf_reps"`
	Grammar     []string          `json:"grammar"`
	XP          int               `json:"xp"`
}

func (d *syncDelta) valid() bool {
	for _, n := range []int{len(d.Known), len(d.Unmark), len(d.Unsure), len(d.UnsureOff), len(d.Back), len(d.Tr), len(d.Cards), len(d.Done), len(d.Scores)} {
		if n > 60_000 {
			return false
		}
	}
	for _, n := range []int{len(d.MarksBack), len(d.Phrasal), len(d.PhrasalUn), len(d.PhrasalReps), len(d.WF), len(d.WFUn), len(d.WFReps)} {
		if n > 20_000 {
			return false
		}
	}
	return len(d.Lists) <= 2000 && len(d.Grammar) <= 5000 && d.XP >= 0 && d.XP <= 100_000_000
}

type syncIn struct {
	Callsign string                `json:"callsign"`
	XP       int                   `json:"xp"`
	Langs    map[string]*syncDelta `json:"langs"`
	Missions map[string]int        `json:"missions"`
	Keys     map[string][]int      `json:"keys"`
	Runs     []M                   `json:"runs"`
	Path     map[string]M          `json:"path"`
}

func syncDate(v any) string {
	s := cut(str(v), 10)
	if _, err := time.Parse("2006-01-02", s); err != nil {
		return today()
	}
	return s
}

func setOf(xs []string) map[string]bool {
	m := make(map[string]bool, len(xs))
	for _, x := range xs {
		m[x] = true
	}
	return m
}

func keysOf[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func listSlugs(l M) []string {
	var out []string
	for _, s := range arr(l["slugs"]) {
		if t, ok := s.(string); ok {
			out = append(out, t)
		}
	}
	return out
}

func (c *ctx) syncWorked(lang, kind string, keys map[string]bool) (int, error) {
	rs, err := c.rows(`SELECT item_key, worked, total FROM course_item_progress WHERE pilot_id=? AND language=? AND kind=?`, c.pid(), lang, kind)
	if err != nil {
		return 0, err
	}
	have := map[string]M{}
	for _, r := range rs {
		have[str(r["item_key"])] = r
	}
	n := 0
	for _, k := range keysOf(keys) {
		k = cut(k, 200)
		r := have[k]
		if truthy(r["worked"]) {
			continue
		}
		t := max(1, integer(r["total"]))
		if _, err := c.markWorked(lang, kind, k, t, t, 0); err != nil {
			return n, err
		}
		have[k] = M{"worked": 1}
		n++
	}
	return n, nil
}

func lessonKeys(xs []string) map[string]bool {
	m := map[string]bool{}
	for _, x := range xs {
		m[lessonKey(x)] = true
	}
	return m
}

func (c *ctx) vocabBy(col string, vals []string) ([]M, error) {
	var out []M
	for i := 0; i < len(vals); i += 500 {
		part := vals[i:min(len(vals), i+500)]
		args := make([]any, len(part))
		for j, v := range part {
			args[j] = v
		}
		rs, err := c.rows(`SELECT id, slug, word FROM vocab_words WHERE `+col+` IN (`+placeholders(len(part))+`) ORDER BY id`, args...)
		if err != nil {
			return nil, err
		}
		out = append(out, rs...)
	}
	return out, nil
}

func (c *ctx) slugIDs(slugs map[string]bool) (map[string]int64, error) {
	out := map[string]int64{}
	var real, lab []string
	for _, s := range keysOf(slugs) {
		t := strings.TrimSpace(s)
		switch {
		case t == "":
		case strings.HasPrefix(t, "w:") || strings.HasPrefix(t, "dev:"):
			lab = append(lab, s)
		default:
			real = append(real, s)
		}
	}
	if len(real) > 0 {
		if err := c.ensureVocab(); err != nil {
			return nil, err
		}
		rs, err := c.vocabBy("slug", real)
		if err != nil {
			return nil, err
		}
		for _, r := range rs {
			out[str(r["slug"])] = int64(integer(r["id"]))
		}
		var miss []string
		for _, s := range real {
			if out[s] == 0 {
				miss = append(miss, s)
			}
		}
		if rs, err = c.vocabBy("word", miss); err != nil {
			return nil, err
		}
		for _, r := range rs {
			if w := str(r["word"]); out[w] == 0 {
				out[w] = int64(integer(r["id"]))
			}
		}
		for _, s := range miss {
			if out[s] != 0 {
				continue
			}
			w := cut(s, 64)
			if err := c.exec(`INSERT OR IGNORE INTO vocab_words(word, slug, translation, example, rank, meta) VALUES(?,?,'','',999999,'')`, w, cut(s, 80)); err != nil {
				return nil, err
			}
			id, err := c.count(`SELECT id FROM vocab_words WHERE word=?`, w)
			if err != nil {
				return nil, err
			}
			out[s] = int64(id)
		}
	}
	rs, err := c.vocabBy("slug", lab)
	for _, r := range rs {
		out[str(r["slug"])] = int64(integer(r["id"]))
	}
	return out, err
}

func (c *ctx) applyEnglish(d *syncDelta) (int, error) {
	pid, n := c.pid(), 0
	slugs := setOf(uniq(d.Known, keysOf(d.Tr), keysOf(d.Cards), keysOf(d.Done), d.Unsure, keysOf(d.Back), d.UnsureOff))
	for _, l := range d.Lists {
		for _, s := range listSlugs(l) {
			slugs[s] = true
		}
	}
	ids, err := c.slugIDs(slugs)
	if err != nil {
		return 0, err
	}
	un, err := c.vocabBy("slug", d.Unmark)
	if err != nil {
		return 0, err
	}
	rs, err := c.rows(`SELECT * FROM card_progress WHERE pilot_id=? ORDER BY id`, pid)
	if err != nil {
		return 0, err
	}
	cards := map[int64]M{}
	dirty := map[int64]bool{}
	for _, r := range rs {
		cards[int64(integer(r["word_id"]))] = r
	}
	card := func(slug string) M {
		id := ids[slug]
		if id == 0 || err != nil {
			return nil
		}
		if cards[id] == nil {
			if cards[id], err = c.enCard(id); err != nil {
				return nil
			}
		}
		return cards[id]
	}
	touch := func(cd M) { dirty[int64(integer(cd["word_id"]))] = true; n++ }
	for _, s := range d.Known {
		if cd := card(s); cd != nil && cardSort(cd).mark() != "known" {
			placeCard(cd, "known")
			if st := str(cd["wh_state"]); st != "away" && st != "done" {
				cd["wh_state"] = "shelf"
			}
			touch(cd)
		}
	}
	for _, r := range un {
		if cd := cards[int64(integer(r["id"]))]; cd != nil && cardSort(cd).mark() == "known" {
			placeCard(cd, "")
			if str(cd["wh_state"]) == "shelf" {
				cd["wh_state"] = ""
			}
			touch(cd)
		}
	}
	for _, s := range d.Unsure {
		if cd := card(s); cd != nil && cardSort(cd).mark() != "unknown" {
			placeCard(cd, "unknown")
			touch(cd)
		}
	}
	for _, s := range d.UnsureOff {
		if cd := card(s); cd != nil && cardSort(cd).mark() == "unknown" {
			placeCard(cd, "")
			touch(cd)
		}
	}
	for _, s := range keysOf(d.Back) {
		at := d.Back[s]
		if cd := card(s); cd != nil {
			if r := cardSort(cd); r.mark() == "" && at > r.ReturnedAt {
				cd["returned_at"] = at
				touch(cd)
			}
		}
	}
	for _, s := range keysOf(d.Tr) {
		t := d.Tr[s]
		if cd := card(s); cd != nil && strings.TrimSpace(t) != "" {
			cd["my_tr"] = cut(strings.TrimSpace(t), 256)
			touch(cd)
		}
	}
	for _, s := range keysOf(d.Cards) {
		v := d.Cards[s]
		if cd := card(s); cd != nil {
			iv := integer(v["interval"])
			cd["ease"], cd["interval"], cd["reps"], cd["due"] = easeOr(v["ef"]), iv, integer(v["reps"]), syncDate(v["due"])
			if iv >= 21 {
				cd["bin"] = "learned"
			}
			touch(cd)
		}
	}
	for _, s := range keysOf(d.Done) {
		v := d.Done[s]
		if cd := card(s); cd != nil {
			cd["wh_state"] = "done"
			cd["wh_stars"] = max(integer(cd["wh_stars"]), integer(v["stars"]))
			cd["wh_avg"] = math.Max(num(cd["wh_avg"]), num(v["avg"]))
			touch(cd)
		}
	}
	if err != nil {
		return 0, err
	}
	order := make([]int64, 0, len(cards))
	sum := 0
	for id, cd := range cards {
		order = append(order, id)
		sum += integer(cd["english_xp"])
	}
	sort.Slice(order, func(i, j int) bool {
		a, b := integer(cards[order[i]]["reps"]), integer(cards[order[j]]["reps"])
		if a != b {
			return a > b
		}
		return order[i] < order[j]
	})
	if add := d.XP - sum; add > 0 && len(order) > 0 {
		share, rest := add/len(order), add%len(order)
		for i, id := range order {
			if x := share + b2i(i < rest); x > 0 {
				cards[id]["english_xp"] = integer(cards[id]["english_xp"]) + x
				dirty[id] = true
			}
		}
		n++
	}
	for _, id := range order {
		if !dirty[id] {
			continue
		}
		if err := c.saveCard(cards[id]); err != nil {
			return 0, err
		}
	}
	for _, l := range d.Lists {
		kind, name := "custom", cut(str(l["name"]), 128)
		var r M
		if truthy(l["fav"]) {
			kind = "favorite"
			r, err = c.row(`SELECT id FROM english_lists WHERE pilot_id=? AND kind=? ORDER BY id`, pid, kind)
		} else {
			r, err = c.row(`SELECT id FROM english_lists WHERE pilot_id=? AND kind=? AND name=? ORDER BY id`, pid, kind, name)
		}
		if err != nil {
			return 0, err
		}
		lid := int64(integer(r["id"]))
		if r == nil {
			if lid, err = c.insert(`INSERT INTO english_lists(pilot_id, name, kind, created_at) VALUES(?,?,?,?)`, pid, name, kind, nowStamp()); err != nil {
				return 0, err
			}
		}
		for _, s := range listSlugs(l) {
			if id := ids[s]; id != 0 {
				res, err := c.db().ExecContext(c, `INSERT OR IGNORE INTO english_list_items(list_id, word_id) VALUES(?,?)`, lid, id)
				if err != nil {
					return 0, err
				}
				k, _ := res.RowsAffected()
				n += int(k)
			}
		}
	}
	if len(d.Marks) > 0 || len(d.MarksBack) > 0 {
		if rs, err = c.rows(`SELECT lemma, mark, returned_at FROM verb_marks WHERE pilot_id=?`, pid); err != nil {
			return 0, err
		}
		have := map[string]sortRow{}
		for _, r := range rs {
			have[str(r["lemma"])] = cardSort(r)
		}
		put := func(l string, s sortRow) error {
			have[l] = s
			return c.exec(`INSERT INTO verb_marks(pilot_id, lemma, mark, returned_at, updated_at) VALUES(?,?,?,?,?)
				ON CONFLICT(pilot_id, lemma) DO UPDATE SET mark=excluded.mark, returned_at=excluded.returned_at, updated_at=excluded.updated_at`,
				pid, l, s.Mark, s.ReturnedAt, nowStamp())
		}
		for _, k := range keysOf(d.Marks) {
			l, m := cut(strings.ToLower(strings.TrimSpace(k)), 64), d.Marks[k]
			if l == "" || m != "" && m != "known" && m != "unknown" || have[l].Mark == m {
				continue
			}
			if err := put(l, have[l].place(m)); err != nil {
				return 0, err
			}
			n++
		}
		for _, k := range keysOf(d.MarksBack) {
			l, at := cut(strings.ToLower(strings.TrimSpace(k)), 64), d.MarksBack[k]
			if l == "" {
				continue
			}
			s, ok := have[l]
			if s.Mark == "" && at > 0 {
				was := s.ReturnedAt
				if _, both := d.Marks[l]; both {
					s.ReturnedAt = at
				} else {
					s.ReturnedAt = max(was, at)
				}
				n += b2i(was != s.ReturnedAt)
				ok = false
			}
			if !ok {
				if err := put(l, s); err != nil {
					return 0, err
				}
			}
		}
	}
	if len(d.Scores) > 0 {
		have := map[string]int{}
		if rs, err = c.rows(`SELECT score_key, best_score FROM verb_scores WHERE pilot_id=?`, pid); err != nil {
			return 0, err
		}
		for _, r := range rs {
			have[str(r["score_key"])] = integer(r["best_score"])
		}
		vscores := verbScores(d.Scores)
		for _, k := range keysOf(vscores) {
			v := vscores[k]
			k, v = cut(k, 128), clamp(v, 0, 100)
			if old, ok := have[k]; ok && v <= old {
				continue
			}
			if err := c.exec(`INSERT INTO verb_scores(pilot_id, score_key, best_score, updated_at) VALUES(?,?,?,?)
				ON CONFLICT(pilot_id, score_key) DO UPDATE SET best_score=excluded.best_score, updated_at=excluded.updated_at`, pid, k, v, nowStamp()); err != nil {
				return 0, err
			}
			have[k] = v
			n++
		}
		vs := map[string]bool{}
		for k, v := range d.Scores {
			if v >= 80 {
				l, _, _ := strings.Cut(k, ":")
				vs[verbKey(l)] = true
			}
		}
		if _, err := c.syncWorked("en", "verb", vs); err != nil {
			return 0, err
		}
	}
	if len(d.Phrasal) > 0 || len(d.PhrasalUn) > 0 {
		have, err := c.epPhrasalKnown()
		if err != nil {
			return 0, err
		}
		in := setOf(d.Phrasal)
		for _, e := range keysOf(in) {
			if have[e] {
				continue
			}
			if err := c.exec(`INSERT OR IGNORE INTO phrasal_known(pilot_id, entry_id, updated_at) VALUES(?,?,?)`, pid, cut(e, 128), nowStamp()); err != nil {
				return 0, err
			}
			n++
		}
		for _, e := range keysOf(setOf(d.PhrasalUn)) {
			if have[e] && !in[e] {
				if err := c.exec(`DELETE FROM phrasal_known WHERE pilot_id=? AND entry_id=?`, pid, e); err != nil {
					return 0, err
				}
				n++
			}
		}
	}
	if len(d.PhrasalReps) > 0 {
		have := map[string]int{}
		if rs, err = c.rows(`SELECT entry_id, count FROM phrasal_reps WHERE pilot_id=?`, pid); err != nil {
			return 0, err
		}
		for _, r := range rs {
			have[str(r["entry_id"])] = integer(r["count"])
		}
		for _, e := range keysOf(d.PhrasalReps) {
			v := d.PhrasalReps[e]
			e = cut(e, 128)
			if old, ok := have[e]; ok && v <= old {
				continue
			}
			v = max(0, v)
			if err := c.exec(`INSERT INTO phrasal_reps(pilot_id, entry_id, count, updated_at) VALUES(?,?,?,?)
				ON CONFLICT(pilot_id, entry_id) DO UPDATE SET count=excluded.count, updated_at=excluded.updated_at`, pid, e, v, nowStamp()); err != nil {
				return 0, err
			}
			have[e] = v
			n++
		}
	}
	if len(d.WF) > 0 || len(d.WFUn) > 0 || len(d.WFReps) > 0 {
		st, err := c.rawEnSettings()
		if err != nil {
			return 0, err
		}
		known := map[string]bool{}
		if wf, ok := st["wf_known"].([]any); ok {
			known = setOf(strList(wf))
		}
		for _, x := range d.WFUn {
			delete(known, x)
		}
		for _, x := range d.WF {
			known[x] = true
		}
		reps := clone(obj(st["wf_reps"]))
		for e, v := range d.WFReps {
			reps[e] = max(integer(reps[e]), v)
		}
		st["wf_known"], st["wf_reps"] = keysOf(known), reps
		if err := c.saveEnSettings(st); err != nil {
			return 0, err
		}
		n++
	}
	if len(d.Grammar) > 0 {
		k, err := c.syncWorked("en", "lesson", lessonKeys(d.Grammar))
		if err != nil {
			return 0, err
		}
		n += k
	}
	return n, nil
}

func (c *ctx) applyLanguage(lang string, d *syncDelta) (int, error) {
	n := 0
	p, err := c.loadProgress(lang)
	if err != nil {
		return 0, err
	}
	rows, err := c.langSortRows(lang)
	if err != nil {
		return 0, err
	}
	dirty := map[string]bool{}
	var seq []string
	mark := func(s string) {
		if !dirty[s] {
			dirty[s] = true
			seq = append(seq, s)
		}
	}
	words := p.words()
	word := func(s string) sortRow {
		r, ok := rows[s]
		if !ok {
			rows[s] = r
			mark(s)
		}
		return r
	}
	put := func(s string, r sortRow) { rows[s] = r; mark(s); n++ }
	for _, s := range d.Known {
		if r := word(s); r.mark() != "known" {
			put(s, r.place("known"))
			it := sub(words, s)
			it["known"] = true
			setdefault(it, "known_at", today())
			if st := str(it["wh_state"]); st != "away" && st != "done" {
				it["wh_state"] = "shelf"
			}
		}
	}
	known := setOf(d.Known)
	for _, s := range keysOf(setOf(d.Unmark)) {
		if r, ok := rows[s]; ok && !known[s] && r.Known {
			put(s, r.place(""))
			delete(words, s)
		}
	}
	for _, s := range d.Unsure {
		if r := word(s); r.mark() != "unknown" {
			put(s, r.place("unknown"))
			delete(words, s)
		}
	}
	for _, s := range d.UnsureOff {
		if r := rows[s]; r.mark() == "unknown" {
			put(s, r.place(""))
		}
	}
	for _, s := range keysOf(d.Back) {
		at := d.Back[s]
		if r := word(s); r.mark() == "" && at > r.ReturnedAt {
			r.ReturnedAt = at
			put(s, r)
		}
	}
	for s, t := range d.Tr {
		if w, ok := words[s].(M); ok && strings.TrimSpace(t) != "" {
			w["tr"] = cut(strings.TrimSpace(t), 256)
			n++
		}
	}
	for s, v := range d.Done {
		if w, ok := words[s].(M); ok {
			w["wh_state"], w["wh_stars"] = "done", max(integer(w["wh_stars"]), integer(v["stars"]))
			n++
		}
	}
	cards := p.cards()
	for s, v := range d.Cards {
		cd := clone(obj(cards[s]))
		cd["interval"], cd["ease_factor"], cd["repetitions"], cd["due_date"] = integer(v["interval"]), easeOr(v["ef"]), integer(v["reps"]), syncDate(v["due"])
		cd["last_review"] = cd["last_review"]
		cards[s] = cd
		n++
	}
	lists := arr(p.data["lists"])
	for _, l := range d.Lists {
		fav, name := truthy(l["fav"]), cut(str(l["name"]), 128)
		var mine M
		for _, x := range lists {
			x, ok := x.(M)
			if !ok {
				continue
			}
			isFav := str(x["id"]) == "favorites"
			if fav && isFav || !fav && !isFav && str(x["name"]) == name {
				mine = x
				break
			}
		}
		if mine == nil {
			id := "favorites"
			if !fav {
				id = fmt.Sprintf("l%d", time.Now().UnixMilli()+int64(n))
			}
			mine = M{"id": id, "name": name, "slugs": []any{}, "created": today()}
			lists = append(lists, mine)
		}
		have := arr(mine["slugs"])
		seen := setOf(strList(have))
		for _, s := range listSlugs(l) {
			if !seen[s] {
				seen[s] = true
				have = append(have, s)
				n++
			}
		}
		mine["slugs"] = have
	}
	p.data["lists"] = lists
	if len(d.Grammar) > 0 {
		k, err := c.syncWorked(lang, "lesson", lessonKeys(d.Grammar))
		if err != nil {
			return 0, err
		}
		n += k
	}
	if d.XP > p.totalXP() {
		p.xp()["total"] = d.XP
		n++
	}
	for _, s := range seq {
		r := rows[s]
		if err := c.exec(`INSERT INTO language_word_progress(pilot_id, language, slug, known, mark, returned_at, updated_at) VALUES(?,?,?,?,?,?,?)
			ON CONFLICT(pilot_id, language, slug) DO UPDATE SET known=excluded.known, mark=excluded.mark, returned_at=excluded.returned_at, updated_at=excluded.updated_at`,
			c.pid(), lang, cut(s, 256), b2i(r.Known), r.Mark, r.ReturnedAt, nowStamp()); err != nil {
			return 0, err
		}
	}
	if n > 0 {
		err = c.exec(`INSERT INTO language_progress(pilot_id, language, data, updated_at) VALUES(?,?,?,?)
			ON CONFLICT(pilot_id, language) DO UPDATE SET data=excluded.data, updated_at=excluded.updated_at`, c.pid(), lang, toJSON(p.data), nowStamp())
	}
	return n, err
}

func runKey(r M) string {
	return fmt.Sprintf("%s|%d|%d|%d|%v|%v", str(r["mode"]), integer(r["chars"]), integer(r["typed"]), integer(r["errors"]), roundN(num(r["cpm"]), 4), roundN(num(r["elapsed"]), 4))
}

func syncTime(v any) time.Time {
	switch x := v.(type) {
	case float64:
		if x > 0 && x < 1e11 {
			sec, frac := math.Modf(x)
			return time.Unix(int64(sec), int64(frac*1e9)).UTC()
		}
	case string:
		return store.ParseStamp(x)
	}
	return time.Time{}
}

func (c *ctx) applySync(b *syncIn) (M, error) {
	pid := c.pid()
	rep := M{}
	if err := c.exec(`UPDATE pilots SET xp=MAX(COALESCE(xp,0), ?) WHERE id=?`, b.XP, pid); err != nil {
		return nil, err
	}
	for _, lang := range keysOf(b.Langs) {
		d := b.Langs[lang]
		var n int
		var err error
		if lang == "en" {
			n, err = c.applyEnglish(d)
		} else {
			n, err = c.applyLanguage(lang, d)
		}
		if err != nil {
			return nil, err
		}
		rep[lang] = n
	}
	if len(b.Path) > 0 {
		n, err := c.importPath(b.Path)
		if err != nil {
			return nil, err
		}
		rep["path"] = n
	}
	for _, mid := range keysOf(b.Missions) {
		stars := b.Missions[mid]
		if err := c.exec(`INSERT INTO drill_progress(pilot_id, mission_id, best_stars, attempts, updated_at) VALUES(?,?,?,1,?)
			ON CONFLICT(pilot_id, mission_id) DO UPDATE SET best_stars=MAX(best_stars, excluded.best_stars)`, pid, cut(mid, 64), max(0, stars), nowStamp()); err != nil {
			return nil, err
		}
	}
	for _, k := range keysOf(b.Keys) {
		v := b.Keys[k]
		if k == "" || rlen(k) > 8 || len(v) != 2 {
			continue
		}
		if err := c.exec(`INSERT INTO pilot_key_stats(pilot_id, "key", hits, errors) VALUES(?,?,?,?)
			ON CONFLICT(pilot_id, "key") DO UPDATE SET hits=MAX(hits, excluded.hits), errors=MAX(errors, excluded.errors)`, pid, k, max(0, v[0]), max(0, v[1])); err != nil {
			return nil, err
		}
	}
	added := 0
	if len(b.Runs) > 0 {
		rs, err := c.rows(`SELECT mode, chars, typed, errors, cpm, elapsed FROM typing_sessions WHERE pilot_id=?`, pid)
		if err != nil {
			return nil, err
		}
		have := map[string]bool{}
		for _, r := range rs {
			have[runKey(r)] = true
		}
		for _, in := range b.Runs {
			r := clone(in)
			mode := cut(orS(r["mode"], "cargo"), 32)
			r["mode"] = mode
			k := runKey(r)
			if have[k] {
				continue
			}
			have[k] = true
			lang := "en"
			if l, _, ok := strings.Cut(str(r["mission"]), "-"); ok {
				lang = cut(l, 16)
			}
			at, client := syncTime(r["ts"]), "desktop"
			stamp := nowStamp()
			if at.IsZero() {
				client = c.client()
			} else {
				stamp = store.Stamp(at)
			}
			chars, typed, errs := integer(r["chars"]), integer(r["typed"]), integer(r["errors"])
			el, cpm, acc := num(r["elapsed"]), num(r["cpm"]), num(r["acc"])
			if err := c.exec(`INSERT INTO typing_sessions(pilot_id, text_id, mode, lang, chars, typed, errors, elapsed, cpm, acc, rhythm, best_streak, created_at)
				VALUES(?,NULL,?,?,?,?,?,?,?,?,?,?,?)`, pid, mode, lang, chars, typed, errs, el, cpm, acc, num(r["rhythm"]), integer(r["best_streak"]), stamp); err != nil {
				return nil, err
			}
			if _, err := c.log(store.StudyEvent{Section: "typing", Lang: lang, Ref: mode, Score: store.Int(int(math.RoundToEven(acc))), OK: store.Bool(acc >= 95),
				Seconds: store.Float(el), EventID: store.RunID(mode, chars, typed, errs, cpm, el), Client: client, At: at}); err != nil {
				return nil, err
			}
			added++
		}
	}
	rep["runs"] = added
	return rep, nil
}

func init() {
	on("GET", "/api/integration/sync", func(c *ctx) (any, error) {
		me, err := c.me()
		if err != nil {
			return nil, err
		}
		langs := M{}
		for _, l := range syncLangs {
			if l == "en" {
				langs[l], err = c.syncEnglish()
			} else {
				langs[l], err = c.syncLanguage(l)
			}
			if err != nil {
				return nil, err
			}
		}
		path, err := c.exportPath()
		if err != nil {
			return nil, err
		}
		missions, keys := M{}, M{}
		rs, err := c.rows(`SELECT mission_id, best_stars FROM drill_progress WHERE pilot_id=?`, me.ID)
		if err != nil {
			return nil, err
		}
		for _, r := range rs {
			missions[str(r["mission_id"])] = integer(r["best_stars"])
		}
		if rs, err = c.rows(`SELECT "key", hits, errors FROM pilot_key_stats WHERE pilot_id=?`, me.ID); err != nil {
			return nil, err
		}
		for _, r := range rs {
			keys[str(r["key"])] = []int{integer(r["hits"]), integer(r["errors"])}
		}
		if rs, err = c.rows(`SELECT chars, typed, errors, elapsed, cpm, acc, rhythm, best_streak, mode, created_at FROM typing_sessions WHERE pilot_id=? ORDER BY id DESC LIMIT 500`, me.ID); err != nil {
			return nil, err
		}
		runs := make([]M, len(rs))
		for i, r := range rs {
			ts := 0.0
			if t := store.ParseStamp(str(r["created_at"])); !t.IsZero() {
				ts = roundN(float64(t.UnixMicro())/1e6, 6)
			}
			delete(r, "created_at")
			r["ts"] = ts
			runs[len(rs)-1-i] = r
		}
		return M{"v": 1, "callsign": me.Callsign, "xp": me.XP, "skin": orS(me.Skin, "spaceship"), "langs": langs, "path": path,
			"missions": missions, "keys": keys, "runs": runs}, nil
	})
	on("POST", "/api/integration/sync", func(c *ctx) (any, error) {
		me, err := c.me()
		if err != nil {
			return nil, err
		}
		var b syncIn
		if err := c.bind(&b); err != nil {
			return nil, err
		}
		if n := rlen(b.Callsign); n < 1 || n > 64 || b.XP < 0 || b.XP > 100_000_000 || len(b.Langs) > 8 || len(b.Missions) > 5000 ||
			len(b.Keys) > 2000 || len(b.Runs) > 5000 || len(b.Path) > maxPathItems {
			return nil, herr(422, "invalid sync")
		}
		for _, d := range b.Langs {
			if d == nil || !d.valid() {
				return nil, herr(422, "invalid sync")
			}
		}
		if !strings.EqualFold(strings.TrimSpace(b.Callsign), me.Callsign) {
			return nil, herr(409, M{"code": "callsign_mismatch"})
		}
		ok := setOf(syncLangs)
		for l := range b.Langs {
			if !ok[l] {
				return nil, herr(400, M{"code": "unknown_language"})
			}
		}
		rep, err := c.applySync(&b)
		if err != nil {
			return nil, err
		}
		xp, err := c.count(`SELECT xp FROM pilots WHERE id=?`, me.ID)
		return M{"ok": true, "xp": xp, "report": rep}, err
	})
}
