package api

import (
	"fmt"
	"sort"
	"strings"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/store"
)

func init() {
	on("GET", "/api/english/cefr/counts", func(c *ctx) (any, error) { return epLevelCounts(), nil })
	on("GET", "/api/english/cefr/levels", epCefrLevels)
	on("GET", "/api/english/cefr/{level}", epCefrLevel)
	on("POST", "/api/english/ensure-word", epEnsureWord)
	on("GET", "/api/english/hub-stats", epHubStats)
	on("GET", "/api/english/word-formation", epWFIndex)
	on("POST", "/api/english/word-formation/known", epWFKnown)
	on("POST", "/api/english/word-formation/rep", epWFRep)
	on("POST", "/api/english/word-formation/target", epWFTarget)
}

// epAttachIDs проставляет каждому пункту id слова из vocab_words (0 — нет).
func (c *ctx) epAttachIDs(items []M) error {
	if len(items) == 0 {
		return nil
	}
	if err := c.ensureVocab(); err != nil {
		return err
	}
	seen := map[string]bool{}
	var needles []string
	add := func(s string) {
		if s != "" && !seen[s] {
			seen[s] = true
			needles = append(needles, s)
		}
	}
	for _, w := range items {
		add(str(w["slug"]))
		word := str(w["word"])
		add(word)
		add(strings.ToLower(word))
	}
	found := map[int][2]string{}
	var order []int
	for i := 0; i < len(needles); i += 300 {
		part := needles[i:min(len(needles), i+300)]
		args := make([]any, 0, 2*len(part))
		for range 2 {
			for _, s := range part {
				args = append(args, s)
			}
		}
		in := epMarks(len(part))
		rows, err := c.rows(`SELECT id, slug, word FROM vocab_words WHERE slug IN (`+in+`) OR word IN (`+in+`)`, args...)
		if err != nil {
			return err
		}
		for _, r := range rows {
			id := integer(r["id"])
			if _, ok := found[id]; !ok {
				order = append(order, id)
				found[id] = [2]string{str(r["slug"]), str(r["word"])}
			}
		}
	}
	sort.Ints(order)
	by := map[string]int{}
	for _, id := range order {
		for _, k := range found[id] {
			if k != "" {
				by[strings.ToLower(k)] = id
			}
		}
	}
	for _, w := range items {
		id := by[strings.ToLower(str(w["slug"]))]
		if id == 0 {
			id = by[strings.ToLower(str(w["word"]))]
		}
		w["id"] = id
	}
	return nil
}

// epKnownSlugs — выученные слова пилота (slug и написание в нижнем регистре).
func (c *ctx) epKnownSlugs() (map[string]bool, error) {
	out := map[string]bool{}
	if c.pid() == 0 {
		return out, nil
	}
	rows, err := c.rows(`SELECT v.slug, v.word FROM card_progress p JOIN vocab_words v ON v.id=p.word_id
		WHERE p.pilot_id=? AND (p.known=1 OR p.bin='learned' OR p.interval>=21)`, c.pid())
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		for _, k := range []string{"slug", "word"} {
			if s := str(r[k]); s != "" {
				out[strings.ToLower(s)] = true
			}
		}
	}
	return out, nil
}

