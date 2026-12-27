package api

import (
	"encoding/json"
	"fmt"
	"math/bits"
	"sort"
	"strings"
	"sync"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/content"
)

type enSetInfo struct {
	id              string
	limit           int
	name, sub, code string
}

var enCatalog = []enSetInfo{
	{"top-1000", 1000, "Essential 1000", "ФУНДАМЕНТ", "S-1000"},
	{"top-3000", 3000, "Core 3000", "РАЗГОВОРНЫЙ", "S-3000"},
	{"top-10000", 10000, "Advanced 10 000", "СВОБОДНЫЙ", "S-10K"},
	{"top-20000", 20000, "Master 20 000", "КАК НОСИТЕЛЬ", "S-20K"},
	{"dev-interview", 0, "IT Interview", "СОБЕСЕДОВАНИЕ", "S-DEV"},
}

const (
	enDevSet    = "dev-interview"
	enUnlockPct = 80
	enLearned   = `SELECT word_id FROM card_progress WHERE pilot_id=? AND (known!=0 OR bin='learned' OR interval>=21)`
)

func enSetLimit(id string) int {
	for _, s := range enCatalog {
		if s.id == id {
			return s.limit
		}
	}
	return 3000
}

// enSetCounts — размер каждого набора каталога и число выученных в нём слов.
func (c *ctx) enSetCounts(devWhere string) ([][2]int, error) {
	var cols []string
	for _, s := range enCatalog {
		if s.id != enDevSet {
			cols = append(cols, fmt.Sprintf(`COALESCE(SUM(rank<=%d),0) AS "n%d"`, s.limit, s.limit))
		}
	}
	agg := strings.Join(cols, ", ")
	all, err := c.row(`SELECT ` + agg + ` FROM vocab_words WHERE rank>0 AND rank<=20000`)
	if err != nil {
		return nil, err
	}
	mine, err := c.row(`SELECT `+agg+` FROM vocab_words WHERE id IN (`+enLearned+`) AND rank>0 AND rank<=20000`, c.pid())
	if err != nil {
		return nil, err
	}
	out := make([][2]int, len(enCatalog))
	for i, s := range enCatalog {
		if s.id != enDevSet {
			k := "n" + itoa(s.limit)
			out[i] = [2]int{max(s.limit, integer(all[k])), integer(mine[k])}
			continue
		}
		n, err := c.count(`SELECT COUNT(*) FROM vocab_words WHERE ` + devWhere)
		if err != nil {
			return nil, err
		}
		if n == 0 {
			out[i] = [2]int{579, 0}
			continue
		}
		known, err := c.count(`SELECT COUNT(*) FROM (SELECT id FROM vocab_words WHERE `+devWhere+` ORDER BY id LIMIT 2000) WHERE id IN (`+enLearned+`)`, c.pid())
		if err != nil {
			return nil, err
		}
		out[i] = [2]int{n, known}
	}
	return out, nil
}

// enFrequencyProgress — прогресс частотных наборов и цепочка замков (_frequency_set_progress).
func (c *ctx) enFrequencyProgress(dev bool) (map[string]M, error) {
	counts, err := c.enSetCounts(`slug LIKE 'dev:%' OR slug LIKE 'dev-%' OR word LIKE 'dev:%'`)
	if err != nil {
		return nil, err
	}
	out := map[string]M{}
	var prev any
	prevOK, prevPct := true, 0
	for i, s := range enCatalog {
		total, known := counts[i][0], counts[i][1]
		pct := 0
		if total > 0 {
			pct = 100 * known / total
		}
		unlocked := prevOK || dev
		hint := ""
		if prev != nil && !unlocked {
			hint = fmt.Sprintf("%s откроется, когда пройдёшь %d%% набора %s (сейчас %d%%)", s.id, enUnlockPct, prev, prevPct)
		}
		out[s.id] = M{"prev": prev, "total": total, "known": known, "pct": pct, "unlocked": unlocked, "hint": hint}
		prevOK = unlocked && pct >= enUnlockPct
		prev, prevPct = s.id, pct
	}
	return out, nil
}

