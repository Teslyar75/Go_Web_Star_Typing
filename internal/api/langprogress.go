package api

import (
	"math"
	"sort"
	"time"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/store"
)

var langDefaults = M{
	"rate": 0, "autoplay": true, "asr": true, "self_assess": true, "current_set": "top-1000",
	"speech_strictness": "normal", "daily_goal": 30, "new_per_day": 20, "reviews_per_day": 200,
	"session_len": 10, "reverse": false, "show_tr": false, "xp_to_rank": true, "warehouse_passes": 2,
	"quality_goal": 20, "cefr_unlock_pct": 80, "gloss_lang": "ui",
}

const langBase = `{"version":2,"settings":{},"words":{},"lists":[],"cards":{},"quality":{},
"xp":{"total":0,"by_day":{},"best_streak":0,"awarded":{}},"achievements":{},"attempts":[],
"review_done_days":[],"speech_best":{},"warehouse":{"flips":0,"ok":0,"by_day":{},"best":{}},
"verb_scores":{},"book_sentences":{"books":{},"cards":{},"stats":{"flips":0,"ok":0,"by_day":{}}},"grammar":{}}`

// progress — прогресс пилота в одном языке (таблица language_progress).
type progress struct {
	c    *ctx
	code string
	data M
}

func (c *ctx) knownSlugs(code string) (map[string]bool, error) {
	out := map[string]bool{}
	if c.pid() == 0 {
		return out, nil
	}
	ss, err := c.strs(`SELECT slug FROM language_word_progress WHERE pilot_id=? AND language=? AND known=1`, c.pid(), code)
	for _, s := range ss {
		out[s] = true
	}
	return out, err
}

func (c *ctx) langSortRows(code string) (map[string]sortRow, error) {
	out := map[string]sortRow{}
	if c.pid() == 0 {
		return out, nil
	}
	rs, err := c.rows(`SELECT slug, known, mark, returned_at FROM language_word_progress WHERE pilot_id=? AND language=?`, c.pid(), code)
	for _, r := range rs {
		out[str(r["slug"])] = sortRow{truthy(r["known"]), str(r["mark"]), int64(num(r["returned_at"]))}
	}
	return out, err
}

func (c *ctx) setLangMark(code, slug, mark string) error {
	r, err := c.row(`SELECT known, mark, returned_at FROM language_word_progress WHERE pilot_id=? AND language=? AND slug=?`, c.pid(), code, slug)
	if err != nil {
		return err
	}
	s := sortRow{truthy(r["known"]), str(r["mark"]), int64(num(r["returned_at"]))}
	if s.mark() != mark {
		s = s.place(mark)
	} else if r != nil {
		return nil
	}
	return c.exec(`INSERT INTO language_word_progress(pilot_id, language, slug, known, mark, returned_at, updated_at) VALUES(?,?,?,?,?,?,?)
		ON CONFLICT(pilot_id, language, slug) DO UPDATE SET known=excluded.known, mark=excluded.mark, returned_at=excluded.returned_at, updated_at=excluded.updated_at`,
		c.pid(), code, slug, b2i(s.Known), s.Mark, s.ReturnedAt, nowStamp())
}

func sub(m M, k string) M {
	v, ok := m[k].(M)
	if !ok || v == nil {
		v = M{}
		m[k] = v
	}
	return v
}

func (c *ctx) loadProgress(code string) (*progress, error) {
	data := M{}
	if c.pid() != 0 {
		r, err := c.row(`SELECT data FROM language_progress WHERE pilot_id=? AND language=?`, c.pid(), code)
		if err != nil {
			return nil, err
		}
		data = parseObj(str(r["data"]))
	}
	for k, v := range parseObj(langBase) {
		if _, ok := data[k]; !ok {
			data[k] = v
		}
	}
	st := sub(data, "settings")
	for k, v := range langDefaults {
		if _, ok := st[k]; !ok {
			st[k] = v
		}
	}
	lists := arr(data["lists"])
	fav := false
	for _, l := range lists {
		if str(obj(l)["id"]) == "favorites" {
			fav = true
		}
	}
	if !fav {
		lists = append([]any{M{"id": "favorites", "name": "Избранное", "slugs": []any{}, "created": today()}}, lists...)
	}
	data["lists"] = lists
	data["version"] = 2
	data["lang_code"] = code
	p := &progress{c, code, data}
	if c.pid() != 0 {
		if err := p.syncWords(); err != nil {
			return nil, err
		}
	}
	return p, nil
}

func (p *progress) syncWords() error {
	known, err := p.c.knownSlugs(p.code)
	if err != nil {
		return err
	}
	old := obj(p.data["words"])
	words := M{}
	for s := range known {
		w := clone(obj(old[s]))
		w["known"] = true
		words[s] = w
	}
	p.data["words"] = words
	return nil
}

func (p *progress) settings() M { return sub(p.data, "settings") }
func (p *progress) words() M    { return sub(p.data, "words") }
func (p *progress) cards() M    { return sub(p.data, "cards") }
func (p *progress) xp() M       { return sub(p.data, "xp") }
func (p *progress) totalXP() int {
	return integer(p.xp()["total"])
}

