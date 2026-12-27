package api

import (
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/store"
)

func init() {
	on("GET", "/api/english/verbs", epVerbsList)
	on("GET", "/api/english/verbs/scores", epVerbScores)
	on("GET", "/api/english/verbs/marks", epVerbMarksList)
	on("POST", "/api/english/verbs/mark", epVerbMarkSet)
	on("POST", "/api/english/verbs/score", epVerbScore)
	on("POST", "/api/english/verbs/progress", epVerbProgress)
	on("GET", "/api/english/verbs/{lemma}/conjugation", epVerbConjugation)
	on("GET", "/api/english/verbs/{lemma}", epVerbDetail)
	on("GET", "/api/english/phrasal-verbs", epPhrasalList)
	on("GET", "/api/english/phrasal-verbs/search", epPhrasalSearch)
	on("GET", "/api/english/phrasal-verbs/known", epPhrasalKnownList)
	on("POST", "/api/english/phrasal-verbs/known", epPhrasalKnownSet)
	on("POST", "/api/english/phrasal-verbs/reps", epPhrasalRep)
	on("POST", "/api/english/phrasal-verbs/rep-target", epPhrasalTargetSet)
	on("GET", "/api/english/phrasal-verbs/{verb}", epPhrasalByVerb)
}

// epVerbMarks — отметки «known»/«unknown» по глаголам.
func (c *ctx) epVerbMarks() (map[string]string, error) {
	rows, err := c.rows(`SELECT lemma, mark FROM verb_marks WHERE pilot_id=? AND mark IN ('known','unknown')`, c.pid())
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(rows))
	for _, r := range rows {
		out[str(r["lemma"])] = str(r["mark"])
	}
	return out, nil
}

// epPhrasalKnown — фразовые глаголы с отметкой «Знаю».
func (c *ctx) epPhrasalKnown() (map[string]bool, error) {
	ids, err := c.strs(`SELECT entry_id FROM phrasal_known WHERE pilot_id=?`, c.pid())
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}

func (c *ctx) epPhrasalIDs() ([]string, error) {
	m, err := c.epPhrasalKnown()
	return epSorted(m), err
}

func epVerbsList(c *ctx) (any, error) {
	limit, err := c.epQInt("limit", 80)
	if err != nil {
		return nil, err
	}
	view, kind := c.q("view"), c.q("kind")
	if view != "" && !isView(view) {
		return nil, herr(422, "invalid view")
	}
	if kind != "" && kind != "irregular" && kind != "regular" {
		return nil, herr(422, "invalid kind")
	}
	status, err := c.epQStr("status", 16)
	if err != nil {
		return nil, err
	}
	level, err := c.epQStr("level", 4)
	if err != nil {
		return nil, err
	}
	offset, err := c.epQInt("offset", 0)
	if err != nil {
		return nil, err
	}
	if offset < 0 {
		return nil, herr(422, "invalid offset")
	}
	limit = clamp(limit, 1, 200)
	q := c.q("q")
	if view != "" {
		d, err := c.epDeck()
		if err != nil {
			return nil, err
		}
		return d.view(offset, limit, view, kind, status, strings.ToUpper(level), q), nil
	}
	worked, err := c.workedKeys("en", "verb")
	if err != nil {
		return nil, err
	}
	marks, err := c.epVerbMarks()
	if err != nil {
		return nil, err
	}
	rows := unworkedFirst(epSearchVerbs(q, limit), func(v *epVerb) string { return verbKey(v.Lemma) }, worked)
	items := make([]M, 0, len(rows))
	for _, v := range rows {
		row := v.summary()
		row["worked"] = worked[verbKey(v.Lemma)]
		row["mark"] = marks[epLower(v.Lemma)]
		items = append(items, row)
	}
	return M{"total": len(epAllVerbs()), "items": items, "marks": marks}, nil
}

