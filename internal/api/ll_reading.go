package api

import (
	"sort"
	"strconv"
	"strings"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/content"
)

func init() {
	on("GET", llBase+"/reading/queue", llReadingQueue)
	on("GET", llBase+"/reading/sentences/{slug}", llReadingSentences)
	on("POST", llBase+"/reading/record", llReadingRecord)
}

// Слоты качества карточки (stamina/english/quality.py).
type llSlot struct {
	key, group string
	n, need    int
}

var (
	llThresholds = map[string][]int{"A": {80, 80, 85, 90}, "B": {80, 85}, "C": {85, 88, 90}, "D": {80, 85}, "E": {0}}
	llKinds      = map[string][5]int{"word": {4, 10, 3, 2, 1}, "verb": {6, 6, 4, 3, 1}, "sentence": {2, 6, 8, 3, 1}}
)

func llSlots(kind string, nSents int) []llSlot {
	spec, ok := llKinds[kind]
	if !ok {
		spec = llKinds["word"]
	}
	nSents = max(1, nSents)
	out := []llSlot{}
	plain := func(g string, count int) {
		th := llThresholds[g]
		for i := 0; i < count; i++ {
			out = append(out, llSlot{strings.ToLower(g) + strconv.Itoa(i), g, i, th[min(i, len(th)-1)]})
		}
	}
	plain("A", spec[0])
	bMax := min(spec[1], 2*nSents)
	pairs := min(nSents, max(1, bMax/2))
	added := 0
	for si := 0; si < pairs; si++ {
		for part := 0; part < 2 && added < bMax; part++ {
			out = append(out, llSlot{llBKey(si, part), "B", si, llThresholds["B"][part]})
			added++
		}
	}
	plain("C", spec[2])
	plain("D", spec[3])
	plain("E", spec[4])
	return out
}

func llBKey(si, part int) string { return "b" + strconv.Itoa(si) + strconv.Itoa(part) }

func llSentenceDone(done map[string]bool, i int) bool {
	return done[llBKey(i, 0)] && done[llBKey(i, 1)]
}

func llGoal(v any, total int) int {
	g := 20
	switch x := v.(type) {
	case float64, int, int64, bool:
		g = integer(x)
	case string:
		if n, err := strconv.Atoi(strings.TrimSpace(x)); err == nil {
			g = n
		}
	}
	return max(1, min(g, max(1, total)))
}

func llQuality(p *progress, slug string) M {
	rec, _ := obj(p.data["quality"])[slug].(M)
	return rec
}

func llRecSlots(rec M, nSents int) []llSlot {
	return llSlots(getS(rec, "kind", "word"), getI(rec, "n_sents", nSents))
}

type llCounts struct {
	filled, goal int
	done         map[string]bool
}

func llQualityCounts(p *progress, slug string, nSents int) llCounts {
	rec := llQuality(p, slug)
	slots := llSlots(getS(rec, "kind", "word"), orInt(rec["n_sents"], nSents))
	raw := rec["goal"]
	if !truthy(raw) {
		raw = llGet(p.settings(), "quality_goal", 20)
	}
	have := obj(rec["slots"])
	done := map[string]bool{}
	for _, s := range slots {
		if _, ok := have[s.key]; ok {
			done[s.key] = true
		}
	}
	return llCounts{len(done), llGoal(raw, len(slots)), done}
}

func llDailyCap(p *progress) int {
	v, ok := p.settings()["quality_daily_cap"]
	if !ok {
		return 4
	}
	switch x := v.(type) {
	case float64, int, bool:
		return max(0, integer(x))
	case string:
		if n, err := strconv.Atoi(strings.TrimSpace(x)); err == nil {
			return max(0, n)
		}
	}
	return 4
}

func llSlotDay(v any) string {
	xs := arr(v)
	if len(xs) > 1 {
		return str(xs[1])
	}
	return ""
}

func llTodayCount(rec M) int {
	n, day := 0, today()
	for _, v := range obj(rec["slots"]) {
		if llSlotDay(v) == day {
			n++
		}
	}
	return n
}

func llSentences(w *content.Word) [][2]string {
	out := [][2]string{}
	for _, e := range w.Ex {
		if strings.TrimSpace(e[0]) != "" {
			out = append(out, e)
		}
	}
	return out
}