func enSetAccess(progress map[string]M, id string, dev bool) M {
	row := progress[id]
	unlocked := dev || truthy(row["unlocked"])
	hint := ""
	if !unlocked {
		hint = orS(row["hint"], "set locked")
	}
	return M{"prev": row["prev"], "unlocked": unlocked, "hint": hint}
}

func enSets(c *ctx) (any, error) {
	if err := c.ensureVocab(); err != nil {
		return nil, err
	}
	dev := c.isDev()
	progress, err := c.enFrequencyProgress(dev)
	if err != nil {
		return nil, err
	}
	out := []M{}
	for _, s := range enCatalog {
		row := progress[s.id]
		m := enSetAccess(progress, s.id, dev)
		m["id"], m["limit"], m["name"], m["sub"], m["code"] = s.id, s.limit, s.name, s.sub, s.code
		m["total"], m["known"], m["pct"] = row["total"], row["known"], row["pct"]
		out = append(out, m)
	}
	return out, nil
}

// --- минимальный пакет CEFR для поиска и миссий ---

type enCEFRWord struct {
	word, slug, pos, ru, ipa, def, diff, level string
	order                                      int
	sents                                      []any
}

type enCEFRPack struct {
	levels map[string][]string
	words  map[string]*enCEFRWord
}

var enCEFR = sync.OnceValue(func() *enCEFRPack {
	var raw struct {
		Levels map[string][]string `json:"levels"`
		Extra  [][]json.RawMessage `json:"extra"`
	}
	if err := content.Load("en_cefr_core", &raw); err != nil {
		panic(err)
	}
	p := &enCEFRPack{levels: raw.Levels, words: map[string]*enCEFRWord{}}
	for _, r := range raw.Extra {
		w := &enCEFRWord{sents: []any{}}
		for i, dst := range []*string{&w.word, &w.slug, &w.pos, &w.ru, &w.ipa, &w.def, &w.diff, &w.level} {
			_ = json.Unmarshal(r[i], dst)
		}
		_ = json.Unmarshal(r[8], &w.order)
		var ss [][2]string
		_ = json.Unmarshal(r[9], &ss)
		for _, s := range ss {
			w.sents = append(w.sents, M{"en": s[0], "ru": s[1]})
		}
		for _, k := range []string{w.slug, strings.ToLower(w.word)} {
			if p.words[k] == nil {
				p.words[k] = w
			}
		}
	}
	return p
})

func enCEFRLevel(setID string) string {
	sid := strings.ToLower(setID)
	if !strings.HasPrefix(sid, "cefr-") {
		return ""
	}
	for _, lv := range []string{"A1", "A2", "B1.1", "B1.2", "B2.1", "B2.2", "C1", "C2"} {
		if sid == "cefr-"+strings.ReplaceAll(strings.ToLower(lv), ".", "-") {
			return lv
		}
	}
	return ""
}

func (c *ctx) enEnsureCEFR(w *enCEFRWord) (M, error) {
	slug := strings.ToLower(strings.TrimSpace(orS(w.slug, w.word)))
	find := func() (M, error) {
		return c.row(`SELECT `+enWordCols+` FROM vocab_words WHERE slug=? OR word=? OR word=? ORDER BY id LIMIT 1`, slug, w.word, strings.ToLower(w.word))
	}
	if row, err := find(); err != nil || row != nil {
		return row, err
	}
	ex := ""
	if len(w.sents) > 0 {
		ex = cut(str(obj(w.sents[0])["en"]), 500)
	}
	meta := M{"pos": w.pos, "ru": w.ru, "definition": w.def, "ipa": w.ipa, "difficulty": w.diff, "slug": slug,
		"sentences": w.sents, "sets": []string{"cefr-" + strings.ReplaceAll(strings.ToLower(w.level), ".", "-")}}
	err := c.exec(`INSERT OR IGNORE INTO vocab_words(word, translation, example, slug, rank, meta) VALUES(?,?,?,?,?,?)`,
		cut(w.word, 64), cut(w.ru, 256), ex, cut(slug, 80), w.order+1, toJSON(meta))
	if err != nil {
		return nil, err
	}
	return find()
}