func epVerbScores(c *ctx) (any, error) {
	rows, err := c.rows(`SELECT score_key, best_score FROM verb_scores WHERE pilot_id=?`, c.pid())
	if err != nil {
		return nil, err
	}
	out := M{}
	for _, r := range rows {
		out[str(r["score_key"])] = integer(r["best_score"])
	}
	return M{"scores": out}, nil
}

func epVerbMarksList(c *ctx) (any, error) {
	marks, err := c.epVerbMarks()
	if err != nil {
		return nil, err
	}
	return M{"marks": marks}, nil
}

// epPlaceVerb — place_verb эталона.
func (c *ctx) epPlaceVerb(lemma, mark string) error {
	r, err := c.row(`SELECT mark, returned_at FROM verb_marks WHERE pilot_id=? AND lemma=?`, c.pid(), lemma)
	if err != nil {
		return err
	}
	if r == nil && mark == "" {
		return nil
	}
	s := sortRow{Mark: str(r["mark"]), ReturnedAt: epID(r["returned_at"])}.place(mark)
	return c.exec(`INSERT INTO verb_marks(pilot_id, lemma, mark, returned_at, updated_at) VALUES(?,?,?,?,?)
		ON CONFLICT(pilot_id, lemma) DO UPDATE SET mark=excluded.mark, returned_at=excluded.returned_at, updated_at=excluded.updated_at`,
		c.pid(), lemma, s.Mark, s.ReturnedAt, nowStamp())
}

func epVerbMarkSet(c *ctx) (any, error) {
	b, err := c.epBody()
	if err != nil {
		return nil, err
	}
	lemma, mark := b.s("lemma", "", true, 1, 64), b.s("mark", "", false, 0, 0)
	if b.err != nil {
		return nil, b.err
	}
	mark, lemma = epLower(mark), epLower(lemma)
	if mark != "" && mark != "known" && mark != "unknown" {
		return nil, herr(422, "mark must be '', 'known', or 'unknown'")
	}
	if lemma == "" {
		return nil, herr(422, "lemma required")
	}
	if err := c.epPlaceVerb(lemma, mark); err != nil {
		return nil, err
	}
	if c.pid() != 0 && epFindVerb(lemma) != nil {
		d, err := c.epDeck()
		if err != nil {
			return nil, err
		}
		if err := d.put(lemma, epSortVerb(d.rec(lemma), mark)); err != nil {
			return nil, err
		}
	}
	marks, err := c.epVerbMarks()
	if err != nil {
		return nil, err
	}
	return M{"lemma": lemma, "mark": mark, "marks": marks}, nil
}

func (c *ctx) epSaveScore(lemma, tense string, score int) (M, error) {
	lemma, tense = epLower(lemma), epLower(tense)
	if lemma == "" || tense == "" {
		return nil, herr(400, "lemma and tense required")
	}
	key := lemma + ":" + tense
	sc := clamp(score, 0, 100)
	if err := c.exec(`INSERT INTO verb_scores(pilot_id, score_key, best_score, updated_at) VALUES(?,?,?,?)
		ON CONFLICT(pilot_id, score_key) DO UPDATE SET best_score=MAX(best_score, excluded.best_score), updated_at=excluded.updated_at`,
		c.pid(), key, sc, nowStamp()); err != nil {
		return nil, err
	}
	best, err := c.count(`SELECT best_score FROM verb_scores WHERE pilot_id=? AND score_key=?`, c.pid(), key)
	if err != nil {
		return nil, err
	}
	passed := sc >= 80
	if err := c.epLog("verbs", "v:"+key, store.Int(sc), passed); err != nil {
		return nil, err
	}
	if passed && c.pid() != 0 {
		if _, err := c.markWorked("en", "verb", verbKey(lemma), 1, 1, 0); err != nil {
			return nil, err
		}
	}
	return M{"score_key": key, "best_score": best, "passed": passed}, nil
}