func llHasSentences(v *content.Vocab, slug string) bool {
	w := v.Word(slug)
	return w != nil && len(llSentences(w)) > 0
}

func llByRank(v *content.Vocab, slugs []string) {
	rank := func(s string) int { return orInt(v.Word(s).Rank, 1e9) }
	sort.SliceStable(slugs, func(i, j int) bool {
		ri, rj := rank(slugs[i]), rank(slugs[j])
		if ri != rj {
			return ri < rj
		}
		return slugs[i] < slugs[j]
	})
}

func llReadingSlugs(p *progress, v *content.Vocab, l *content.Language) []string {
	set := llKnownOf(p)
	for s := range p.cards() {
		if p.isLearned(s) {
			set[s] = true
		}
	}
	out := []string{}
	in := map[string]bool{}
	for s := range set {
		if llHasSentences(v, s) {
			out = append(out, s)
			in[s] = true
		}
	}
	llByRank(v, out)
	for _, f := range l.FreqSets {
		if !strings.HasSuffix(f.ID, "a1") {
			continue
		}
		band := v.ByBand(f.ID)
		llByRank(v, band)
		for _, s := range page(band, 0, min(f.Size, 50)) {
			if !in[s] && llHasSentences(v, s) {
				out = append(out, s)
			}
		}
		break
	}
	return page(out, 0, 60)
}

// llReadingOrder — начатые незакрытые карточки идут первыми.
func llReadingOrder(p *progress, slugs []string) []string {
	limit := llDailyCap(p)
	type started struct{ last, slug string }
	first := []started{}
	seen := map[string]bool{}
	for _, s := range slugs {
		rec := llQuality(p, s)
		have := obj(rec["slots"])
		if len(have) == 0 {
			continue
		}
		if len(have) >= llGoal(llGet(rec, "goal", 20), len(llRecSlots(rec, 5))) {
			continue
		}
		if limit > 0 && llTodayCount(rec) >= limit {
			continue
		}
		last := ""
		for _, v := range have {
			last = max(last, llSlotDay(v))
		}
		first = append(first, started{last, s})
		seen[s] = true
	}
	sort.Slice(first, func(i, j int) bool {
		if first[i].last != first[j].last {
			return first[i].last < first[j].last
		}
		return first[i].slug < first[j].slug
	})
	out := []string{}
	for _, f := range first {
		out = append(out, f.slug)
	}
	for _, s := range slugs {
		if !seen[s] {
			out = append(out, s)
		}
	}
	return out
}

func llReadingQueue(c *ctx) (any, error) {
	l, v, err := c.llLang()
	if err != nil {
		return nil, err
	}
	p, err := c.loadProgress(l.Code)
	if err != nil {
		return nil, err
	}
	items := []M{}
	for i, s := range llReadingOrder(p, llReadingSlugs(p, v, l)) {
		w := v.Word(s)
		n := len(llSentences(w))
		q := llQualityCounts(p, s, n)
		items = append(items, M{"index": i, "slug": s, "word": w.Lemma, "pos": w.Pos, "rank": w.Rank,
			"sentences_total": n, "quality_filled": q.filled, "quality_goal": q.goal,
			"mark": llPick(q.filled >= q.goal, "✓", "·")})
	}
	return M{"items": items, "total": len(items)}, nil
}

func llReadingSentences(c *ctx) (any, error) {
	l, v, err := c.llLang()
	if err != nil {
		return nil, err
	}
	slug := c.param("slug")
	w := v.Word(slug)
	if w == nil {
		return nil, herr(404, "word not found")
	}
	p, err := c.loadProgress(l.Code)
	if err != nil {
		return nil, err
	}
	sents := llSentences(w)
	q := llQualityCounts(p, slug, len(sents))
	items := []M{}
	next := 0
	for i, s := range sents {
		done := llSentenceDone(q.done, i)
		if !done && next == 0 {
			next = i
		}
		items = append(items, M{"index": i, "text": s[0], "translation": s[1], "quality_done": done})
	}
	return M{"slug": slug, "word": w.Lemma, "pos": w.Pos, "rank": w.Rank,
		"translation": strings.Join(llGlosses(w, llGlossLang(p.settings())), ", "),
		"sentences":   items, "quality_filled": q.filled, "quality_goal": q.goal, "next_unread_sentence": next}, nil
}

