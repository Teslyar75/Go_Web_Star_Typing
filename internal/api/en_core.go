package api

import (
	"errors"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/store"
)

func init() {
	const p = "/api/english"
	on("POST", p+"/seed", enSeedRoute)
	on("GET", p+"/words", enListWords)
	on("GET", p+"/warehouse", enWarehouseDue)
	on("POST", p+"/move", enMove)
	on("POST", p+"/from-book", enFromBook)
	on("GET", p+"/progress", func(c *ctx) (any, error) { return c.enProgress() })
	on("GET", p+"/word-of-day", enWordOfDay)
	on("GET", p+"/log", enLog)
	on("POST", p+"/review", enReview)
	on("POST", p+"/attempt", enAttempt)
	on("GET", p+"/asr/status", enASRStatus)
	on("POST", p+"/asr", enASR)
	on("GET", p+"/sets", enSets)
	on("GET", p+"/lookup", enLookup)
	on("GET", p+"/scan", enScan)
	on("GET", p+"/words/{word_id}", enGetWord)
	on("GET", p+"/set/{set_id}", enSetWords)
	on("POST", p+"/mark", enMark)
	on("POST", p+"/known", enKnown)
	on("POST", p+"/word/my-tr", enMyTr)
	on("POST", p+"/word/to-review", enToReview)
	on("GET", p+"/warehouse/cards", enWhCards)
	on("POST", p+"/warehouse/move", enWhMove)
	on("POST", p+"/warehouse/attempt", enWhAttempt)
	on("POST", p+"/warehouse/select", enWhSelect)
	on("POST", p+"/warehouse/quality", enWhQuality)
	on("POST", p+"/warehouse/quality/goal", enWhQualityGoal)
	on("POST", p+"/warehouse/goal", enWhGoal)
	on("POST", p+"/missions/start", enMissionStart)
	on("GET", p+"/lists", enLists)
	on("POST", p+"/lists", enCreateList)
	on("DELETE", p+"/lists/{list_id}", enDeleteList)
	on("GET", p+"/lists/{list_id}/words", enListItems)
	on("POST", p+"/lists/{list_id}/words", enAddListItem)
	on("DELETE", p+"/lists/{list_id}/words/{word_id}", enDropListItem)
	on("GET", p+"/journal", enJournal)
	on("GET", p+"/settings", func(c *ctx) (any, error) { return c.enSettings() })
	on("PUT", p+"/settings", enPutSettings)
}

// enIn — разбор тела запроса с проверками как у pydantic.
type enIn struct {
	m   M
	err error
}

func (c *ctx) enBody() (*enIn, error) {
	m, err := c.body()
	return &enIn{m: m}, err
}

func (b *enIn) bad(k string) {
	if b.err == nil {
		b.err = herr(422, "invalid "+k)
	}
}

func (b *enIn) has(k string) bool { return b.m[k] != nil }

func enParseInt(v any) (int, bool) {
	switch x := v.(type) {
	case float64:
		if x != math.Trunc(x) || math.Abs(x) > 1e15 {
			return 0, false
		}
		return int(x), true
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(x))
		return n, err == nil
	case bool:
		return b2i(x), true
	}
	return 0, false
}

func enParseFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f, err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
	}
	return 0, false
}

func enParseBool(v any) (bool, bool) {
	switch x := v.(type) {
	case bool:
		return x, true
	case float64:
		return x == 1, x == 0 || x == 1
	case string:
		switch strings.ToLower(x) {
		case "1", "true", "yes", "on", "t", "y":
			return true, true
		case "0", "false", "no", "off", "f", "n":
			return false, true
		}
	}
	return false, false
}

const enBig = 1 << 50

func (b *enIn) int(k string, def, lo, hi int) int {
	v, ok := b.m[k]
	if !ok {
		return def
	}
	n, ok := enParseInt(v)
	if !ok || n < lo || n > hi {
		b.bad(k)
		return def
	}
	return n
}

func (b *enIn) need(k string, lo, hi int) int {
	if _, ok := b.m[k]; !ok {
		b.bad(k)
		return 0
	}
	return b.int(k, 0, lo, hi)
}

func (b *enIn) id(k string) int64 { return int64(b.need(k, -enBig, enBig)) }