// epKnownAmong — _known_slugs эталона.
func (c *ctx) epKnownAmong(slugs []string) (map[string]bool, error) {
	out := map[string]bool{}
	if c.pid() == 0 || len(slugs) == 0 {
		return out, nil
	}
	rows, err := c.rows(`SELECT v.slug, v.word FROM card_progress p JOIN vocab_words v ON v.id=p.word_id
		WHERE p.pilot_id=? AND (p.known<>0 OR p.bin='learned' OR p.interval>=21)`, c.pid())
	if err != nil || len(rows) == 0 {
		return out, err
	}
	want := make(map[string]bool, len(slugs))
	for _, s := range slugs {
		want[s] = true
	}
	bySlug := false
	for _, r := range rows {
		if want[str(r["slug"])] {
			bySlug = true
			break
		}
	}
	if !bySlug {
		for i := 0; i < len(slugs) && !bySlug; i += 400 {
			part := slugs[i:min(len(slugs), i+400)]
			args := make([]any, len(part))
			for j, s := range part {
				args[j] = s
			}
			n, err := c.count(`SELECT COUNT(*) FROM vocab_words WHERE slug IN (`+epMarks(len(part))+`)`, args...)
			if err != nil {
				return nil, err
			}
			bySlug = n > 0
		}
	}
	for _, r := range rows {
		slug, word := str(r["slug"]), str(r["word"])
		key := slug
		if !bySlug {
			key = word
		}
		if want[key] {
			if s := orS(slug, strings.ToLower(word)); s != "" {
				out[s] = true
			}
		}
	}
	return out, nil
}

// epCefrLevelInfo — уровни CEFR с прогрессом и замками; stopAt обрезает список.
func (c *ctx) epCefrLevelInfo(stopAt string, developer bool) ([]M, error) {
	known, err := c.epKnownSlugs()
	if err != nil {
		return nil, err
	}
	prevOK := true
	rows := []M{}
	for _, l := range epLevels {
		ws := epCefrWords(l[0])
		kn := 0
		for _, w := range ws {
			if known[strings.ToLower(w.Slug)] {
				kn++
			}
		}
		total, pct := len(ws), 0
		if total > 0 {
			pct = 100 * kn / total
		}
		unlocked := prevOK || developer
		row := M{"id": l[0], "title": l[1], "total": total, "known": kn, "pct": pct, "unlocked": unlocked, "ready": true, "prev": nil}
		if len(rows) > 0 {
			prev := rows[len(rows)-1]
			row["prev"] = prev["id"]
			if !unlocked {
				row["hint"] = fmt.Sprintf("%s откроется, когда пройдёшь %d%% уровня %s (сейчас %d%%)", l[0], epUnlockPct, prev["id"], prev["pct"])
			}
		}
		rows = append(rows, row)
		prevOK = unlocked && pct >= epUnlockPct
		if stopAt != "" && l[0] == stopAt {
			break
		}
	}
	return rows, nil
}

func epLevelSums(rows []M) (total, known int) {
	for _, r := range rows {
		total += integer(r["total"])
		known += integer(r["known"])
	}
	return
}

func epCefrLevels(c *ctx) (any, error) {
	dev := c.isDev()
	rows, err := c.epCefrLevelInfo("", dev)
	if err != nil {
		return nil, err
	}
	total, known := epLevelSums(rows)
	return M{"total": total, "known": known, "levels": rows, "ready": true, "developer": dev}, nil
}

func (c *ctx) epCefrIDs(ws []*epCefrWord) ([]int, error) {
	items := make([]M, len(ws))
	for i, w := range ws {
		items[i] = M{"slug": w.Slug, "word": w.Word}
	}
	if err := c.epAttachIDs(items); err != nil {
		return nil, err
	}
	ids := make([]int, len(ws))
	for i, it := range items {
		ids[i] = integer(it["id"])
	}
	return ids, nil
}

func (c *ctx) epCefrCards(ws []*epCefrWord, ids []int) ([]M, error) {
	if ids == nil {
		var err error
		if ids, err = c.epCefrIDs(ws); err != nil {
			return nil, err
		}
	}
	slugs := make([]string, len(ws))
	for i, w := range ws {
		slugs[i] = w.Slug
	}
	known, err := c.epKnownAmong(slugs)
	if err != nil {
		return nil, err
	}
	out := make([]M, len(ws))
	for i, w := range ws {
		out[i] = w.card(ids[i], known[w.Slug])
	}
	return out, nil
}