// enFindWord — поиск сканера; packed не nil, когда нашёлся только омоним из S-DEV.
func (c *ctx) enFindWord(q, setID string) (M, M, error) {
	if q == "" {
		return nil, nil, herr(422, "invalid q")
	}
	if err := c.ensureVocab(); err != nil {
		return nil, nil, err
	}
	needle := strings.ToLower(strings.TrimSpace(q))
	wantDev := setID == enDevSet || strings.HasPrefix(needle, "dev:") || strings.HasPrefix(needle, "dev-")
	sel := `SELECT ` + enWordCols + ` FROM vocab_words WHERE `
	var w M
	var err error
	if needle != "" {
		if w, err = c.row(sel+`slug=? LIMIT 1`, needle); err != nil {
			return nil, nil, err
		}
	}
	if w == nil && wantDev {
		slug := needle
		if !strings.HasPrefix(slug, "dev:") {
			slug = "dev:" + slug
		}
		if w, err = c.row(sel+`slug=? LIMIT 1`, slug); err != nil {
			return nil, nil, err
		}
	}
	notDev := ""
	if !wantDev {
		notDev = ` AND slug NOT LIKE 'dev:%'`
	}
	if w == nil {
		if w, err = c.row(sel+`lower(word)=?`+notDev+` ORDER BY rank, id LIMIT 1`, needle); err != nil {
			return nil, nil, err
		}
	}
	if w == nil && !wantDev {
		if p := enCEFR().words[needle]; p != nil {
			if w, err = c.enEnsureCEFR(p); err != nil {
				return nil, nil, err
			}
			if w != nil && strings.HasPrefix(str(w["slug"]), "dev:") {
				card, err := c.enFindCard(enID(w))
				if err != nil {
					return nil, nil, err
				}
				out := enWordOut(w, card)
				first := M{}
				if len(p.sents) > 0 {
					first = obj(p.sents[0])
				}
				out["word"], out["translation"] = orS(p.word, out["word"]), orS(p.ru, out["translation"])
				out["definition"], out["ipa"], out["pos"] = p.def, p.ipa, orS(p.pos, out["pos"])
				out["example"], out["example_ru"], out["sentences"] = str(first["en"]), str(first["ru"]), p.sents
				out["slug"], out["rank"], out["difficulty"] = orS(p.slug, needle), p.order+1, orS(p.diff, out["difficulty"])
				return w, out, nil
			}
		}
	}
	if w == nil {
		if w, err = c.row(sel+`word LIKE ?`+notDev+` ORDER BY rank, id LIMIT 1`, needle+"%"); err != nil {
			return nil, nil, err
		}
	}
	if w == nil {
		return nil, nil, herr(404, "word not found")
	}
	return w, nil, nil
}

func (c *ctx) enOut(w M) (M, error) {
	card, err := c.enFindCard(enID(w))
	if err != nil {
		return nil, err
	}
	return enWordOut(w, card), nil
}

func enLookup(c *ctx) (any, error) {
	w, packed, err := c.enFindWord(c.q("q"), c.q("set_id"))
	if err != nil {
		return nil, err
	}
	if packed != nil {
		return packed, nil
	}
	return c.enOut(w)
}

func enScan(c *ctx) (any, error) {
	set := c.q("set")
	w, out, err := c.enFindWord(c.q("q"), set)
	if err != nil {
		return nil, err
	}
	neighbors := []string{}
	if out == nil {
		if out, err = c.enOut(w); err != nil {
			return nil, err
		}
		if set == enDevSet {
			ws, err := c.strs(`SELECT word FROM vocab_words WHERE slug LIKE 'dev:%' ORDER BY rank, id`)
			if err != nil {
				return nil, err
			}
			for i, x := range ws {
				if x == str(w["word"]) {
					if i > 0 {
						neighbors = append(neighbors, ws[i-1])
					}
					if i < len(ws)-1 {
						neighbors = append(neighbors, ws[i+1])
					}
					break
				}
			}
		}
	}
	lists := []M{}
	if pid := c.pid(); pid != 0 {
		if lists, err = c.rows(`SELECT id, name FROM english_lists WHERE pilot_id=? ORDER BY id`, pid); err != nil {
			return nil, err
		}
	}
	return M{"word": out, "neighbors": neighbors, "lists": lists}, nil
}