func (p *progress) save() error {
	if p.c.pid() == 0 {
		return nil
	}
	if err := p.syncWords(); err != nil {
		return err
	}
	return p.c.exec(`INSERT INTO language_progress(pilot_id, language, data, updated_at) VALUES(?,?,?,?)
		ON CONFLICT(pilot_id, language) DO UPDATE SET data=excluded.data, updated_at=excluded.updated_at`,
		p.c.pid(), p.code, toJSON(p.data), nowStamp())
}

func (p *progress) isKnown(slug string) bool { return truthy(obj(p.words()[slug])["known"]) }

func (p *progress) setKnown(slug string, v bool) error {
	item := sub(p.words(), slug)
	item["known"] = v
	mark := ""
	if v {
		mark = "known"
		if _, ok := item["known_at"]; !ok {
			item["known_at"] = today()
		}
		if st := str(item["wh_state"]); st != "away" && st != "done" {
			item["wh_state"] = "shelf"
			setdefault(item, "q_goal", 20)
			setdefault(item, "q_filled", 0)
		}
	}
	if p.c.pid() != 0 {
		if err := p.c.setLangMark(p.code, slug, mark); err != nil {
			return err
		}
	}
	if v {
		if _, err := p.awardOnce("known:"+slug, 2); err != nil {
			return err
		}
	}
	return p.save()
}

func setdefault(m M, k string, v any) {
	if _, ok := m[k]; !ok {
		m[k] = v
	}
}

func (p *progress) moveWarehouse(slug, state string) (string, error) {
	item := sub(p.words(), slug)
	prev := str(item["wh_state"])
	switch state {
	case "set":
		item["wh_state"] = ""
		return "set", p.setKnown(slug, false)
	case "away":
		item["wh_state"] = "away"
		setdefault(item, "q_goal", 20)
		setdefault(item, "q_filled", 0)
	case "done":
		item["wh_state"] = "done"
		setdefault(item, "q_goal", 20)
	default:
		item["wh_state"] = "shelf"
		setdefault(item, "q_goal", 20)
		if prev == "done" {
			item["q_filled"] = 0
			item["wh_stars"] = 0
		} else {
			setdefault(item, "q_filled", 0)
		}
	}
	var err error
	if !truthy(item["known"]) {
		err = p.setKnown(slug, true)
	} else {
		err = p.save()
	}
	if st := str(obj(p.words()[slug])["wh_state"]); st != "" {
		return st, err
	}
	return state, err
}

func orInt(v any, def int) int {
	if n := integer(v); n != 0 {
		return n
	}
	return def
}

func (p *progress) recordQuality(slug string, score, goal int) (M, error) {
	item := sub(p.words(), slug)
	if goal == 5 || goal == 10 || goal == 15 || goal == 20 {
		item["q_goal"] = goal
	}
	g := orInt(item["q_goal"], 20)
	filled := integer(item["q_filled"])
	score = clamp(score, 0, 100)
	gained := false
	if score >= 80 && filled < g {
		filled++
		item["q_filled"] = filled
		gained = true
	}
	if filled > g {
		filled = g
		item["q_filled"] = filled
	}
	stars := integer(item["wh_stars"])
	switch {
	case score >= 95:
		stars = 3
	case score >= 80:
		stars = 2
	case score >= 60:
		stars = 1
	}
	complete := g > 0 && filled >= g
	if complete && str(item["wh_state"]) != "away" {
		item["wh_state"] = "done"
		item["wh_stars"] = stars
	}
	var err error
	if !truthy(item["known"]) {
		err = p.setKnown(slug, true)
	} else {
		err = p.save()
	}
	st := obj(p.words()[slug])
	return M{"ok": true, "filled": integer(st["q_filled"]), "goal": orInt(st["q_goal"], 20), "gained": gained,
		"complete": complete, "stars": integer(st["wh_stars"]), "state": str(st["wh_state"]), "score": score}, err
}

func (p *progress) isLearned(slug string) bool {
	return integer(obj(p.cards()[slug])["interval"]) >= 21
}

type sm2 struct {
	Interval, Reps int
	Ease           float64
	Due, Last      string
}

func addDays(day string, n int) string {
	t, _ := time.Parse("2006-01-02", day)
	return t.AddDate(0, 0, n).Format("2006-01-02")
}

func (p *progress) card(slug string) sm2 {
	raw := obj(p.cards()[slug])
	if len(raw) == 0 {
		return sm2{Ease: 2.5, Due: today()}
	}
	e := num(raw["ease_factor"])
	if e == 0 {
		e = 2.5
	}
	return sm2{integer(raw["interval"]), integer(raw["repetitions"]), e, str(raw["due_date"]), str(raw["last_review"])}
}

func (s sm2) due() bool { return s.Due == "" || s.Due <= today() }