func epVerbScore(c *ctx) (any, error) {
	b, err := c.epBody()
	if err != nil {
		return nil, err
	}
	lemma, tense, score := b.s("lemma", "", true, 0, 0), b.s("tense", "", true, 0, 0), b.i("score", 0, true, 0, 100)
	if b.err != nil {
		return nil, b.err
	}
	out, err := c.epSaveScore(lemma, tense, score)
	if err != nil {
		return nil, err
	}
	return out, nil
}

func epVerbProgress(c *ctx) (any, error) {
	b, err := c.epBody()
	if err != nil {
		return nil, err
	}
	raw := b.s("lemma", "", true, 1, 64)
	step, score, mark := b.optI("step", 0, 11), b.optI("score", 0, 100), b.optS("mark", 0)
	if mark != nil && *mark != "" && *mark != "known" && *mark != "review" {
		b.bad("mark")
	}
	if b.err != nil {
		return nil, b.err
	}
	if (score == nil) == (mark == nil) || step == nil && score == nil {
		return nil, herr(422, "score or mark")
	}
	v := epFindVerb(raw)
	if v == nil {
		return nil, herr(404, "verb not found")
	}
	lemma := strings.ToLower(v.Lemma)
	out := M{}
	if score != nil && step != nil {
		if out, err = c.epSaveScore(lemma, epTenses[*step][0], *score); err != nil {
			return nil, err
		}
	}
	d, err := c.epDeck()
	if err != nil {
		return nil, err
	}
	if c.pid() != 0 {
		rec := d.rec(lemma)
		now := time.Now().UnixMilli()
		switch {
		case score == nil:
			rec = epSetManual(rec, *step, *mark, now)
		case step == nil:
			rec = epRecordWord(rec, *score, now)
		default:
			rec = epSetManual(epRecordExample(rec, *step, *score, now), *step, "", now)
		}
		if err := d.put(lemma, rec); err != nil {
			return nil, err
		}
		if score != nil && step == nil {
			if err := c.epLog("verbs", "v:"+lemma, store.Int(*score), *score >= 80); err != nil {
				return nil, err
			}
		}
	}
	out["item"] = d.item(v)
	return out, nil
}

func epVerbConjugation(c *ctx) (any, error) {
	lemma := epLower(c.param("lemma"))
	if lemma == "" {
		return nil, herr(400, "lemma required")
	}
	return epConjugation(lemma), nil
}

func epVerbDetail(c *ctx) (any, error) {
	v := epFindVerb(c.param("lemma"))
	if v == nil {
		return nil, herr(404, "verb")
	}
	tables := map[string]map[string]map[string]string{}
	for _, m := range epModes {
		tables[m] = epConjTable(v.Lemma, m, v.V2, v.V3)
	}
	tenses := epVerbTenses(v)
	for _, t := range tenses {
		forms := M{}
		for _, m := range epModes {
			forms[m] = epConjUnique(tables[m][str(t["key"])])
		}
		t["forms"] = forms
	}
	d, err := c.epDeck()
	if err != nil {
		return nil, err
	}
	return M{"verb": v.summary(), "tenses": tenses, "item": d.item(v)}, nil
}

// --- колода глаголов (verb_deck и часть lesson_path) ---

const (
	epNotStarted  = "not_started"
	epInProgress  = "in_progress"
	epMastered    = "mastered"
	epNeedsReview = "needs_review"
)

type epDeck struct {
	c        *ctx
	places   map[string]sortRow
	progress M
	worked   map[string]bool
	now      float64
}

func (c *ctx) epDeck() (*epDeck, error) {
	d := &epDeck{c: c, places: map[string]sortRow{}, progress: M{}, now: float64(time.Now().UnixMilli())}
	rows, err := c.rows(`SELECT lemma, mark, returned_at FROM verb_marks WHERE pilot_id=?`, c.pid())
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		d.places[str(r["lemma"])] = sortRow{Mark: str(r["mark"]), ReturnedAt: epID(r["returned_at"])}
	}
	if c.pid() != 0 {
		r, err := c.row(`SELECT progress FROM path_progress WHERE pilot_id=?`, c.pid())
		if err != nil {
			return nil, err
		}
		d.progress = parseObj(str(r["progress"]))
	}
	d.worked, err = c.workedKeys("en", "verb")
	return d, err
}