func enGetWord(c *ctx) (any, error) {
	id, err := c.paramInt("word_id")
	if err != nil {
		return nil, err
	}
	w, err := c.enNeedWord(id)
	if err != nil {
		return nil, err
	}
	return c.enOut(w)
}

func enMetaExpr(k string) string {
	return `lower(CASE WHEN json_valid(v.meta) THEN json_extract(v.meta, '$.` + k + `') END)`
}

func enMarkWhere(mark string) string {
	switch mark {
	case "known":
		return `(c.mark='known' OR (COALESCE(c.mark,'')='' AND c.known=1))`
	case "unknown":
		return `c.mark='unknown'`
	case "main":
		return `(c.id IS NULL OR (COALESCE(c.mark,'')='' AND c.known=0))`
	}
	return ""
}

func enSetWords(c *ctx) (any, error) {
	setID := c.param("set_id")
	limit, err := c.enQInt("limit", 60)
	if err != nil {
		return nil, err
	}
	offset, err := c.enQInt("offset", 0)
	if err != nil {
		return nil, err
	}
	seed, err := c.enQInt("seed", 1)
	if err != nil {
		return nil, err
	}
	dev := c.isDev()
	progress, err := c.enFrequencyProgress(dev)
	if err != nil {
		return nil, err
	}
	access := enSetAccess(progress, setID, dev)
	if !truthy(access["unlocked"]) {
		return nil, herr(403, access["hint"])
	}
	if err := c.ensureVocab(); err != nil {
		return nil, err
	}
	limit, offset = clamp(limit, 1, 120), max(0, offset)
	pid := c.pid()
	args := []any{pid}
	var where []string
	add := func(s string, a ...any) {
		where = append(where, s)
		args = append(args, a...)
	}
	if setID == enDevSet {
		add(`v.slug LIKE 'dev:%'`)
	} else {
		add(`v.rank>0 AND v.rank<=?`, enSetLimit(setID))
	}
	if q := strings.ToLower(strings.TrimSpace(c.q("q"))); q != "" {
		add(`v.word LIKE ?`, "%"+q+"%")
	}
	switch strings.ToLower(c.q("length")) {
	case "short":
		add(`length(v.word)<=4`)
	case "mid":
		add(`length(v.word) BETWEEN 5 AND 7`)
	case "long":
		add(`length(v.word)>=8`)
	}
	posE, diffE := enMetaExpr("pos"), enMetaExpr("difficulty")
	switch pos := strings.ToLower(strings.TrimSpace(c.q("pos"))); pos {
	case "", "all":
	case "other":
		add(`COALESCE(` + posE + `,'') NOT IN ('noun','verb','adjective','adverb','pronoun','preposition','conjunction')`)
	default:
		add(posE+`=?`, pos)
	}
	if d := strings.ToLower(strings.TrimSpace(c.q("difficulty"))); d != "" && d != "all" {
		add(diffE+`=?`, d)
	}
	switch strings.ToLower(c.q("status")) {
	case "known":
		add(`c.known=1`)
	case "unknown":
		add(`(c.id IS NULL OR c.known=0)`)
	case "review":
		add(`c.known=0`)
	}
	base := ` FROM vocab_words v LEFT JOIN card_progress c ON c.word_id=v.id AND c.pilot_id=? WHERE ` + strings.Join(where, " AND ")
	mark := strings.ToLower(c.q("mark"))
	from := base
	if isView(mark) {
		from += " AND " + enMarkWhere(mark)
	} else {
		mark = ""
	}
	worked, err := c.workedKeys("en", "word")
	if err != nil {
		return nil, err
	}
	isWorked := func(id any) bool { return worked[wordKey(id)] }
	sortBy := strings.ToLower(orS(c.qs("sort", "todo"), "freq"))
	back := ""
	if mark == "main" {
		back = `COALESCE(c.returned_at,0), `
	}
	const cols = `SELECT v.id, v.word, v.translation, v.example, v.slug, v.rank, v.meta`
	var total int
	var rows []M
	if sortBy == "random" {
		order := `v.rank, v.id`
		if mark == "main" {
			order = `v.id`
		}
		all, err := c.rows(`SELECT v.id, COALESCE(c.returned_at,0) AS back`+from+` ORDER BY `+order, args...)
		if err != nil {
			return nil, err
		}
		enPyShuffle(all, max(1, seed))
		if mark == "main" {
			sort.SliceStable(all, func(i, j int) bool { return num(all[i]["back"]) < num(all[j]["back"]) })
		}
		total = len(all)
		var ids []int64
		for _, r := range page(all, offset, limit) {
			ids = append(ids, enID(r))
		}
		ws, err := c.enWordsByIDs(ids)
		if err != nil {
			return nil, err
		}
		by := map[int64]M{}
		for _, w := range ws {
			by[enID(w)] = w
		}
		for _, id := range ids {
			rows = append(rows, by[id])
		}
	} else {
		if total, err = c.count(`SELECT COUNT(*)`+from, args...); err != nil {
			return nil, err
		}
		order := `v.rank, v.id`
		qargs := append([]any{}, args...)
		switch sortBy {
		case "alpha":
			order = `lower(v.word), v.id`
		case "difficulty":
			order = `CASE ` + diffE + ` WHEN 'easy' THEN 0 WHEN 'tricky' THEN 2 ELSE 1 END, v.rank, v.id`
		case "todo":
			if len(worked) > 0 {
				order = `('w:'||v.id) IN (SELECT item_key FROM course_item_progress WHERE pilot_id=? AND language='en' AND kind='word' AND worked=1), v.rank, v.id`
				qargs = append(qargs, pid)
			}
		}
		qargs = append(qargs, limit, offset)
		if rows, err = c.rows(cols+from+` ORDER BY `+back+order+` LIMIT ? OFFSET ?`, qargs...); err != nil {
			return nil, err
		}
	}
	cards := map[int64]M{}
	if pid != 0 {
		if cards, err = c.enCardsFor(rows); err != nil {
			return nil, err
		}
	}
	items := make([]M, 0, len(rows))
	for _, w := range rows {
		o := enWordOut(w, cards[enID(w)])
		o["worked"] = isWorked(w["id"])
		items = append(items, o)
	}
	out := access
	out["set_id"], out["total"], out["offset"], out["items"] = setID, total, offset, items
	if mark != "" {
		r, err := c.row(`SELECT COALESCE(SUM(`+enMarkWhere("main")+`),0) AS main, COALESCE(SUM(`+enMarkWhere("known")+`),0) AS known, COALESCE(SUM(`+enMarkWhere("unknown")+`),0) AS unknown`+base, args...)
		if err != nil {
			return nil, err
		}
		out["marks"] = M{"main": integer(r["main"]), "known": integer(r["known"]), "unknown": integer(r["unknown"])}
		out["mark"] = mark
	}
	return out, nil
}