func epCefrLevel(c *ctx) (any, error) {
	level := c.param("level")
	block, err := c.epQInt("block", 0)
	if err != nil {
		return nil, err
	}
	pg, err := c.epQInt("page", 0)
	if err != nil {
		return nil, err
	}
	pageSize, err := c.epQInt("page_size", 24)
	if err != nil {
		return nil, err
	}
	offset, err := c.epQOpt("offset")
	if err != nil {
		return nil, err
	}
	limit, err := c.epQOpt("limit")
	if err != nil {
		return nil, err
	}
	title, ok := epLevelTitle(level)
	all := epCefrWords(level)
	if !ok || all == nil {
		return nil, herr(404, "cefr_level")
	}
	dev := c.isDev()
	size := pageSize
	if limit != nil && *limit != 0 {
		size = *limit
	}
	if size == 0 {
		size = 24
	}
	size = clamp(size, 1, 120)
	start := min(max(0, pg), 1<<20) * size
	if offset != nil {
		start = max(0, *offset)
	}
	mark := strings.ToLower(c.q("mark"))
	if !isView(mark) {
		mark = ""
	}
	rows, err := c.epCefrLevelInfo(level, dev)
	if err != nil {
		return nil, err
	}
	info := rows[len(rows)-1]
	if !truthy(info["unlocked"]) {
		out := M{"level": level, "unlocked": false, "developer": dev, "block": 0, "blocks": 0, "page": 0, "pages": 0, "words": []M{}}
		for k, v := range info {
			out[k] = v
		}
		if !truthy(out["hint"]) {
			out["hint"] = fmt.Sprintf("%s откроется, когда пройдёшь %d%% предыдущего уровня", level, epUnlockPct)
		}
		return out, nil
	}
	out := M{"level": level, "title": title, "unlocked": true, "developer": dev, "block_size": epBlockSize, "known": info["known"]}

	if mark != "" {
		ids, err := c.epCefrIDs(all)
		if err != nil {
			return nil, err
		}
		cards, err := c.rows(`SELECT word_id, mark, known, bin, interval, returned_at FROM card_progress WHERE pilot_id=?`, c.pid())
		if err != nil {
			return nil, err
		}
		marks, back := map[int]string{}, map[int]int64{}
		for _, cd := range cards {
			v := strings.TrimSpace(str(cd["mark"]))
			if v == "" && (truthy(cd["known"]) || str(cd["bin"]) == "learned" || integer(cd["interval"]) >= 21) {
				v = "known"
			}
			id := integer(cd["word_id"])
			marks[id] = v
			if at := epID(cd["returned_at"]); at > 0 {
				back[id] = at
			}
		}
		want := mark
		if mark == "main" {
			want = ""
		}
		needle := epLower(c.q("q"))
		counts := map[string]int{"": 0, "known": 0, "unknown": 0}
		var picked []int
		for i, w := range all {
			if needle != "" && !strings.Contains(strings.ToLower(w.Word+" "+w.Ru), needle) {
				continue
			}
			v := ""
			if ids[i] != 0 {
				v = marks[ids[i]]
			}
			counts[v]++
			if v == want {
				picked = append(picked, i)
			}
		}
		if mark == "main" {
			sort.SliceStable(picked, func(i, j int) bool { return back[ids[picked[i]]] < back[ids[picked[j]]] })
		}
		part := page(picked, start, size)
		ws, pids := make([]*epCefrWord, len(part)), make([]int, len(part))
		for k, i := range part {
			ws[k], pids[k] = all[i], ids[i]
		}
		words, err := c.epCefrCards(ws, pids)
		if err != nil {
			return nil, err
		}
		n := len(picked)
		out["block"], out["blocks"], out["page"], out["pages"] = 0, 1, start/size, max(1, (n+size-1)/size)
		out["page_size"], out["block_words"], out["total"], out["words"] = size, n, n, words
		out["marks"] = M{"main": counts[""], "known": counts["known"], "unknown": counts["unknown"]}
		out["mark"] = mark
		return out, nil
	}

	per := clamp(size, 1, epPageSize)
	n := max(1, (len(all)+epBlockSize-1)/epBlockSize)
	bi := clamp(block, 0, n-1)
	items := page(all, bi*epBlockSize, epBlockSize)
	pages := max(1, (len(items)+per-1)/per)
	pi := clamp(pg, 0, pages-1)
	words, err := c.epCefrCards(page(items, pi*per, per), nil)
	if err != nil {
		return nil, err
	}
	out["block"], out["blocks"], out["page"], out["pages"] = bi, n, pi, pages
	out["page_size"], out["block_words"], out["total"], out["words"] = per, len(items), len(all), words
	return out, nil
}