func (d *epDeck) rec(lemma string) M {
	m, _ := d.progress["v:"+lemma].(M)
	return m
}

func (d *epDeck) put(lemma string, rec M) error {
	d.progress["v:"+lemma] = rec
	return d.c.exec(`INSERT INTO path_progress(pilot_id, progress, marks, updated_at) VALUES(?,?,'{}',?)
		ON CONFLICT(pilot_id) DO UPDATE SET progress=excluded.progress, updated_at=excluded.updated_at`,
		d.c.pid(), toJSON(d.progress), nowStamp())
}

func epNum(v any) float64 {
	switch x := v.(type) {
	case float64:
		if math.Abs(x) < 1e15 {
			return x
		}
	case int:
		return float64(x)
	case int64:
		return float64(x)
	}
	return 0
}

func epInfo(status string, pct float64, done, total int) M {
	return M{"status": status, "pct": pct, "done": done, "total": total}
}

func epStepStatus(rec M, i int, now float64) M {
	p, ok := obj(rec["examples"])[itoa(i)].(M)
	if !ok {
		return epInfo(epNotStarted, 0, 0, 1)
	}
	best, last := epNum(p["best"]), epNum(p["last"])
	switch p["manual"] {
	case "known":
		return epInfo(epMastered, 100, 1, 1)
	case "review":
		return epInfo(epNeedsReview, best, 0, 1)
	}
	if epNum(p["attempts"]) == 0 {
		return epInfo(epNotStarted, 0, 0, 1)
	}
	if best >= 80 {
		if last < 80 && now-epNum(p["at"]) > 7*86_400_000 {
			return epInfo(epNeedsReview, best, 0, 1)
		}
		return epInfo(epMastered, 100, 1, 1)
	}
	return epInfo(epNeedsReview, best, 0, 1)
}

func epAggregate(kids []M) M {
	total := len(kids)
	if total == 0 {
		return epInfo(epNotStarted, 0, 0, 0)
	}
	done, sum, review, started := 0, 0.0, false, false
	for _, k := range kids {
		switch k["status"] {
		case epMastered:
			done++
			sum += 100
			started = true
			continue
		case epNeedsReview:
			review, started = true, true
		case epInProgress:
			started = true
		}
		sum += num(k["pct"])
	}
	pct := float64(int(sum/float64(total) + 0.5))
	status := epNotStarted
	switch {
	case review:
		status = epNeedsReview
	case done == total:
		status, pct = epMastered, 100
	case started:
		status = epInProgress
	}
	return epInfo(status, pct, done, total)
}

func epVerbStatus(rec M, known bool, mark string, now float64) M {
	if w, ok := rec["wordBest"]; ok {
		if best := epNum(w); best >= 80 {
			return epInfo(epMastered, 100, 1, 1)
		} else {
			return epInfo(epNeedsReview, best, 0, 1)
		}
	}
	slots, any := 12, false
	for k, v := range obj(rec["examples"]) {
		if _, ok := v.(M); !ok {
			continue
		}
		any = true
		if epDigits(k) {
			if n, err := strconv.Atoi(k); err == nil && n < 1000 {
				slots = max(slots, n+1)
			}
		}
	}
	if any {
		kids := make([]M, slots)
		for i := range kids {
			kids[i] = epStepStatus(rec, i, now)
		}
		if agg := epAggregate(kids); agg["status"] != epNotStarted {
			return agg
		}
	}
	switch {
	case truthy(rec["known"]):
		return epInfo(epMastered, 100, slots, slots)
	case truthy(rec["sortUnknown"]) || mark == "unknown":
		return epInfo(epNeedsReview, 0, 0, slots)
	case mark == "known" || known:
		return epInfo(epInProgress, 50, 0, slots)
	}
	return epInfo(epNotStarted, 0, 0, slots)
}

