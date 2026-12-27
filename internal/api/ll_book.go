package api

import (
	"errors"
	"math"
	"strconv"
	"strings"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/speech"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/store"
)

func init() {
	on("GET", llBase+"/book/hub", llBookHub)
	on("POST", llBase+"/book/sync", llBookSync)
	on("GET", llBase+"/book/queue", llBookQueue)
	on("POST", llBase+"/book/speech", llBookSpeech)
	on("POST", llBase+"/book/grade", llBookGrade)
}

const (
	llFlipOK   = 60
	llBookCols = `id, text_id, segment_idx, original, translation, CAST(due AS TEXT) AS due, interval, ease, reps, lapses, last_score`
)

func llBookLang(c *ctx) string { return strings.ToLower(c.param("code")) }

func llNorm(s string) string { return strings.Join(strings.Fields(s), " ") }

func llLangMatches(doc, target string) bool {
	dl := strings.ToLower(strings.TrimSpace(doc))
	tl := strings.ToLower(strings.TrimSpace(orS(target, "en")))
	if dl == "" || dl == "und" {
		return true
	}
	return dl == tl || strings.HasPrefix(dl, tl+"-") || strings.HasPrefix(dl, tl+"_")
}

func llTitle(d *store.TextDoc) string { return orS(d.Title, "#"+strconv.FormatInt(d.ID, 10)) }

func llDay(v any) string { return cut(str(v), 10) }

func (c *ctx) llShelf() ([]store.PilotText, error) {
	rows, err := c.a.DB.ListShelf(c, c.pid())
	return page(rows, 0, 30), err
}

func (c *ctx) llDoc(id int64) (*store.TextDoc, error) {
	d, err := c.a.DB.TextByID(c, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}
	return d, err
}

func llBookHub(c *ctx) (any, error) {
	me, err := c.me()
	if err != nil {
		return nil, err
	}
	lang := llBookLang(c)
	shelf, err := c.llShelf()
	if err != nil {
		return nil, err
	}
	cards, err := c.rows(`SELECT text_id, translation, CAST(due AS TEXT) AS due FROM book_sentence_cards WHERE pilot_id=? AND lang=?`, me.ID, lang)
	if err != nil {
		return nil, err
	}
	day := today()
	by := map[int64]*[3]int{}
	for _, cd := range cards {
		id := int64(integer(cd["text_id"]))
		st := by[id]
		if st == nil {
			st = &[3]int{}
			by[id] = st
		}
		st[0]++
		if strings.TrimSpace(str(cd["translation"])) != "" {
			st[1]++
			if llDay(cd["due"]) <= day {
				st[2]++
			}
		}
	}
	out := []M{}
	for _, row := range shelf {
		d, err := c.llDoc(row.TextID)
		if err != nil {
			return nil, err
		}
		if d == nil {
			continue
		}
		st, has := by[d.ID]
		if !has {
			if !llLangMatches(d.Lang, lang) {
				continue
			}
			st = &[3]int{}
		}
		segs, err := c.strs(`SELECT COALESCE(original,'') FROM segments WHERE text_id=? ORDER BY idx`, d.ID)
		if err != nil {
			return nil, err
		}
		parts := []string{}
		for _, s := range segs {
			if s = strings.TrimSpace(s); s != "" {
				parts = append(parts, s)
			}
		}
		body := strings.Join(parts, " ")
		out = append(out, M{"text_id": d.ID, "title": llTitle(d), "lang": orS(d.Lang, "und"),
			"segments": len(segs), "sentence_id": row.SentenceID, "chars": rlen(body), "words": len(strings.Fields(body)),
			"total": st[0], "ready": st[1], "due": st[2]})
	}
	return out, nil
}