func epEnsureWord(c *ctx) (any, error) {
	b, err := c.epBody()
	if err != nil {
		return nil, err
	}
	word := b.s("word", "", true, 0, 0)
	f := map[string]string{}
	for _, k := range []string{"slug", "pos", "translation", "definition", "ipa", "difficulty", "example"} {
		f[k] = b.s(k, "", false, 0, 0)
	}
	if b.err != nil {
		return nil, b.err
	}
	var rec M
	if w := epFindCefr(orS(word, f["slug"])); w != nil {
		rec = w.rec()
	} else {
		sents := []M{}
		if f["example"] != "" {
			sents = append(sents, M{"en": f["example"], "ru": ""})
		}
		rec = M{"word": word, "slug": orS(f["slug"], epLower(word)), "pos": f["pos"], "ru": f["translation"],
			"definition": f["definition"], "ipa": f["ipa"], "difficulty": f["difficulty"], "sentences": sents}
	}
	if err := c.ensureVocab(); err != nil {
		return nil, err
	}
	slug := epLower(orS(rec["slug"], rec["word"]))
	w := strings.TrimSpace(str(rec["word"]))
	if w == "" {
		return nil, herr(400, "word")
	}
	find := func() (M, error) {
		return c.row(`SELECT id, word, slug FROM vocab_words WHERE slug=? OR word=? OR word=? ORDER BY id LIMIT 1`, slug, w, strings.ToLower(w))
	}
	row, err := find()
	if err != nil {
		return nil, err
	}
	if row != nil {
		return row, nil
	}
	sents := page(arr(rec["sentences"]), 0, 5)
	example := ""
	if len(sents) > 0 {
		example = cut(str(obj(sents[0])["en"]), 500)
	}
	level := orS(rec["level"], "a1")
	ru := orS(rec["ru"], rec["translation"])
	meta := M{"pos": str(rec["pos"]), "ru": ru, "definition": str(rec["definition"]), "ipa": str(rec["ipa"]),
		"difficulty": str(rec["difficulty"]), "slug": slug, "sentences": sents,
		"sets": []string{"cefr-" + strings.ReplaceAll(strings.ToLower(level), ".", "-")}}
	rank := orInt(rec["cefr_order"], integer(rec["rank"])) + 1
	id, err := c.insert(`INSERT INTO vocab_words(word, translation, example, slug, rank, meta) VALUES(?,?,?,?,?,?)`,
		cut(w, 64), cut(ru, 256), example, cut(slug, 80), rank, toJSON(meta))
	if err != nil {
		if row, e2 := find(); e2 == nil && row != nil {
			return row, nil
		}
		return nil, err
	}
	return M{"id": id, "word": cut(w, 64), "slug": cut(slug, 80)}, nil
}

// --- словообразование ---

func epWFState(s M) (reps M, known map[string]bool, target int) {
	reps = obj(s["wf_reps"])
	known = map[string]bool{}
	if xs, ok := s["wf_known"].([]any); ok {
		for _, x := range xs {
			if v, ok := x.(string); ok {
				known[v] = true
			}
		}
	}
	target = orInt(s["wf_rep_target"], 5)
	if !epRepTarget(target) {
		target = 5
	}
	return
}