func epRecCopy(rec M) M {
	out := clone(rec)
	if _, ok := out["examples"]; !ok {
		out["examples"] = M{}
	}
	return out
}

func epRecordExample(rec M, i, score int, now int64) M {
	out := clone(rec)
	ex := clone(obj(rec["examples"]))
	old := obj(ex[itoa(i)])
	ex[itoa(i)] = M{"best": max(epNum(old["best"]), float64(score)), "last": score, "attempts": int(epNum(old["attempts"])) + 1, "at": now}
	out["examples"], out["at"] = ex, now
	return out
}

func epRecordWord(rec M, score int, now int64) M {
	out := epRecCopy(rec)
	out["wordBest"], out["at"] = max(epNum(out["wordBest"]), float64(score)), now
	return out
}

func epSetManual(rec M, i int, mark string, now int64) M {
	out := clone(rec)
	ex := clone(obj(rec["examples"]))
	row := M{"best": 0, "last": 0, "attempts": 0}
	for k, v := range obj(ex[itoa(i)]) {
		row[k] = v
	}
	row["at"] = now
	delete(row, "manual")
	if mark != "" {
		row["manual"] = mark
	}
	ex[itoa(i)] = row
	out["examples"], out["at"] = ex, now
	return out
}

func epSortVerb(rec M, mark string) M {
	now := time.Now().UnixMilli()
	out := epRecCopy(rec)
	out["known"], out["at"], out["sortUnknown"] = mark == "known", now, mark == "unknown"
	if mark == "known" {
		return out
	}
	for i := range 12 {
		_, manual := obj(obj(out["examples"])[itoa(i)])["manual"]
		if mark != "" {
			out = epSetManual(out, i, "review", now)
		} else if manual {
			out = epSetManual(out, i, "", now)
		}
	}
	return out
}

func epDeckIrregular(lemma, v2, v3 string) bool {
	lemma = epLower(lemma)
	ok := map[string]bool{lemma + "ed": true}
	if strings.HasSuffix(lemma, "e") {
		ok[lemma+"d"] = true
	}
	if strings.HasSuffix(lemma, "y") {
		ok[epDrop(lemma, 1)+"ied"] = true
	}
	if rlen(lemma) > 2 {
		ok[lemma+string(epLast(lemma, 1))+"ed"] = true
	}
	if strings.HasSuffix(lemma, "c") {
		ok[lemma+"ked"] = true
	}
	for _, v := range []string{v2, v3} {
		for _, p := range strings.Split(v, "/") {
			if p = epLower(p); p != "" && !ok[p] {
				return true
			}
		}
	}
	return false
}

func (d *epDeck) info(v *epVerb) M {
	l := epLower(v.Lemma)
	return epVerbStatus(d.rec(l), d.worked[verbKey(l)], d.places[l].mark(), d.now)
}

func (d *epDeck) brief(v *epVerb, info M) M {
	l := epLower(v.Lemma)
	p := d.places[l]
	return M{"lemma": l, "ipa": v.IPA, "ru": v.Ru, "level": v.CEFR, "v2": v.V2, "v3": v.V3,
		"irregular": epDeckIrregular(l, v.V2, v.V3), "rank": v.Rank,
		"mark": p.mark(), "returned": p.ReturnedAt != 0, "info": info}
}

func (d *epDeck) item(v *epVerb) M {
	rec := d.rec(epLower(v.Lemma))
	out := d.brief(v, d.info(v))
	steps := make([]M, 12)
	for i := range steps {
		steps[i] = epStepStatus(rec, i, d.now)
	}
	out["wordBest"], out["steps"] = epNum(rec["wordBest"]), steps
	return out
}