func enMark(c *ctx) (any, error) {
	b, err := c.enBody()
	if err != nil {
		return nil, err
	}
	id := int64(b.optInt("word_id", 0))
	slug := strings.ToLower(strings.TrimSpace(b.str("slug", "")))
	mark := b.oneOf("mark", "", false, "known", "unknown", "")
	if b.err != nil {
		return nil, b.err
	}
	var w M
	if id != 0 {
		if w, err = c.enWord(id); err != nil {
			return nil, err
		}
	}
	if w == nil && slug != "" {
		for _, col := range []string{"slug", "word"} {
			if w, err = c.row(`SELECT id FROM vocab_words WHERE lower(`+col+`)=? ORDER BY id LIMIT 1`, slug); err != nil {
				return nil, err
			}
			if w != nil {
				break
			}
		}
	}
	if w == nil {
		return nil, herr(404, "word not found")
	}
	card, err := c.enCard(enID(w))
	if err != nil {
		return nil, err
	}
	placeCard(card, mark)
	return M{"ok": true, "word_id": enID(w), "mark": card["mark"], "known": truthy(card["known"])}, c.saveCard(card)
}

func enKnown(c *ctx) (any, error) {
	b, err := c.enBody()
	if err != nil {
		return nil, err
	}
	id := b.id("word_id")
	known := b.bool("known", true)
	tr := strings.TrimSpace(b.str("my_tr", ""))
	if b.err != nil {
		return nil, b.err
	}
	w, card, err := c.enWordCard(id)
	if err != nil {
		return nil, err
	}
	if known != (cardSort(card).mark() == "known") {
		m := ""
		if known {
			m = "known"
		}
		placeCard(card, m)
	}
	if tr != "" {
		card["my_tr"] = cut(tr, 240)
	}
	if st := str(card["wh_state"]); known && st != "away" && st != "done" && enHasExamples(w) {
		card["wh_state"] = "shelf"
	}
	return M{"ok": true, "known": truthy(card["known"]), "wh_state": card["wh_state"]}, c.saveCard(card)
}