func llBookSync(c *ctx) (any, error) {
	b, err := c.llBody()
	if err != nil {
		return nil, err
	}
	textID, upTo := b.optInt("text_id"), b.optInt("up_to_sentence_id")
	if b.err != nil {
		return nil, b.err
	}
	me, err := c.me()
	if err != nil {
		return nil, err
	}
	lang := llBookLang(c)
	var shelf []store.PilotText
	if textID != nil {
		id := int64(*textID)
		ok, err := c.a.DB.CanRead(c, me.ID, id)
		if errors.Is(err, store.ErrNotFound) || err == nil && !ok {
			return nil, herr(404, "text not found")
		}
		if err != nil {
			return nil, err
		}
		row, err := c.a.DB.ShelfRow(c, me.ID, id)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
		if row != nil {
			shelf = append(shelf, *row)
		}
	} else if shelf, err = c.llShelf(); err != nil {
		return nil, err
	}

	type change struct {
		id, text int64
		idx      int
		orig, tr string
	}
	changes := []change{}
	books, added, updated, ready := 0, 0, 0, 0
	for _, row := range shelf {
		d, err := c.llDoc(row.TextID)
		if err != nil {
			return nil, err
		}
		if d == nil || textID == nil && !llLangMatches(d.Lang, lang) {
			continue
		}
		pos := row.SentenceID
		if upTo != nil {
			pos = *upTo
		}
		if pos <= 0 {
			pos = 20
		}
		segs, err := c.rows(`SELECT idx, COALESCE(original,'') AS original, COALESCE(translation,'') AS translation
			FROM segments WHERE text_id=? AND idx<=? ORDER BY idx LIMIT 400`, d.ID, pos)
		if err != nil {
			return nil, err
		}
		if len(segs) == 0 {
			continue
		}
		cur, err := c.rows(`SELECT id, segment_idx, original, translation FROM book_sentence_cards WHERE pilot_id=? AND lang=? AND text_id=?`, me.ID, lang, d.ID)
		if err != nil {
			return nil, err
		}
		existing := map[int]M{}
		for _, r := range cur {
			existing[integer(r["segment_idx"])] = r
		}
		had := false
		for _, s := range segs {
			orig, tr := llNorm(str(s["original"])), llNorm(str(s["translation"]))
			if len(strings.Fields(orig)) < 3 || rlen(orig) < 10 {
				continue
			}
			had = true
			idx := integer(s["idx"])
			if old := existing[idx]; old == nil {
				changes = append(changes, change{text: d.ID, idx: idx, orig: orig, tr: tr})
				added++
			} else {
				next := orS(tr, old["translation"])
				if orig != str(old["original"]) || next != str(old["translation"]) {
					changes = append(changes, change{id: int64(integer(old["id"])), orig: orig, tr: next})
					updated++
				}
			}
			if tr != "" {
				ready++
			}
		}
		if had {
			books++
		}
	}
	if len(changes) > 0 {
		tx, err := c.db().BeginTx(c, nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		now, day := nowStamp(), today()
		for _, ch := range changes {
			if ch.id == 0 {
				_, err = tx.ExecContext(c, `INSERT OR IGNORE INTO book_sentence_cards(pilot_id, lang, text_id, segment_idx, original, translation, due, interval, ease, reps, lapses, last_score, updated_at)
					VALUES(?,?,?,?,?,?,?,0,2.5,0,0,NULL,?)`, me.ID, lang, ch.text, ch.idx, ch.orig, ch.tr, day, now)
			} else {
				_, err = tx.ExecContext(c, `UPDATE book_sentence_cards SET original=?, translation=?, updated_at=? WHERE id=? AND pilot_id=?`,
					ch.orig, ch.tr, now, ch.id, me.ID)
			}
			if err != nil {
				return nil, err
			}
		}
		if err := tx.Commit(); err != nil {
			return nil, err
		}
	}
	return M{"books": books, "added": added, "updated": updated, "ready": ready}, nil
}

func llBookQueue(c *ctx) (any, error) {
	limit, err := c.llQRange("limit", 50, 1, 100)
	if err != nil {
		return nil, err
	}
	dueOnly := true
	if v, ok := c.r.URL.Query()["due_only"]; ok && len(v) > 0 {
		b, valid := llBool(v[0])
		if !valid {
			return nil, herr(422, "invalid due_only")
		}
		dueOnly = b
	}
	q := `SELECT ` + llBookCols + ` FROM book_sentence_cards WHERE pilot_id=? AND lang=? AND translation!=''`
	args := []any{c.pid(), llBookLang(c)}
	if _, ok := c.r.URL.Query()["text_id"]; ok {
		id, err := c.llQInt("text_id", 0)
		if err != nil {
			return nil, err
		}
		q += ` AND text_id=?`
		args = append(args, id)
	}
	if _, err := c.me(); err != nil {
		return nil, err
	}
	tail := ` ORDER BY due, segment_idx LIMIT ?`
	var rows []M
	if dueOnly {
		rows, err = c.rows(q+` AND substr(due,1,10)<=?`+tail, append(append([]any{}, args...), today(), limit)...)
		if err != nil {
			return nil, err
		}
	}
	if len(rows) == 0 {
		if rows, err = c.rows(q+tail, append(args, limit)...); err != nil {
			return nil, err
		}
	}
	titles := map[int64]string{}
	out := []M{}
	for _, r := range rows {
		tid := int64(integer(r["text_id"]))
		title, ok := titles[tid]
		if !ok {
			d, err := c.llDoc(tid)
			if err != nil {
				return nil, err
			}
			title = "#" + strconv.FormatInt(tid, 10)
			if d != nil {
				title = llTitle(d)
			}
			titles[tid] = title
		}
		var due any
		if s := llDay(r["due"]); s != "" {
			due = s
		}
		out = append(out, M{"id": r["id"], "text_id": tid, "title": title, "segment_idx": r["segment_idx"],
			"original": r["original"], "translation": r["translation"], "reps": integer(r["reps"]),
			"interval": integer(r["interval"]), "last_score": r["last_score"], "due": due})
	}
	return out, nil
}

func (c *ctx) llBookCard(id int) (M, error) {
	card, err := c.row(`SELECT `+llBookCols+` FROM book_sentence_cards WHERE id=? AND pilot_id=?`, id, c.pid())
	if err != nil {
		return nil, err
	}
	if card == nil {
		return nil, herr(404, "card not found")
	}
	return card, nil
}

// llBookStep применяет шаг SM-2 и сохраняет карточку.
func (c *ctx) llBookStep(card M, q int) (string, int, error) {
	q = clamp(q, 0, 5)
	reps, interval, lapses := integer(card["reps"]), integer(card["interval"]), integer(card["lapses"])
	ease := num(card["ease"])
	ef := ease
	if ef == 0 {
		ef = 2.5
	}
	if q < 3 {
		reps, interval, lapses = 0, 1, lapses+1
	} else {
		switch reps {
		case 0:
			interval = 1
		case 1:
			interval = 6
		default:
			interval = max(1, int(math.RoundToEven(float64(orInt(interval, 1))*ef)))
		}
		reps++
		d := float64(5 - q)
		ease = math.Max(1.3, roundN(ef+(0.1-d*(0.08+d*0.02)), 4))
	}
	due := addDays(today(), max(1, interval))
	err := c.exec(`UPDATE book_sentence_cards SET due=?, interval=?, ease=?, reps=?, lapses=?, last_score=?, updated_at=? WHERE id=? AND pilot_id=?`,
		due, interval, ease, reps, lapses, card["last_score"], nowStamp(), card["id"], c.pid())
	return due, interval, err
}

func llBookSpeech(c *ctx) (any, error) {
	b, err := c.llBody()
	if err != nil {
		return nil, err
	}
	id := b.int("card_id", 0, true)
	score := b.int("score", 0, false)
	alts := b.strs("alternatives")
	if b.err != nil {
		return nil, b.err
	}
	if _, err := c.me(); err != nil {
		return nil, err
	}
	card, err := c.llBookCard(id)
	if err != nil {
		return nil, err
	}
	var marks any
	heard := ""
	best := -1
	for _, a := range alts {
		if strings.TrimSpace(a) == "" {
			continue
		}
		if s, mk := speech.ScoreSentence(str(card["original"]), a, ""); s > best {
			best, marks, heard = s, marksJSON(mk), a
		}
	}
	if best >= 0 {
		score = best
	}
	score = clamp(score, 0, 100)
	card["last_score"] = score
	ok := score >= llFlipOK
	q := 1
	switch {
	case score >= 90:
		q = 5
	case score >= 75:
		q = 4
	case ok:
		q = 3
	}
	due, interval, err := c.llBookStep(card, q)
	if err != nil {
		return nil, err
	}
	verdict, tone := speech.Verdict(score)
	return M{"ok": ok, "card_id": card["id"], "score": score, "need": llFlipOK, "verdict": verdict, "tone": tone,
		"heard": heard, "marks": marks, "q": q, "xp": llPick(ok, 2, 0), "due": due, "interval": interval}, nil
}

func llBookGrade(c *ctx) (any, error) {
	b, err := c.llBody()
	if err != nil {
		return nil, err
	}
	id := b.int("card_id", 0, true)
	grade := b.int("grade", 0, true)
	if grade < 1 || grade > 5 {
		b.bad("grade")
	}
	if b.err != nil {
		return nil, b.err
	}
	if _, err := c.me(); err != nil {
		return nil, err
	}
	card, err := c.llBookCard(id)
	if err != nil {
		return nil, err
	}
	q := map[int]int{1: 1, 2: 3, 3: 4, 4: 5, 5: 5}[grade]
	due, interval, err := c.llBookStep(card, q)
	if err != nil {
		return nil, err
	}
	return M{"ok": true, "card_id": card["id"], "q": q, "xp": llPick(q >= 3, 2, 1), "due": due,
		"interval": interval, "repeat": q < 3}, nil
}