func epVerbMatch(v *epVerb, q string) int {
	in := strings.Contains(strings.ToLower(v.Ru), q)
	for _, s := range []string{epLower(v.Lemma), v.V2, v.V3} {
		for _, f := range strings.Split(s, "/") {
			f = epLower(f)
			if strings.HasPrefix(f, q) {
				return 0
			}
			in = in || strings.Contains(f, q)
		}
	}
	if in {
		return 1
	}
	return 2
}

func (d *epDeck) view(offset, limit int, view, kind, status, level, q string) M {
	q = epLower(q)
	counts := map[string]int{"main": 0, "known": 0, "unknown": 0}
	kinds := map[string]int{"irregular": 0, "regular": 0}
	type pick struct {
		v    *epVerb
		info M
		hit  int
		back int64
	}
	deck := epVerbs().deck
	infos := make([]M, 0, len(deck))
	var picked []pick
	for _, v := range deck {
		l := epLower(v.Lemma)
		st := d.info(v)
		infos = append(infos, st)
		p := d.places[l]
		place := orS(p.mark(), "main")
		form := "regular"
		if epDeckIrregular(l, v.V2, v.V3) {
			form = "irregular"
		}
		counts[place]++
		kinds[form]++
		if place != view || kind != "" && kind != form || status != "" && status != st["status"] ||
			!strings.HasPrefix(strings.ToUpper(v.CEFR), level) {
			continue
		}
		hit := 0
		if q != "" {
			hit = epVerbMatch(v, q)
		}
		if hit < 2 {
			back := int64(0)
			if view == "main" {
				back = p.ReturnedAt
			}
			picked = append(picked, pick{v, st, hit, back})
		}
	}
	sort.SliceStable(picked, func(i, j int) bool {
		a, b := picked[i], picked[j]
		if a.hit != b.hit {
			return a.hit < b.hit
		}
		return a.back < b.back
	})
	items := []M{}
	for _, p := range page(picked, offset, limit) {
		items = append(items, d.brief(p.v, p.info))
	}
	return M{"counts": counts, "kinds": kinds, "info": epAggregate(infos), "total": len(picked), "offset": offset, "items": items}
}

// --- фразовые глаголы ---

func epPhrasalOf(verb string) []M {
	out := []M{}
	for _, v := range epPhrasalVerbs() {
		if str(v["verb"]) == verb {
			out = append(out, v)
		}
	}
	return out
}

func (c *ctx) epPhrasalTarget() (int, error) {
	n, err := c.count(`SELECT target FROM phrasal_rep_target WHERE pilot_id=?`, c.pid())
	if !epRepTarget(n) {
		n = 5
	}
	return n, err
}

func epPhrasalList(c *ctx) (any, error) {
	rows := epPhrasalVerbs()
	if verb := c.q("verb"); verb != "" {
		rows = epPhrasalOf(epLower(verb))
	}
	ids, err := c.epPhrasalIDs()
	if err != nil {
		return nil, err
	}
	rs, err := c.rows(`SELECT entry_id, count FROM phrasal_reps WHERE pilot_id=?`, c.pid())
	if err != nil {
		return nil, err
	}
	reps := M{}
	for _, r := range rs {
		reps[str(r["entry_id"])] = integer(r["count"])
	}
	target, err := c.epPhrasalTarget()
	if err != nil {
		return nil, err
	}
	return M{"version": 1, "verbs": rows, "known_ids": ids, "reps": reps, "rep_target": target}, nil
}

