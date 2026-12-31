package api

import (
	"sort"
	"strconv"
	"strings"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/content"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/store"
)

const llBase = "/api/languages/{code}"

func init() {
	on("GET", llBase, llProfile)
	on("GET", llBase+"/sets", llSets)
	on("GET", llBase+"/sets/{set_id}", llSetWords)
	on("GET", llBase+"/cefr/levels", llCefrLevels)
	on("GET", llBase+"/cefr/{level}", llCefrWords)
	on("GET", llBase+"/lookup", llLookup)
	on("GET", llBase+"/words/{slug}", llWord)
	on("POST", llBase+"/mark", llMark)
	on("POST", llBase+"/known", llKnown)
	on("GET", llBase+"/word-of-day", llWordOfDay)
	on("GET", llBase+"/review", llReview)
	on("POST", llBase+"/review", llReviewGrade)
	on("GET", llBase+"/warehouse", llWarehouse)
	on("GET", llBase+"/warehouse/cards", llWarehouseCards)
	on("POST", llBase+"/warehouse/move", llWarehouseMove)
	on("POST", llBase+"/warehouse/attempt", llWarehouseAttempt)
	on("GET", llBase+"/progress", llProgress)
	on("GET", llBase+"/overview", llOverview)
	on("POST", llBase+"/settings", llSettings)
}

func llProfile(c *ctx) (any, error) {
	l, v, err := c.llLang()
	if err != nil {
		return nil, err
	}
	examples, ru, en := 0, 0, 0
	for _, w := range v.Words {
		examples += len(w.Ex)
		if len(w.Tr["ru"]) > 0 {
			ru++
		}
		if len(w.Tr["en"]) > 0 {
			en++
		}
	}
	levels, lessons, drills, tables := 0, 0, 0, 0
	if g := content.GrammarOf(l.Code); g != nil {
		levels, lessons, tables = len(g.Levels), len(g.Lessons), len(g.Tables)
		for _, ls := range g.Lessons {
			drills += len(arr(ls["drills"]))
		}
	}
	return M{
		"code": l.Code, "name": l.NameTarget, "native_name": l.NameNative, "flag": l.Flag,
		"sections": llNonNil(l.Sections),
		"counts": M{"vocab": len(v.Words), "examples": examples, "levels": levels,
			"lessons": lessons, "drills": drills, "tables": tables},
		"glosses": M{"ru": ru, "en": en},
	}, nil
}

func llSets(c *ctx) (any, error) {
	l, v, err := c.llLang()
	if err != nil {
		return nil, err
	}
	known, err := c.knownSlugs(l.Code)
	if err != nil {
		return nil, err
	}
	out := []M{}
	for _, f := range l.FreqSets {
		slugs := v.ByBand(f.ID)
		if len(slugs) == 0 {
			continue
		}
		have := llHave(slugs, known)
		out = append(out, M{"id": f.ID, "title": f.NameTarget, "name": f.NameEN, "total": len(slugs),
			"known": have, "pct": llPct(have, len(slugs)), "unlocked": true, "hint": ""})
	}
	return out, nil
}

func llCefrLevels(c *ctx) (any, error) {
	l, v, err := c.llLang()
	if err != nil {
		return nil, err
	}
	known, err := c.knownSlugs(l.Code)
	if err != nil {
		return nil, err
	}
	rows := []M{}
	for _, lv := range l.CEFRLevels {
		slugs := v.ByCEFR(lv)
		if len(slugs) == 0 {
			continue
		}
		have := llHave(slugs, known)
		rows = append(rows, M{"id": lv, "title": lv, "total": len(slugs), "known": have,
			"pct": llPct(have, len(slugs)), "unlocked": true})
	}
	return M{"total": len(rows), "levels": rows}, nil
}

type llWordPage struct {
	slugs         []string
	known, worked map[string]bool
	extra         M
}

// llFilterWords — поиск по слагу, непроработанные первыми и раздел быстрой сортировки.
func (c *ctx) llFilterWords(code string, slugs []string) (*llWordPage, error) {
	known, err := c.knownSlugs(code)
	if err != nil {
		return nil, err
	}
	worked, err := c.workedKeys(code, "word")
	if err != nil {
		return nil, err
	}
	if needle := llNeedle(c.q("q")); needle != "" {
		kept := []string{}
		for _, s := range slugs {
			if strings.Contains(llCasefold(s), needle) {
				kept = append(kept, s)
			}
		}
		slugs = kept
	}
	slugs = llNonNil(unworkedFirst(slugs, func(s string) string { return wordKey(s) }, worked))
	extra := M{}
	if mark := c.q("mark"); isView(mark) {
		rows, err := c.langSortRows(code)
		if err != nil {
			return nil, err
		}
		var counts M
		slugs, counts = pickView(slugs, rows, mark)
		extra["marks"], extra["mark"] = counts, mark
	}
	return &llWordPage{slugs, known, worked, extra}, nil
}

