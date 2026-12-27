package api

import (
	"errors"
	"math"
	"strings"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/speech"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/store"
)

func init() {
	on("GET", "/api/english/book/hub", epBookHubRoute)
	on("POST", "/api/english/book/sync", epBookSyncRoute)
	on("GET", "/api/english/book/queue", epBookQueueRoute)
	on("POST", "/api/english/book/speech", epBookSpeechRoute)
	on("POST", "/api/english/book/grade", epBookGradeRoute)
}

const epBookOK = 60

func epBookNorm(s string) string { return strings.Join(strings.Fields(s), " ") }

func epLangMatches(doc, target string) bool {
	dl, tl := epLower(doc), epLower(orS(target, "en"))
	return dl == "" || dl == "und" || dl == tl || strings.HasPrefix(dl, tl+"-") || strings.HasPrefix(dl, tl+"_")
}

func (c *ctx) epShelf(textID *int) ([]store.PilotText, error) {
	rows, err := c.a.DB.ListShelf(c, c.pid())
	if err != nil {
		return nil, err
	}
	if textID != nil {
		var out []store.PilotText
		for _, r := range rows {
			if r.TextID == int64(*textID) {
				out = append(out, r)
			}
		}
		rows = out
	}
	return rows[:min(30, len(rows))], nil
}

func (c *ctx) epDoc(id int64) (*store.TextDoc, error) {
	d, err := c.a.DB.TextByID(c, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}
	return d, err
}

func epBookTitle(title string, id int64) string { return orS(title, "#"+str(id)) }