func epPhrasalSearch(c *ctx) (any, error) {
	if !c.epQHas("q") {
		return nil, herr(422, "q required")
	}
	ql := epLower(c.q("q"))
	out := []M{}
	if ql == "" {
		return M{"results": out}, nil
	}
	has := func(s string) bool { return strings.Contains(strings.ToLower(s), ql) }
	for _, v := range epPhrasalVerbs() {
		for _, e := range arr(v["entries"]) {
			en := obj(e)
			hit := has(str(en["phrase"])) || has(str(en["meaning_ru"]))
			for _, p := range strList(en["particles"]) {
				hit = hit || has(p)
			}
			if !hit {
				var a, b []string
				for _, x := range arr(en["examples"]) {
					a = append(a, str(obj(x)["en"]))
					b = append(b, str(obj(x)["ru"]))
				}
				hit = has(strings.Join(a, " ")) || has(strings.Join(b, " "))
			}
			if hit {
				out = append(out, en)
			}
		}
	}
	return M{"results": out}, nil
}

func epPhrasalKnownList(c *ctx) (any, error) {
	ids, err := c.epPhrasalIDs()
	if err != nil {
		return nil, err
	}
	return M{"known_ids": ids}, nil
}

func epPhrasalKnownSet(c *ctx) (any, error) {
	b, err := c.epBody()
	if err != nil {
		return nil, err
	}
	id, known := strings.TrimSpace(b.s("entry_id", "", true, 1, 128)), b.flag("known", false, true)
	if b.err != nil {
		return nil, b.err
	}
	if known {
		err = c.exec(`INSERT OR IGNORE INTO phrasal_known(pilot_id, entry_id, updated_at) VALUES(?,?,?)`, c.pid(), id, nowStamp())
	} else {
		err = c.exec(`DELETE FROM phrasal_known WHERE pilot_id=? AND entry_id=?`, c.pid(), id)
	}
	if err != nil {
		return nil, err
	}
	ids, err := c.epPhrasalIDs()
	if err != nil {
		return nil, err
	}
	return M{"entry_id": id, "known": known, "known_ids": ids}, nil
}

func epPhrasalRep(c *ctx) (any, error) {
	b, err := c.epBody()
	if err != nil {
		return nil, err
	}
	id, score := strings.TrimSpace(b.s("entry_id", "", true, 1, 128)), b.i("score", 0, true, 0, 100)
	if b.err != nil {
		return nil, b.err
	}
	inc := score > 80
	if err := c.epLog("phrasal", "pv:"+id, store.Int(score), inc); err != nil {
		return nil, err
	}
	if inc {
		if err := c.exec(`INSERT INTO phrasal_reps(pilot_id, entry_id, count, updated_at) VALUES(?,?,1,?)
			ON CONFLICT(pilot_id, entry_id) DO UPDATE SET count=count+1, updated_at=excluded.updated_at`, c.pid(), id, nowStamp()); err != nil {
			return nil, err
		}
	}
	n, err := c.count(`SELECT count FROM phrasal_reps WHERE pilot_id=? AND entry_id=?`, c.pid(), id)
	if err != nil {
		return nil, err
	}
	target, err := c.epPhrasalTarget()
	if err != nil {
		return nil, err
	}
	return M{"entry_id": id, "count": n, "incremented": inc, "target": target, "completed": n >= target}, nil
}

func epPhrasalTargetSet(c *ctx) (any, error) {
	b, err := c.epBody()
	if err != nil {
		return nil, err
	}
	t := b.i("target", 0, true, -epBig, epBig)
	if b.err != nil {
		return nil, b.err
	}
	if !epRepTarget(t) {
		return nil, herr(422, "target must be one of 5, 10, 15, 20")
	}
	if err := c.exec(`INSERT INTO phrasal_rep_target(pilot_id, target, updated_at) VALUES(?,?,?)
		ON CONFLICT(pilot_id) DO UPDATE SET target=excluded.target, updated_at=excluded.updated_at`, c.pid(), t, nowStamp()); err != nil {
		return nil, err
	}
	return M{"target": t}, nil
}

func epPhrasalByVerb(c *ctx) (any, error) {
	return M{"verbs": epPhrasalOf(strings.ToLower(c.param("verb")))}, nil
}