func enMyTr(c *ctx) (any, error) {
	b, err := c.enBody()
	if err != nil {
		return nil, err
	}
	id := b.id("word_id")
	tr := cut(strings.TrimSpace(b.str("my_tr", "")), 240)
	if b.err != nil {
		return nil, b.err
	}
	_, card, err := c.enWordCard(id)
	if err != nil {
		return nil, err
	}
	card["my_tr"] = tr
	return M{"ok": true, "my_tr": tr}, c.saveCard(card)
}

func enToReview(c *ctx) (any, error) {
	b, err := c.enBody()
	if err != nil {
		return nil, err
	}
	id := b.id("word_id")
	if b.err != nil {
		return nil, b.err
	}
	_, card, err := c.enWordCard(id)
	if err != nil {
		return nil, err
	}
	if integer(card["reps"]) == 0 {
		card["due"] = today()
	}
	return M{"ok": true}, c.saveCard(card)
}

// --- пользовательские списки ---

func enLists(c *ctx) (any, error) {
	pid := c.pid()
	load := func() ([]M, error) {
		return c.rows(`SELECT l.id, l.name, l.kind, (SELECT COUNT(*) FROM english_list_items i WHERE i.list_id=l.id) AS count
			FROM english_lists l WHERE l.pilot_id=? ORDER BY l.id`, pid)
	}
	rs, err := load()
	if err != nil {
		return nil, err
	}
	for _, r := range rs {
		if str(r["kind"]) == "favorite" {
			return rs, nil
		}
	}
	id, err := c.insert(`INSERT INTO english_lists(pilot_id, name, kind, created_at) VALUES(?,'Избранное','favorite',?)`, pid, nowStamp())
	if err != nil {
		return nil, err
	}
	return append([]M{{"id": id, "name": "Избранное", "kind": "favorite", "count": 0}}, rs...), nil
}

func enCreateList(c *ctx) (any, error) {
	b, err := c.enBody()
	if err != nil {
		return nil, err
	}
	name := b.str("name", "")
	if b.err != nil {
		return nil, b.err
	}
	if n := rlen(name); n < 1 || n > 128 {
		return nil, herr(422, "invalid name")
	}
	name = strings.TrimSpace(name)
	id, err := c.insert(`INSERT INTO english_lists(pilot_id, name, kind, created_at) VALUES(?,?,'custom',?)`, c.pid(), name, nowStamp())
	return M{"id": id, "name": name, "kind": "custom", "count": 0}, err
}

func (c *ctx) enOwnList() (int64, M, error) {
	id, err := c.paramInt("list_id")
	if err != nil {
		return 0, nil, err
	}
	r, err := c.row(`SELECT id, kind FROM english_lists WHERE id=? AND pilot_id=?`, id, c.pid())
	if err == nil && r == nil {
		err = herr(404, "list not found")
	}
	return id, r, err
}

func (c *ctx) enListIDs(listID int64, limit int) ([]int64, error) {
	return c.enIDs(`SELECT i.word_id AS id FROM english_list_items i JOIN english_lists l ON l.id=i.list_id
		WHERE i.list_id=? AND l.pilot_id=? ORDER BY i.id LIMIT ?`, listID, c.pid(), limit)
}

func enDeleteList(c *ctx) (any, error) {
	id, r, err := c.enOwnList()
	if err != nil {
		return nil, err
	}
	if str(r["kind"]) == "favorite" {
		return nil, herr(400, "cannot delete favorite")
	}
	if err := c.exec(`DELETE FROM english_list_items WHERE list_id IN (SELECT id FROM english_lists WHERE id=? AND pilot_id=?)`, id, c.pid()); err != nil {
		return nil, err
	}
	return M{"ok": true}, c.exec(`DELETE FROM english_lists WHERE id=? AND pilot_id=?`, id, c.pid())
}