// epBookHub — book_cards.hub_summary.
func (c *ctx) epBookHub(lang string) ([]M, error) {
	shelf, err := c.epShelf(nil)
	if err != nil {
		return nil, err
	}
	cards, err := c.rows(`SELECT text_id, translation, due FROM book_sentence_cards WHERE pilot_id=? AND lang=?`, c.pid(), lang)
	if err != nil {
		return nil, err
	}
	day := today()
	stats := map[int64]*[3]int{}
	for _, cd := range cards {
		id := epID(cd["text_id"])
		st := stats[id]
		if st == nil {
			st = &[3]int{}
			stats[id] = st
		}
		st[0]++
		if strings.TrimSpace(str(cd["translation"])) != "" {
			st[1]++
			if cut(str(cd["due"]), 10) <= day {
				st[2]++
			}
		}
	}
	out := []M{}
	for _, p := range shelf {
		d, err := c.epDoc(p.TextID)
		if err != nil {
			return nil, err
		}
		if d == nil {
			continue
		}
		st := stats[d.ID]
		if st == nil {
			if !epLangMatches(d.Lang, lang) {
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
		out = append(out, M{"text_id": d.ID, "title": epBookTitle(d.Title, d.ID), "lang": orS(d.Lang, "und"),
			"segments": len(segs), "sentence_id": p.SentenceID, "chars": rlen(body), "words": len(strings.Fields(body)),
			"total": st[0], "ready": st[1], "due": st[2]})
	}
	return out, nil
}

// epBookSync — book_cards.sync_book_cards.
func (c *ctx) epBookSync(lang string, textID, upTo *int) (M, error) {
	shelf, err := c.epShelf(textID)
	if err != nil {
		return nil, err
	}
	books, added, updated, ready := 0, 0, 0, 0
	for _, p := range shelf {
		d, err := c.epDoc(p.TextID)
		if err != nil {
			return nil, err
		}
		if d == nil || textID == nil && !epLangMatches(d.Lang, lang) {
			continue
		}
		pos := p.SentenceID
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
		have, err := c.rows(`SELECT id, segment_idx, original, translation FROM book_sentence_cards WHERE pilot_id=? AND lang=? AND text_id=?`, c.pid(), lang, d.ID)
		if err != nil {
			return nil, err
		}
		existing := map[int]M{}
		for _, h := range have {
			existing[integer(h["segment_idx"])] = h
		}
		had := false
		for _, s := range segs {
			orig, tr := epBookNorm(str(s["original"])), epBookNorm(str(s["translation"]))
			if len(strings.Fields(orig)) < 3 || rlen(orig) < 10 {
				continue
			}
			had = true
			idx := integer(s["idx"])
			if cur := existing[idx]; cur == nil {
				err = c.exec(`INSERT OR IGNORE INTO book_sentence_cards(pilot_id, lang, text_id, segment_idx, original, translation, due, interval, ease, reps, lapses, last_score, updated_at)
					VALUES(?,?,?,?,?,?,?,0,2.5,0,0,NULL,?)`, c.pid(), lang, d.ID, idx, orig, tr, today(), nowStamp())
				added++
			} else {
				newTr := str(cur["translation"])
				if tr != "" {
					newTr = tr
				}
				if orig != str(cur["original"]) || newTr != str(cur["translation"]) {
					err = c.exec(`UPDATE book_sentence_cards SET original=?, translation=?, updated_at=? WHERE id=? AND pilot_id=?`,
						orig, newTr, nowStamp(), cur["id"], c.pid())
					updated++
				}
			}
			if err != nil {
				return nil, err
			}
			if tr != "" {
				ready++
			}
		}
		if had {
			books++
		}
	}
	return M{"books": books, "added": added, "updated": updated, "ready": ready}, nil
}

// epBookQueue — book_cards.build_queue.
func (c *ctx) epBookQueue(lang string, textID *int, dueOnly bool, limit int) ([]M, error) {
	limit = clamp(limit, 1, 100)
	load := func(due bool) ([]M, error) {
		q := `SELECT b.*, t.id AS tid, COALESCE(t.title,'') AS title FROM book_sentence_cards b LEFT JOIN texts t ON t.id=b.text_id
			WHERE b.pilot_id=? AND b.lang=? AND b.translation<>''`
		args := []any{c.pid(), lang}
		if textID != nil {
			q += ` AND b.text_id=?`
			args = append(args, *textID)
		}
		if due {
			q += ` AND substr(b.due,1,10)<=?`
			args = append(args, today())
		}
		return c.rows(q+` ORDER BY b.due, b.segment_idx LIMIT ?`, append(args, limit)...)
	}
	rows, err := load(dueOnly)
	if err == nil && len(rows) == 0 && dueOnly {
		rows, err = load(false)
	}
	if err != nil {
		return nil, err
	}
	out := []M{}
	for _, r := range rows {
		var due any
		if s := cut(str(r["due"]), 10); s != "" {
			due = s
		}
		out = append(out, M{"id": r["id"], "text_id": r["text_id"], "title": epBookTitle(str(r["title"]), epID(r["text_id"])),
			"segment_idx": r["segment_idx"], "original": r["original"], "translation": r["translation"],
			"reps": integer(r["reps"]), "interval": integer(r["interval"]), "last_score": r["last_score"], "due": due})
	}
	return out, nil
}

// epBookSM2 применяет шаг SM-2 и сохраняет карточку.
func (c *ctx) epBookSM2(card M, q int) (string, int, error) {
	q = clamp(q, 0, 5)
	reps, interval, lapses, ease := integer(card["reps"]), integer(card["interval"]), integer(card["lapses"]), num(card["ease"])
	if q < 3 {
		reps, interval, lapses = 0, 1, lapses+1
	} else {
		ef := ease
		if ef == 0 {
			ef = 2.5
		}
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

func (c *ctx) epBookCard(id int) (M, error) {
	card, err := c.row(`SELECT * FROM book_sentence_cards WHERE id=? AND pilot_id=?`, id, c.pid())
	if err == nil && card == nil {
		err = herr(404, "card not found")
	}
	return card, err
}

// epBookSpeech — book_cards.record_speech.
func (c *ctx) epBookSpeech(id, score int, alts []string) (M, error) {
	card, err := c.epBookCard(id)
	if err != nil {
		return nil, err
	}
	var marks any
	heard, best := "", -1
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
	ok := score >= epBookOK
	q := 1
	switch {
	case score >= 90:
		q = 5
	case score >= 75:
		q = 4
	case ok:
		q = 3
	}
	due, interval, err := c.epBookSM2(card, q)
	if err != nil {
		return nil, err
	}
	verdict, tone := speech.Verdict(score)
	return M{"ok": ok, "card_id": card["id"], "score": score, "need": epBookOK, "verdict": verdict, "tone": tone,
		"heard": heard, "marks": marks, "q": q, "xp": 2 * b2i(ok), "due": due, "interval": interval}, nil
}

// epBookGrade — book_cards.grade_card.
func (c *ctx) epBookGrade(id, grade int) (M, error) {
	card, err := c.epBookCard(id)
	if err != nil {
		return nil, err
	}
	q, found := map[int]int{1: 1, 2: 3, 3: 4, 4: 5}[grade]
	if !found {
		q = clamp(grade, 1, 5)
	}
	due, interval, err := c.epBookSM2(card, q)
	if err != nil {
		return nil, err
	}
	return M{"ok": true, "card_id": card["id"], "q": q, "xp": 1 + b2i(q >= 3), "due": due, "interval": interval, "repeat": q < 3}, nil
}

func epBookHubRoute(c *ctx) (any, error) {
	if _, err := c.me(); err != nil {
		return nil, err
	}
	return c.epBookHub("en")
}

func epBookSyncRoute(c *ctx) (any, error) {
	b, err := c.epBody()
	if err != nil {
		return nil, err
	}
	textID, upTo := b.optI("text_id", -epBig, epBig), b.optI("up_to_sentence_id", -epBig, epBig)
	if b.err != nil {
		return nil, b.err
	}
	p, err := c.me()
	if err != nil {
		return nil, err
	}
	if textID != nil {
		ok, err := c.a.DB.CanRead(c, p.ID, int64(*textID))
		if errors.Is(err, store.ErrNotFound) || err == nil && !ok {
			return nil, herr(404, "text not found")
		}
		if err != nil {
			return nil, err
		}
	}
	return c.epBookSync("en", textID, upTo)
}

func epBookQueueRoute(c *ctx) (any, error) {
	textID, err := c.epQOpt("text_id")
	if err != nil {
		return nil, err
	}
	dueOnly, err := c.epQBool("due_only", true)
	if err != nil {
		return nil, err
	}
	limit, err := c.epQInt("limit", 50)
	if err != nil {
		return nil, err
	}
	if limit < 1 || limit > 100 {
		return nil, herr(422, "invalid limit")
	}
	if _, err := c.me(); err != nil {
		return nil, err
	}
	return c.epBookQueue("en", textID, dueOnly, limit)
}

func epBookSpeechRoute(c *ctx) (any, error) {
	b, err := c.epBody()
	if err != nil {
		return nil, err
	}
	id, score := b.i("card_id", 0, true, -epBig, epBig), b.i("score", 0, false, -epBig, epBig)
	var alts []string
	for _, x := range b.list("alternatives", 0) {
		s, ok := x.(string)
		if !ok {
			b.bad("alternatives")
		}
		alts = append(alts, s)
	}
	if b.err != nil {
		return nil, b.err
	}
	if _, err := c.me(); err != nil {
		return nil, err
	}
	return c.epBookSpeech(id, score, alts)
}

func epBookGradeRoute(c *ctx) (any, error) {
	b, err := c.epBody()
	if err != nil {
		return nil, err
	}
	id, grade := b.i("card_id", 0, true, -epBig, epBig), b.i("grade", 0, true, 1, 5)
	if b.err != nil {
		return nil, b.err
	}
	if _, err := c.me(); err != nil {
		return nil, err
	}
	return c.epBookGrade(id, grade)
}