func (b *enIn) optInt(k string, def int) int { return b.int(k, def, -enBig, enBig) }

func (b *enIn) str(k, def string) string {
	v, ok := b.m[k]
	if !ok {
		return def
	}
	s, ok := v.(string)
	if !ok {
		b.bad(k)
		return def
	}
	return s
}

func (b *enIn) oneOf(k, def string, required bool, allowed ...string) string {
	if _, ok := b.m[k]; !ok && required {
		b.bad(k)
		return def
	}
	s := b.str(k, def)
	for _, a := range allowed {
		if s == a {
			return s
		}
	}
	b.bad(k)
	return def
}

func (b *enIn) bool(k string, def bool) bool {
	v, ok := b.m[k]
	if !ok {
		return def
	}
	r, ok := enParseBool(v)
	if !ok {
		b.bad(k)
		return def
	}
	return r
}

// enQInt — целое из query без границ.
func (c *ctx) enQInt(k string, def int) (int, error) { return c.qr(k, def, -enBig, enBig) }

func enID(m M) int64 { return int64(num(m["id"])) }

func (c *ctx) enNeedWord(id int64) (M, error) {
	w, err := c.enWord(id)
	if err == nil && w == nil {
		err = herr(404, "word not found")
	}
	return w, err
}

// enWordCard — слово и карточка пилота (создаётся при отсутствии).
func (c *ctx) enWordCard(id int64) (M, M, error) {
	w, err := c.enNeedWord(id)
	if err != nil {
		return nil, nil, err
	}
	card, err := c.enCard(id)
	return w, card, err
}