func enListItems(c *ctx) (any, error) {
	id, _, err := c.enOwnList()
	if err != nil {
		return nil, err
	}
	ws, err := c.rows(`SELECT `+enWordCols+` FROM vocab_words WHERE id IN (SELECT i.word_id FROM english_list_items i
		JOIN english_lists l ON l.id=i.list_id WHERE i.list_id=? AND l.pilot_id=?) ORDER BY id`, id, c.pid())
	if err != nil {
		return nil, err
	}
	cards := map[int64]M{}
	for i := 0; i < len(ws); i += 500 {
		part, err := c.enCardsFor(page(ws, i, 500))
		if err != nil {
			return nil, err
		}
		for k, v := range part {
			cards[k] = v
		}
	}
	out := make([]M, 0, len(ws))
	for _, w := range ws {
		out = append(out, enWordOut(w, cards[enID(w)]))
	}
	return out, nil
}

func enAddListItem(c *ctx) (any, error) {
	b, err := c.enBody()
	if err != nil {
		return nil, err
	}
	wid := b.id("word_id")
	if b.err != nil {
		return nil, b.err
	}
	id, _, err := c.enOwnList()
	if err != nil {
		return nil, err
	}
	if _, err := c.enNeedWord(wid); err != nil {
		return nil, err
	}
	return M{"ok": true}, c.exec(`INSERT OR IGNORE INTO english_list_items(list_id, word_id) SELECT id, ? FROM english_lists WHERE id=? AND pilot_id=?`, wid, id, c.pid())
}

func enDropListItem(c *ctx) (any, error) {
	wid, err := c.paramInt("word_id")
	if err != nil {
		return nil, err
	}
	id, _, err := c.enOwnList()
	if err != nil {
		return nil, err
	}
	return M{"ok": true}, c.exec(`DELETE FROM english_list_items WHERE word_id=? AND list_id IN (SELECT id FROM english_lists WHERE id=? AND pilot_id=?)`, wid, id, c.pid())
}

// enPyShuffle повторяет random.Random(seed).shuffle из Python.
func enPyShuffle[T any](xs []T, seed int) {
	var mt [624]uint32
	mt[0] = 19650218
	for i := 1; i < 624; i++ {
		mt[i] = 1812433253*(mt[i-1]^mt[i-1]>>30) + uint32(i)
	}
	key := []uint32{uint32(seed)}
	if hi := uint32(uint64(seed) >> 32); hi != 0 {
		key = append(key, hi)
	}
	i, j := 1, 0
	for k := 624; k > 0; k-- {
		mt[i] = (mt[i] ^ (mt[i-1]^mt[i-1]>>30)*1664525) + key[j] + uint32(j)
		i, j = i+1, j+1
		if i >= 624 {
			mt[0], i = mt[623], 1
		}
		if j >= len(key) {
			j = 0
		}
	}
	for k := 623; k > 0; k-- {
		mt[i] = (mt[i] ^ (mt[i-1]^mt[i-1]>>30)*1566083941) - uint32(i)
		i++
		if i >= 624 {
			mt[0], i = mt[623], 1
		}
	}
	mt[0] = 0x80000000
	idx := 624
	next := func() uint32 {
		if idx >= 624 {
			for k := 0; k < 624; k++ {
				y := mt[k]&0x80000000 | mt[(k+1)%624]&0x7fffffff
				mt[k] = mt[(k+397)%624] ^ y>>1
				if y&1 != 0 {
					mt[k] ^= 0x9908b0df
				}
			}
			idx = 0
		}
		y := mt[idx]
		idx++
		y ^= y >> 11
		y ^= y << 7 & 0x9d2c5680
		y ^= y << 15 & 0xefc60000
		y ^= y >> 18
		return y
	}
	for n := len(xs) - 1; n > 0; n-- {
		k := bits.Len(uint(n + 1))
		r := int(next() >> (32 - k))
		for r > n {
			r = int(next() >> (32 - k))
		}
		xs[n], xs[r] = xs[r], xs[n]
	}
}