func epWFIndex(c *ctx) (any, error) {
	s, err := c.enSettings()
	if err != nil {
		return nil, err
	}
	reps, known, target := epWFState(s)
	d := epWF()
	items := make([]M, 0, len(d.Entries))
	for _, e := range d.Entries {
		id := epWFID(e)
		it := clone(e)
		it["id"], it["reps"], it["rep_target"], it["known"] = id, integer(reps[id]), target, known[id]
		items = append(items, it)
	}
	return M{"version": d.Version, "title": d.Title, "lang": d.Lang, "categories": arr(d.Categories),
		"entries": items, "rep_target": target}, nil
}

func epWFKnown(c *ctx) (any, error) {
	b, err := c.epBody()
	if err != nil {
		return nil, err
	}
	id, on := b.s("entry_id", "", true, 0, 0), b.flag("known", true, false)
	if b.err != nil {
		return nil, b.err
	}
	s, err := c.enSettings()
	if err != nil {
		return nil, err
	}
	_, known, _ := epWFState(s)
	if on {
		known[id] = true
	} else {
		delete(known, id)
	}
	s["wf_known"] = epSorted(known)
	if err := c.saveEnSettings(s); err != nil {
		return nil, err
	}
	return M{"ok": true, "entry_id": id, "known": on}, nil
}

func epWFRep(c *ctx) (any, error) {
	b, err := c.epBody()
	if err != nil {
		return nil, err
	}
	id, score := b.s("entry_id", "", true, 0, 0), b.i("score", 0, false, -epBig, epBig)
	if b.err != nil {
		return nil, b.err
	}
	s, err := c.enSettings()
	if err != nil {
		return nil, err
	}
	reps, _, target := epWFState(s)
	score = clamp(score, 0, 100)
	counted := score > 80
	if counted {
		reps[id] = integer(reps[id]) + 1
	}
	s["wf_reps"] = reps
	if err := c.epLog("formation", "wf:"+id, store.Int(score), counted); err != nil {
		return nil, err
	}
	if err := c.saveEnSettings(s); err != nil {
		return nil, err
	}
	return M{"ok": true, "entry_id": id, "counted": counted, "reps": integer(reps[id]), "target": target}, nil
}

func epWFTarget(c *ctx) (any, error) {
	b, err := c.epBody()
	if err != nil {
		return nil, err
	}
	target := b.i("target", 5, false, -epBig, epBig)
	if b.err != nil {
		return nil, b.err
	}
	if !epRepTarget(target) {
		return nil, herr(400, "target must be one of 5,10,15,20")
	}
	s, err := c.enSettings()
	if err != nil {
		return nil, err
	}
	s["wf_rep_target"] = target
	if err := c.saveEnSettings(s); err != nil {
		return nil, err
	}
	return M{"ok": true, "target": target}, nil
}

func epHubStats(c *ctx) (any, error) {
	rows, err := c.epCefrLevelInfo("", false)
	if err != nil {
		return nil, err
	}
	total, known := epLevelSums(rows)
	verbs := epAllVerbs()
	lemmas := make([]string, len(verbs))
	for i, v := range verbs {
		lemmas[i] = v.Lemma
	}
	vKnown, err := c.epKnownAmong(lemmas)
	if err != nil {
		return nil, err
	}
	s, err := c.enSettings()
	if err != nil {
		return nil, err
	}
	wf := epWF().Entries
	ids := make(map[string]bool, len(wf))
	for _, e := range wf {
		ids[epWFID(e)] = true
	}
	wk := 0
	if xs, ok := s["wf_known"].([]any); ok {
		for _, x := range xs {
			if v, ok := x.(string); ok && ids[v] {
				wk++
			}
		}
	}
	return M{
		"cefr":           M{"total": total, "known": known, "levels": rows, "ready": true},
		"verbs":          M{"total": len(verbs), "known": len(vKnown), "ready": len(verbs) > 0},
		"book":           M{"ready": true},
		"word_formation": M{"total": len(wf), "known": wk, "ready": len(wf) > 0},
	}, nil
}