func enMarks(n int) string {
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

func enArgs(ids []int64) []any {
	out := make([]any, len(ids))
	for i, id := range ids {
		out[i] = id
	}
	return out
}

func (c *ctx) enIDs(q string, args ...any) ([]int64, error) {
	rs, err := c.rows(q, args...)
	out := make([]int64, 0, len(rs))
	for _, r := range rs {
		out = append(out, int64(num(r["id"])))
	}
	return out, err
}

// enWordsByIDs — слова по списку id в порядке id.
func (c *ctx) enWordsByIDs(ids []int64) ([]M, error) {
	if len(ids) == 0 {
		return []M{}, nil
	}
	return c.rows(`SELECT `+enWordCols+` FROM vocab_words WHERE id IN (`+enMarks(len(ids))+`) ORDER BY id`, enArgs(ids)...)
}

func (c *ctx) enCardsFor(words []M) (map[int64]M, error) {
	out := map[int64]M{}
	if len(words) == 0 {
		return out, nil
	}
	args := []any{c.pid()}
	for _, w := range words {
		args = append(args, enID(w))
	}
	rs, err := c.rows(`SELECT * FROM card_progress WHERE pilot_id=? AND word_id IN (`+enMarks(len(words))+`)`, args...)
	for _, r := range rs {
		out[int64(num(r["word_id"]))] = r
	}
	return out, err
}

// enRawWord — строка vocab_words как её отдаёт response_model эталона без serialize_word.
func enRawWord(w M) M {
	out := enWordOut(M{"id": w["id"], "word": w["word"], "translation": w["translation"], "example": w["example"]}, nil)
	out["slug"] = str(w["slug"])
	out["rank"] = integer(w["rank"])
	return out
}

func enRawWords(ws []M, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	out := make([]M, 0, len(ws))
	for _, w := range ws {
		out = append(out, enRawWord(w))
	}
	return out, nil
}

func enHasExamples(w M) bool {
	return len(arr(parseObj(str(w["meta"]))["sentences"])) > 0 || strings.TrimSpace(str(w["example"])) != ""
}

func enSeedRoute(c *ctx) (any, error) {
	limit, err := c.qr("limit", 20000, 1, 21000)
	if err != nil {
		return nil, err
	}
	batch, err := c.qr("batch", 400, 1, 2000)
	if err != nil {
		return nil, err
	}
	return c.seedVocab(limit, batch)
}

func enListWords(c *ctx) (any, error) {
	limit, err := c.enQInt("limit", 50)
	if err != nil {
		return nil, err
	}
	offset, err := c.enQInt("offset", 0)
	if err != nil {
		return nil, err
	}
	if err := c.ensureVocab(); err != nil {
		return nil, err
	}
	return enRawWords(c.rows(`SELECT `+enWordCols+` FROM vocab_words ORDER BY id LIMIT ? OFFSET ?`, clamp(limit, 1, 500), max(0, offset)))
}

func enWarehouseDue(c *ctx) (any, error) {
	limit, err := c.enQInt("limit", 20)
	if err != nil {
		return nil, err
	}
	if err := c.ensureVocab(); err != nil {
		return nil, err
	}
	limit = clamp(limit, 1, 100)
	pid := c.pid()
	var ids []int64
	switch bin := c.qs("bin", "due"); bin {
	case "favorite", "learned":
		ids, err = c.enIDs(`SELECT word_id AS id FROM card_progress WHERE pilot_id=? AND bin=? ORDER BY id LIMIT ?`, pid, bin, limit)
		if err != nil {
			return nil, err
		}
		return enRawWords(c.enWordsByIDs(ids))
	case "inbox":
		ids, err = c.enIDs(`SELECT word_id AS id FROM card_progress WHERE pilot_id=? AND bin='inbox' ORDER BY id LIMIT ?`, pid, limit)
	default:
		ids, err = c.enIDs(`SELECT word_id AS id FROM card_progress WHERE pilot_id=? AND substr(due,1,10)<=? AND bin!='learned' ORDER BY due, id LIMIT ?`, pid, today(), limit)
	}
	if err != nil {
		return nil, err
	}
	if len(ids) > 0 {
		return enRawWords(c.enWordsByIDs(ids))
	}
	return enRawWords(c.rows(`SELECT `+enWordCols+` FROM vocab_words WHERE id NOT IN (SELECT word_id FROM card_progress WHERE pilot_id=?) ORDER BY id LIMIT ?`, pid, limit))
}

func enMove(c *ctx) (any, error) {
	b, err := c.enBody()
	if err != nil {
		return nil, err
	}
	id := b.id("word_id")
	bin := b.oneOf("bin", "", true, "inbox", "favorite", "learned")
	if b.err != nil {
		return nil, b.err
	}
	_, card, err := c.enWordCard(id)
	if err != nil {
		return nil, err
	}
	card["bin"] = bin
	return M{"ok": true, "bin": bin}, c.saveCard(card)
}

var enBookToken = regexp.MustCompile(`[A-Za-z']{3,}`)

func enFromBook(c *ctx) (any, error) {
	b, err := c.enBody()
	if err != nil {
		return nil, err
	}
	textID := b.id("text_id")
	upTo := b.optInt("up_to_sentence_id", 50)
	limit := b.int("limit", 20, 1, 100)
	if b.err != nil {
		return nil, b.err
	}
	p, err := c.me()
	if err != nil {
		return nil, err
	}
	ok, err := c.a.DB.CanRead(c, p.ID, textID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	if !ok {
		return nil, herr(404, "text not found")
	}
	segs, err := c.rows(`SELECT original, translation FROM segments WHERE text_id=? AND idx<=? ORDER BY idx`, textID, upTo)
	if err != nil {
		return nil, err
	}
	added := 0
	ids := []int64{}
	for _, s := range segs {
		orig := str(s["original"])
		hint := cut(str(s["translation"]), 240)
		toks := enBookToken.FindAllString(orig, 4)
		for _, t := range toks {
			w := strings.ToLower(t)
			row, err := c.row(`SELECT id FROM vocab_words WHERE word=?`, w)
			if err != nil {
				return nil, err
			}
			if row == nil {
				res, err := c.db().ExecContext(c, `INSERT OR IGNORE INTO vocab_words(word, translation, example, slug, rank, meta) VALUES(?,?,?,'',0,'')`, w, hint, cut(orig, 400))
				if err != nil {
					return nil, err
				}
				n, _ := res.RowsAffected()
				added += int(n)
				if row, err = c.row(`SELECT id FROM vocab_words WHERE word=?`, w); err != nil {
					return nil, err
				}
			}
			ids = append(ids, enID(row))
			if len(ids) >= limit {
				break
			}
		}
		if len(ids) >= limit {
			break
		}
	}
	for _, id := range ids {
		if _, err := c.enCard(id); err != nil {
			return nil, err
		}
	}
	return M{"added_vocab": added, "cards": len(ids), "word_ids": ids}, nil
}

var enRanks = []struct {
	at   int
	name string
}{{0, "Кадет EN"}, {40, "Слушатель"}, {120, "Голос экипажа"}, {300, "Переводчик"}, {700, "Лингвист флота"}}

// enDayCounts — число записей таблицы по дням начиная с since.
func (c *ctx) enDayCounts(table, since string) (map[string]int, error) {
	rs, err := c.rows(`SELECT substr(created_at,1,10) AS d, COUNT(*) AS n FROM `+table+` WHERE pilot_id=? AND created_at>=? GROUP BY d`, c.pid(), since)
	out := map[string]int{}
	for _, r := range rs {
		out[str(r["d"])] = integer(r["n"])
	}
	return out, err
}

func (c *ctx) enProgress() (M, error) {
	day := today()
	s, err := c.row(`SELECT COALESCE(SUM(english_xp),0) AS xp,
		COALESCE(SUM(bin='favorite'),0) AS favorite, COALESCE(SUM(bin='learned'),0) AS learned,
		COALESCE(SUM(bin='inbox'),0) AS inbox,
		COALESCE(SUM(bin!='learned' AND substr(due,1,10)<=?),0) AS due
		FROM card_progress WHERE pilot_id=?`, day, c.pid())
	if err != nil {
		return nil, err
	}
	xp := integer(s["xp"])
	name, level, lo, hi := enRanks[0].name, 1, 0, 40
	var next any
	for i, r := range enRanks {
		if xp >= r.at {
			name, level, lo, hi, next = r.name, i+1, r.at, r.at+400, nil
			if i+1 < len(enRanks) {
				hi = enRanks[i+1].at
				next = hi
			}
		}
	}
	days, err := c.enDayCounts("english_review_log", addDays(day, -29))
	if err != nil {
		return nil, err
	}
	flags := make([]bool, 14)
	active := 0
	for i := range flags {
		flags[i] = days[addDays(day, i-13)] > 0
		active += b2i(flags[i])
	}
	streak := 0
	for i := 0; i < 30; i++ {
		if days[addDays(day, -i)] == 0 {
			if i == 0 {
				continue
			}
			break
		}
		streak++
	}
	total, err := c.count(`SELECT COUNT(*) FROM vocab_words`)
	return M{
		"xp": xp, "rank": name,
		// Эталон после цикла уровней отдаёт последний порог.
		"rank_threshold": enRanks[len(enRanks)-1].at, "next_threshold": next,
		"favorite": integer(s["favorite"]), "learned": integer(s["learned"]), "inbox": integer(s["inbox"]), "due": integer(s["due"]),
		"streak_days": streak, "best_streak": max(streak, active), "day_flags": flags,
		"daily_goal": 30, "xp_today": days[day] * 3, "new_available": 20,
		"level": level, "level_lo": lo, "level_hi": hi, "vocab_total": total,
	}, err
}

func enWordOfDay(c *ctx) (any, error) {
	if err := c.ensureVocab(); err != nil {
		return nil, err
	}
	n, err := c.count(`SELECT COUNT(*) FROM (SELECT id FROM vocab_words ORDER BY id LIMIT 500)`)
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return M{"id": 0, "word": "—", "translation": "", "example": "", "rank": 0, "pos": "—"}, nil
	}
	w, err := c.row(`SELECT id, word, translation, example FROM vocab_words ORDER BY id LIMIT 1 OFFSET ?`, ordinal(today())%n)
	if err != nil || w == nil {
		return nil, err
	}
	return M{"id": w["id"], "word": w["word"], "translation": w["translation"], "example": w["example"], "rank": w["id"], "pos": "NOUN"}, nil
}

func enLog(c *ctx) (any, error) {
	limit, err := c.enQInt("limit", 40)
	if err != nil {
		return nil, err
	}
	rs, err := c.rows(`SELECT l.id, l.word_id, l.grade, l.created_at, COALESCE(w.word,'?') AS word
		FROM english_review_log l LEFT JOIN vocab_words w ON w.id=l.word_id
		WHERE l.pilot_id=? ORDER BY l.id DESC LIMIT ?`, c.pid(), clamp(limit, 1, 100))
	if err != nil {
		return nil, err
	}
	out := make([]M, 0, len(rs))
	for _, r := range rs {
		out = append(out, M{"id": r["id"], "word_id": r["word_id"], "word": r["word"], "grade": r["grade"], "at": isoTime(r["created_at"])})
	}
	return out, nil
}

func enReview(c *ctx) (any, error) {
	b, err := c.enBody()
	if err != nil {
		return nil, err
	}
	id := b.id("word_id")
	grade := b.need("grade", 1, 4)
	if b.err != nil {
		return nil, b.err
	}
	w, card, err := c.enWordCard(id)
	if err != nil {
		return nil, err
	}
	ease, interval, reps := enSM2(num(card["ease"]), integer(card["interval"]), integer(card["reps"]), grade)
	due := addDays(today(), max(1, interval))
	gain := 1
	if grade >= 3 {
		gain = 3
	}
	xp := integer(card["english_xp"]) + gain
	card["ease"], card["interval"], card["reps"], card["due"], card["english_xp"] = ease, interval, reps, due, xp
	if grade >= 4 && reps >= 3 {
		card["bin"] = "learned"
		placeCard(card, "known")
	}
	if st := str(card["wh_state"]); interval >= 21 && st == "" && enHasExamples(w) {
		card["wh_state"] = "shelf"
	}
	if err := c.saveCard(card); err != nil {
		return nil, err
	}
	if err := c.addReview(id, grade); err != nil {
		return nil, err
	}
	if err := c.addPilotXP(2); err != nil {
		return nil, err
	}
	return M{"ease": ease, "interval": interval, "reps": reps, "due": due, "pilot_id": c.pid(), "english_xp": xp, "preview_days": interval}, nil
}

func enSpeechXP(score int) int {
	switch {
	case score >= 85:
		return 5
	case score >= 60:
		return 3
	}
	return 0
}

// enRecordSpeech — попытка речи и опыт за неё (_record_speech_attempt).
func (c *ctx) enRecordSpeech(wordID int64, mode string, score int, checked bool) (bool, int, error) {
	ok := score >= 60
	if _, err := c.addSpeech(wordID, mode, score, ok, nil, checked); err != nil {
		return false, 0, err
	}
	xp := enSpeechXP(score)
	if xp > 0 && wordID != 0 {
		if _, err := c.enCard(wordID); err != nil {
			return false, 0, err
		}
		if err := c.exec(`UPDATE card_progress SET english_xp=english_xp+? WHERE pilot_id=? AND word_id=?`, xp, c.pid(), wordID); err != nil {
			return false, 0, err
		}
	}
	return ok, xp, c.addPilotXP(xp)
}

func enAttempt(c *ctx) (any, error) {
	b, err := c.enBody()
	if err != nil {
		return nil, err
	}
	id := int64(b.optInt("word_id", 0))
	mode := b.oneOf("mode", "speaking", false, "speaking", "reading", "questions", "review")
	score := b.need("score", 0, 100)
	if b.err != nil {
		return nil, b.err
	}
	ok, xp, err := c.enRecordSpeech(id, mode, score, false)
	return M{"ok": ok, "score": score, "xp": xp}, err
}

func enPutSettings(c *ctx) (any, error) {
	b, err := c.enBody()
	if err != nil {
		return nil, err
	}
	data, err := c.enSettings()
	if err != nil {
		return nil, err
	}
	for k, def := range parseObj(enDefaults) {
		v := b.m[k]
		if v == nil {
			continue
		}
		var out any
		ok := false
		switch {
		case k == "tts_rate":
			out, ok = enParseFloat(v)
		case k == "current_set":
			out, ok = v.(string)
		default:
			if _, isBool := def.(bool); isBool {
				out, ok = enParseBool(v)
			} else {
				out, ok = enParseInt(v)
			}
		}
		if !ok {
			b.bad(k)
			return nil, b.err
		}
		data[k] = out
	}
	return data, c.saveEnSettings(data)
}

func enWeekday(day string) int {
	t, _ := time.Parse("2006-01-02", day)
	return (int(t.Weekday()) + 6) % 7
}