func llEnsureQuality(p *progress, slug string, nSents int) (M, error) {
	total := len(llSlots("word", nSents))
	rec := llQuality(p, slug)
	if rec == nil {
		rec = M{"kind": "word", "n_sents": nSents, "goal": llGoal(llGet(p.settings(), "quality_goal", 20), total),
			"slots": M{}, "self": 0}
		sub(p.data, "quality")[slug] = rec
		return rec, p.save()
	}
	setdefault(rec, "kind", "word")
	setdefault(rec, "n_sents", nSents)
	sub(rec, "slots")
	setdefault(rec, "self", 0)
	rec["goal"] = llGoal(llGet(rec, "goal", 20), total)
	return rec, nil
}

// llAutoSlot зачитывает подходящий слот группы B.
func llAutoSlot(p *progress, slug string, score, si, nSents int, selfRated bool) (string, string, error) {
	rec, err := llEnsureQuality(p, slug, nSents)
	if err != nil {
		return "", "", err
	}
	have := sub(rec, "slots")
	cand, own := []llSlot{}, []llSlot{}
	for _, s := range llRecSlots(rec, nSents) {
		if _, ok := have[s.key]; ok || s.group != "B" {
			continue
		}
		cand = append(cand, s)
		if s.n == si {
			own = append(own, s)
		}
	}
	if len(own) > 0 {
		cand = own
	}
	if len(cand) == 0 {
		return "full", "", nil
	}
	slot := cand[0]
	for _, s := range cand {
		if s.need <= score {
			slot = s
			break
		}
	}
	if limit := llDailyCap(p); limit > 0 && llTodayCount(rec) >= limit {
		return "cap", slot.key, nil
	}
	if !selfRated && score < slot.need {
		return "low", slot.key, nil
	}
	res := "ok"
	var mark any = score
	if selfRated {
		res, mark = "self", nil
		rec["self"] = integer(rec["self"]) + 1
	}
	have[slot.key] = []any{mark, today()}
	return res, slot.key, p.save()
}

func llReadingRecord(c *ctx) (any, error) {
	b, l, v, lerr := c.llWrite()
	if b == nil {
		return nil, lerr
	}
	slug := b.str("slug", "", true)
	score := clamp(b.int("score", 0, false), 0, 100)
	idx := b.int("sentence_index", 0, false)
	b.int("total_sentences", 0, false)
	selfRated := b.bool("self_rated", false)
	alts := b.strs("alternatives")
	if b.err != nil {
		return nil, b.err
	}
	if lerr != nil {
		return nil, lerr
	}
	w := v.Word(slug)
	if w == nil {
		return nil, herr(404, "word not found")
	}
	sents := llSentences(w)
	if len(sents) == 0 {
		return nil, herr(404, "no sentences for this word")
	}
	idx = clamp(idx, 0, len(sents)-1)
	p, err := c.loadProgress(l.Code)
	if err != nil {
		return nil, err
	}
	if len(alts) > 0 {
		level := orS(p.settings()["speech_strictness"], "normal")
		target := strings.TrimSpace(sents[idx][0])
		score = 0
		for _, a := range alts {
			score = max(score, llScorePassage(target, a, w.Lemma, level))
		}
	}
	res, key, err := llAutoSlot(p, slug, score, idx, len(sents), selfRated)
	if err != nil {
		return nil, err
	}
	switch res {
	case "ok":
		high := score >= 85
		if _, err := p.awardOnce("reading:"+slug+":"+key+":"+today(), llPick(high, 5, 3)); err != nil {
			return nil, err
		}
		err = p.recordAttempt(slug, true, "reading", llPick(high, 5, 4))
	case "low":
		err = p.recordAttempt(slug, false, "reading", 3)
	}
	if err != nil {
		return nil, err
	}
	q := llQualityCounts(p, slug, len(sents))
	next := 0
	for i := range sents {
		if !llSentenceDone(q.done, i) {
			next = i
			break
		}
	}
	var slotKey any
	if key != "" {
		slotKey = key
	}
	return M{"result": res, "slot_key": slotKey, "score": score, "quality_filled": q.filled,
		"quality_goal": q.goal, "next_unread_sentence": next}, nil
}