func (s sm2) next(q int) sm2 {
	s.Last = today()
	if q < 3 {
		s.Reps, s.Interval = 0, 1
	} else {
		switch s.Reps {
		case 0:
			s.Interval = 1
		case 1:
			s.Interval = 6
		default:
			s.Interval = int(math.Ceil(float64(s.Interval) * s.Ease))
		}
		s.Reps++
	}
	d := float64(5 - q)
	s.Ease = math.Max(1.3, s.Ease+(0.1-d*(0.08+d*0.02)))
	s.Due = addDays(today(), s.Interval)
	return s
}

func (p *progress) dueCards(slugs []string, limit int) []string {
	out := []string{}
	for _, s := range slugs {
		if p.card(s).due() {
			out = append(out, s)
		}
	}
	key := func(s string) string {
		if d := p.card(s).Due; d != "" {
			return d
		}
		return "9999-12-31"
	}
	sort.SliceStable(out, func(i, j int) bool { return key(out[i]) < key(out[j]) })
	return page(out, 0, limit)
}

func (p *progress) updateCard(slug string, s sm2) error {
	nz := func(v string) any {
		if v == "" {
			return nil
		}
		return v
	}
	p.cards()[slug] = M{"interval": s.Interval, "ease_factor": s.Ease, "repetitions": s.Reps, "due_date": nz(s.Due), "last_review": nz(s.Last)}
	return p.save()
}

func (p *progress) attempts() []M {
	out := []M{}
	for _, a := range arr(p.data["attempts"]) {
		if m, ok := a.(M); ok {
			out = append(out, m)
		}
	}
	return out
}

func (p *progress) mistakes(days int) []string {
	cutoff := unixNow() - float64(days*86400)
	var bad []M
	for _, a := range p.attempts() {
		if num(a["ts"]) >= cutoff && !truthy(a["correct"]) {
			bad = append(bad, a)
		}
	}
	sort.SliceStable(bad, func(i, j int) bool { return num(bad[i]["ts"]) > num(bad[j]["ts"]) })
	out, seen := []string{}, map[string]bool{}
	for _, a := range bad {
		if s := str(a["slug"]); s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func (p *progress) recentAttempts(limit int) []M {
	items := p.attempts()
	sort.SliceStable(items, func(i, j int) bool { return num(items[i]["ts"]) > num(items[j]["ts"]) })
	out := []M{}
	for _, a := range page(items, 0, max(1, limit)) {
		out = append(out, M{"ts": num(a["ts"]), "slug": str(a["slug"]), "correct": truthy(a["correct"]),
			"mode": str(a["mode"]), "latency_ms": integer(a["latency_ms"]), "quality": a["quality"]})
	}
	return out
}

func (p *progress) streak() int {
	by := obj(p.xp()["by_day"])
	n := 0
	for d := today(); integer(by[d]) > 0; d = addDays(d, -1) {
		n++
	}
	return n
}

func (p *progress) addXP(amount int) error {
	xp := p.xp()
	xp["total"] = integer(xp["total"]) + amount
	by := sub(xp, "by_day")
	by[today()] = integer(by[today()]) + amount
	if s := p.streak(); s > integer(xp["best_streak"]) {
		xp["best_streak"] = s
	}
	return p.save()
}

func (p *progress) awardOnce(key string, amount int) (bool, error) {
	aw := sub(p.xp(), "awarded")
	if _, ok := aw[key]; ok {
		return false, nil
	}
	aw[key] = true
	return true, p.addXP(amount)
}

func (p *progress) recordAttempt(slug string, correct bool, mode string, quality any) error {
	p.data["attempts"] = append(arr(p.data["attempts"]), M{"ts": unixNow(), "slug": slug, "correct": correct, "mode": mode, "latency_ms": 0, "quality": quality})
	sec := mode
	if sec == "" {
		sec = "practice"
	}
	if _, err := p.c.log(store.StudyEvent{Section: sec, Lang: p.code, Ref: slug, OK: store.Bool(correct)}); err != nil {
		return err
	}
	if correct {
		return p.addXP(1)
	}
	return p.save()
}

// ordinal — date.toordinal() Python.
func ordinal(day string) int {
	t, err := time.Parse("2006-01-02", day)
	if err != nil {
		return 0
	}
	return int(t.Unix()/86400) + 719163
}

func (p *progress) toJSON() M {
	cards := M{}
	for slug, raw := range p.cards() {
		cd := obj(raw)
		due := int64(0)
		if d := str(cd["due_date"]); d != "" {
			due = int64(ordinal(d)) * 86_400_000
		}
		e := num(cd["ease_factor"])
		if e == 0 {
			e = 2.5
		}
		cards[slug] = M{"interval": integer(cd["interval"]), "ease": e, "due": due, "known": p.isKnown(slug)}
	}
	words := M{}
	for s := range p.words() {
		words[s] = p.isKnown(s)
	}
	by := obj(p.xp()["by_day"])
	return M{
		"xp": M{"total": p.totalXP(), "by_day": by}, "cards": cards, "words": words,
		"settings": p.settings(), "attempts": p.recentAttempts(60),
		"data":  M{"xp": M{"total": p.totalXP(), "by_day": by, "best_streak": integer(p.xp()["best_streak"])}},
		"today": M{"date": today(), "xp": integer(by[today()]), "goal": orInt(p.settings()["daily_goal"], 30)},
	}
}