func (c *ctx) llItems(v *content.Vocab, p *llWordPage, off, lim int) []M {
	items := []M{}
	for _, s := range page(p.slugs, off, lim) {
		if w := v.Word(s); w != nil {
			items = append(items, c.wordJSON(w, p.known, p.worked))
		}
	}
	return items
}

func llMerge(dst, src M) M {
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func llSetWords(c *ctx) (any, error) {
	offset, err := c.llQInt("offset", 0)
	if err != nil {
		return nil, err
	}
	limit, err := c.llQRange("limit", 24, 1, 120)
	if err != nil {
		return nil, err
	}
	l, v, err := c.llLang()
	if err != nil {
		return nil, err
	}
	id := c.param("set_id")
	slugs := v.ByBand(id)
	if len(slugs) == 0 {
		return nil, herr(404, "unknown set")
	}
	p, err := c.llFilterWords(l.Code, slugs)
	if err != nil {
		return nil, err
	}
	return llMerge(M{"set_id": id, "total": len(p.slugs), "offset": offset,
		"items": c.llItems(v, p, offset, limit), "unlocked": true}, p.extra), nil
}

func llCefrWords(c *ctx) (any, error) {
	pg, err := c.llQInt("page", 0)
	if err != nil {
		return nil, err
	}
	size, err := c.llQRange("page_size", 24, 1, 120)
	if err != nil {
		return nil, err
	}
	l, v, err := c.llLang()
	if err != nil {
		return nil, err
	}
	level := strings.ToUpper(c.param("level"))
	slugs := v.ByCEFR(level)
	if len(slugs) == 0 {
		return nil, herr(404, "unknown level")
	}
	p, err := c.llFilterWords(l.Code, slugs)
	if err != nil {
		return nil, err
	}
	total := len(p.slugs)
	start := min(max(0, pg), total+1) * size
	return llMerge(M{"level": level, "title": level, "total": total, "known": llHave(p.slugs, p.known),
		"page": pg, "pages": (total + size - 1) / size, "words": c.llItems(v, p, start, size),
		"unlocked": true}, p.extra), nil
}

func (c *ctx) llFound(code string, v *content.Vocab, needle string) (any, error) {
	w := findWord(v, needle)
	if w == nil {
		return nil, herr(404, "word not found")
	}
	known, err := c.knownSlugs(code)
	if err != nil {
		return nil, err
	}
	rows, err := c.langSortRows(code)
	if err != nil {
		return nil, err
	}
	out := c.wordJSON(w, known, nil)
	out["mark"] = rows[w.Slug].mark()
	return out, nil
}

func llLookup(c *ctx) (any, error) {
	q := c.q("q")
	if q == "" {
		return nil, herr(422, "invalid q")
	}
	l, v, err := c.llLang()
	if err != nil {
		return nil, err
	}
	return c.llFound(l.Code, v, q)
}

func llWord(c *ctx) (any, error) {
	l, v, err := c.llLang()
	if err != nil {
		return nil, err
	}
	return c.llFound(l.Code, v, c.param("slug"))
}

// llWrite — вход, тело запроса и язык для изменяющих маршрутов.
func (c *ctx) llWrite() (*llBody, *content.Language, *content.Vocab, error) {
	if _, err := c.me(); err != nil {
		return nil, nil, nil, err
	}
	b, err := c.llBody()
	if err != nil {
		return nil, nil, nil, err
	}
	l, v, err := c.llLang()
	return b, l, v, err
}

func llMark(c *ctx) (any, error) {
	if _, err := c.me(); err != nil {
		return nil, err
	}
	b, err := c.llBody()
	if err != nil {
		return nil, err
	}
	raw := b.str("slug", "", true)
	mark := b.str("mark", "", false)
	if mark != "" && mark != "known" && mark != "unknown" {
		b.bad("mark")
	}
	if b.err != nil {
		return nil, b.err
	}
	l, _, err := c.llLang()
	if err != nil {
		return nil, err
	}
	slug := strings.TrimSpace(raw)
	if slug == "" {
		return nil, herr(400, "empty slug")
	}
	p, err := c.loadProgress(l.Code)
	if err != nil {
		return nil, err
	}
	want := mark == "known"
	if p.isKnown(slug) != want {
		if err := p.setKnown(slug, want); err != nil {
			return nil, err
		}
	}
	if !want {
		if err := c.setLangMark(l.Code, slug, mark); err != nil {
			return nil, err
		}
	}
	return M{"ok": true, "slug": slug, "mark": mark, "known": want}, nil
}

func llKnown(c *ctx) (any, error) {
	b, l, _, lerr := c.llWrite()
	if b == nil {
		return nil, lerr
	}
	raw := b.str("slug", "", true)
	known := b.bool("known", true)
	if b.err != nil {
		return nil, b.err
	}
	if lerr != nil {
		return nil, lerr
	}
	slug := strings.TrimSpace(raw)
	if slug == "" {
		return nil, herr(400, "empty slug")
	}
	p, err := c.loadProgress(l.Code)
	if err != nil {
		return nil, err
	}
	if err := p.setKnown(slug, known); err != nil {
		return nil, err
	}
	return M{"ok": true, "known": p.isKnown(slug), "wh_state": str(obj(p.words()[slug])["wh_state"]), "xp": p.totalXP()}, nil
}

func llWordOfDay(c *ctx) (any, error) {
	_, v, err := c.llLang()
	if err != nil {
		return nil, err
	}
	slugs := []string{}
	for _, s := range v.Slugs {
		if s != "" {
			slugs = append(slugs, s)
		}
	}
	empty := M{"id": 0, "word": "", "translation": "", "example": "", "rank": 0, "pos": ""}
	if len(slugs) == 0 {
		return empty, nil
	}
	w := v.Word(slugs[ordinal(today())%len(slugs)])
	if w == nil {
		return empty, nil
	}
	full := c.wordJSON(w, nil, nil)
	return M{"id": full["id"], "word": full["word"], "translation": full["translation"],
		"example": full["example"], "rank": full["rank"], "pos": full["pos"]}, nil
}

func llKnownOf(p *progress) map[string]bool {
	known := map[string]bool{}
	for s, item := range p.words() {
		if truthy(obj(item)["known"]) {
			known[s] = true
		}
	}
	return known
}

func (c *ctx) llWarehouseRows(v *content.Vocab, p *progress, slugs []string) []M {
	known := llKnownOf(p)
	out := []M{}
	for _, s := range slugs {
		w := v.Word(s)
		if w == nil {
			continue
		}
		row := c.wordJSON(w, known, nil)
		row["interval"] = p.card(s).Interval
		out = append(out, row)
	}
	return out
}

func llReview(c *ctx) (any, error) {
	limit, err := c.llQRange("limit", 40, 1, 120)
	if err != nil {
		return nil, err
	}
	l, v, err := c.llLang()
	if err != nil {
		return nil, err
	}
	p, err := c.loadProgress(l.Code)
	if err != nil {
		return nil, err
	}
	return c.llWarehouseRows(v, p, p.dueCards(v.Slugs, limit)), nil
}

func llReviewGrade(c *ctx) (any, error) {
	b, l, _, lerr := c.llWrite()
	if b == nil {
		return nil, lerr
	}
	raw := b.str("slug", "", true)
	q := b.int("quality", 0, false)
	if b.err != nil {
		return nil, b.err
	}
	if lerr != nil {
		return nil, lerr
	}
	slug := strings.TrimSpace(raw)
	if slug == "" {
		return nil, herr(400, "empty slug")
	}
	if q < 0 || q > 5 {
		return nil, herr(422, "Quality must be 0-5")
	}
	p, err := c.loadProgress(l.Code)
	if err != nil {
		return nil, err
	}
	next := p.card(slug).next(q)
	if err := p.updateCard(slug, next); err != nil {
		return nil, err
	}
	if err := p.recordAttempt(slug, q >= 3, "review", q); err != nil {
		return nil, err
	}
	return M{"ease": next.Ease, "interval": next.Interval, "reps": next.Reps, "due": next.Due, "preview_days": next.Interval}, nil
}

func llWarehouse(c *ctx) (any, error) {
	limit, err := c.llQRange("limit", 40, 1, 120)
	if err != nil {
		return nil, err
	}
	l, v, err := c.llLang()
	if err != nil {
		return nil, err
	}
	p, err := c.loadProgress(l.Code)
	if err != nil {
		return nil, err
	}
	needle := llNeedle(c.q("q"))
	if needle == "" {
		return c.llWarehouseRows(v, p, p.dueCards(v.Slugs, limit)), nil
	}
	picked := []string{}
	for _, w := range v.Words {
		hay := w.Slug
		if w.Lemma != "" {
			hay += " " + w.Lemma
		}
		if strings.Contains(llCasefold(hay), needle) {
			picked = append(picked, w.Slug)
			if len(picked) >= limit {
				break
			}
		}
	}
	return c.llWarehouseRows(v, p, picked), nil
}

func llCefrStars(level string) int {
	lv := strings.ToUpper(level)
	switch {
	case strings.HasPrefix(lv, "C"):
		return 3
	case strings.HasPrefix(lv, "B"):
		return 2
	}
	return 1
}

func llWarehouseCards(c *ctx) (any, error) {
	if _, err := c.me(); err != nil {
		return nil, err
	}
	diff, err := c.llQInt("diff", 0)
	if err != nil {
		return nil, err
	}
	l, v, err := c.llLang()
	if err != nil {
		return nil, err
	}
	p, err := c.loadProgress(l.Code)
	if err != nil {
		return nil, err
	}
	want := c.qs("state", "shelf")
	switch want {
	case "shelf", "away", "done", "today":
	default:
		want = "shelf"
	}
	needle := llNeedle(c.q("q"))
	counts := map[string]int{"shelf": 0, "away": 0, "done": 0, "today": 0}
	known := llKnownOf(p)
	cards := []M{}
	for slug, raw := range p.words() {
		item := obj(raw)
		if !truthy(item["known"]) {
			continue
		}
		st := orS(item["wh_state"], "shelf")
		if st != "shelf" && st != "away" && st != "done" {
			st = "shelf"
		}
		filled := integer(item["q_filled"])
		counts[st]++
		active := st != "done" && filled > 0
		if active {
			counts["today"]++
		}
		if want == "today" && !active || want != "today" && st != want {
			continue
		}
		w := v.Word(slug)
		if w == nil {
			continue
		}
		stars := llCefrStars(w.CEFR)
		if diff >= 1 && diff <= 3 && stars != diff {
			continue
		}
		if needle != "" {
			hay := slug + " " + w.Lemma + " " + strings.Join(w.Tr["ru"], " ")
			if !strings.Contains(llCasefold(hay), needle) {
				continue
			}
		}
		row := c.wordJSON(w, known, nil)
		llMerge(row, M{"lang": l.Code, "wh_state": st, "q_filled": filled, "q_goal": orInt(item["q_goal"], 20),
			"wh_stars": integer(item["wh_stars"]), "diff": stars, "difficulty_n": stars, "n_sents": len(w.Ex)})
		cards = append(cards, row)
	}
	sort.Slice(cards, func(i, j int) bool {
		ri, rj := orInt(cards[i]["rank"], 1e9), orInt(cards[j]["rank"], 1e9)
		if ri != rj {
			return ri < rj
		}
		wi, wj := str(cards[i]["word"]), str(cards[j]["word"])
		if wi != wj {
			return wi < wj
		}
		return str(cards[i]["slug"]) < str(cards[j]["slug"])
	})
	return M{"cards": cards, "counts": counts}, nil
}

func llWarehouseMove(c *ctx) (any, error) {
	b, l, _, lerr := c.llWrite()
	if b == nil {
		return nil, lerr
	}
	raw := b.str("slug", "", true)
	state := strings.TrimSpace(b.str("state", "", true))
	if b.err != nil {
		return nil, b.err
	}
	if lerr != nil {
		return nil, lerr
	}
	slug := strings.TrimSpace(raw)
	if slug == "" {
		return nil, herr(400, "empty slug")
	}
	switch state {
	case "shelf", "away", "set", "done":
	default:
		return nil, herr(400, "bad state")
	}
	p, err := c.loadProgress(l.Code)
	if err != nil {
		return nil, err
	}
	placed, err := p.moveWarehouse(slug, state)
	if err != nil {
		return nil, err
	}
	return M{"ok": true, "state": placed, "known": p.isKnown(slug)}, nil
}

func llWarehouseAttempt(c *ctx) (any, error) {
	b, l, _, lerr := c.llWrite()
	if b == nil {
		return nil, lerr
	}
	raw := b.str("slug", "", true)
	score := b.int("score", 0, false)
	goal := 0
	if g := b.optInt("goal"); g != nil {
		goal = *g
	}
	if b.err != nil {
		return nil, b.err
	}
	if lerr != nil {
		return nil, lerr
	}
	slug := strings.TrimSpace(raw)
	if slug == "" {
		return nil, herr(400, "empty slug")
	}
	p, err := c.loadProgress(l.Code)
	if err != nil {
		return nil, err
	}
	if _, err := c.log(store.StudyEvent{Section: "warehouse", Lang: l.Code, Ref: slug, Score: store.Int(score), OK: store.Bool(score >= 80)}); err != nil {
		return nil, err
	}
	return p.recordQuality(slug, score, goal)
}

func llProgress(c *ctx) (any, error) {
	l, _, err := c.llLang()
	if err != nil {
		return nil, err
	}
	p, err := c.loadProgress(l.Code)
	if err != nil {
		return nil, err
	}
	return p.toJSON(), nil
}

func llFreqFor(l *content.Language, level string) *content.FreqSet {
	tail := strings.ToLower(level)
	for i := range l.FreqSets {
		if strings.HasSuffix(strings.ToLower(l.FreqSets[i].ID), tail) {
			return &l.FreqSets[i]
		}
	}
	return nil
}

func llStudySlugs(l *content.Language, v *content.Vocab) []string {
	f := llFreqFor(l, "a1")
	if f == nil {
		return []string{}
	}
	return page(v.ByBand(f.ID), 0, min(f.Size, 50))
}

func llOverview(c *ctx) (any, error) {
	l, v, err := c.llLang()
	if err != nil {
		return nil, err
	}
	p, err := c.loadProgress(l.Code)
	if err != nil {
		return nil, err
	}
	learned := func(s string) bool { return p.isKnown(s) || p.isLearned(s) }
	unknown := 0
	for _, s := range llStudySlugs(l, v) {
		if !learned(s) {
			unknown++
		}
	}
	st := p.settings()
	streak := p.streak()
	seen := map[string]int{}
	count := func(s string) {
		if w := v.Word(s); w != nil && learned(s) {
			seen[w.Band]++
		}
	}
	for s := range p.cards() {
		count(s)
	}
	for s := range p.words() {
		if _, ok := p.cards()[s]; !ok {
			count(s)
		}
	}
	sectors := []M{}
	for _, lv := range []string{"A1", "A2", "B1", "B2", "C1", "C2"} {
		f := llFreqFor(l, lv)
		if f == nil {
			continue
		}
		total := f.Size
		if have := len(v.ByBand(f.ID)); have > 0 {
			total = min(have, f.Size)
		}
		sectors = append(sectors, M{"level": lv, "id": f.ID, "code": f.ShortCode, "size": f.Size, "total": total, "known": seen[f.ID]})
	}
	return M{
		"due":           len(p.dueCards(llKeys(p.cards()), 200)),
		"new_available": min(getI(st, "new_per_day", 20), unknown),
		"streak":        streak,
		"best_streak":   max(streak, integer(p.xp()["best_streak"])),
		"session_len":   getI(st, "session_len", 10),
		"sectors":       sectors,
	}, nil
}

func llCoerce(value, def any) any {
	switch d := def.(type) {
	case bool:
		return truthy(value)
	case int:
		switch x := value.(type) {
		case float64, bool:
			return max(0, integer(x))
		case string:
			if n, err := strconv.Atoi(strings.TrimSpace(x)); err == nil {
				return max(0, n)
			}
		}
		return d
	}
	switch x := value.(type) {
	case string:
		return x
	case nil:
		return "None"
	case bool:
		if x {
			return "True"
		}
		return "False"
	case float64:
		return str(x)
	}
	return toJSON(value)
}

func llSettings(c *ctx) (any, error) {
	b, l, _, lerr := c.llWrite()
	if b == nil {
		return nil, lerr
	}
	in, ok := b.m["settings"].(M)
	if !ok {
		return nil, herr(422, "invalid settings")
	}
	if lerr != nil {
		return nil, lerr
	}
	p, err := c.loadProgress(l.Code)
	if err != nil {
		return nil, err
	}
	st := p.settings()
	for k, val := range in {
		if def, ok := langDefaults[k]; ok {
			st[k] = llCoerce(val, def)
		}
	}
	if err := p.save(); err != nil {
		return nil, err
	}
	return M{"settings": st}, nil
}
