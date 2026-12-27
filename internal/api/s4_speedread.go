package api

import (
	"database/sql"
	"fmt"
	"math/rand/v2"
	"strconv"
	"strings"
	"time"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/drills"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/store"
)

func init() {
	on("POST", "/api/speedread/results", s4SaveResult)
	on("GET", "/api/speedread/results", s4ListResults)
}

func s4SaveResult(c *ctx) (any, error) {
	p, err := c.me()
	if err != nil {
		return nil, err
	}
	f, err := s2Body(c)
	if err != nil {
		return nil, err
	}
	mode := cut(f.str("mode", "rsvp", 0, 32), 32)
	wpm := f.float("wpm", 0)
	words := f.int("words", 0)
	elapsed := f.float("elapsed", 0)
	score := f.float("score", 0)
	if f.err != nil {
		return nil, f.err
	}
	xp := 2
	if mode == "rsvp" {
		xp = 3
	}
	var id int64
	err = s2Tx(c, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(c, `INSERT INTO speed_results(pilot_id, mode, wpm, words, elapsed, score, created_at) VALUES(?,?,?,?,?,?,?)`,
			p.ID, mode, wpm, words, elapsed, score, nowStamp())
		if err != nil {
			return err
		}
		if id, err = res.LastInsertId(); err != nil {
			return err
		}
		_, err = s2AddXP(c, tx, p.ID, xp)
		return err
	})
	if err != nil {
		return nil, err
	}
	ms := time.Now().UTC().UnixMilli()
	_, _ = c.log(store.StudyEvent{
		EventID: fmt.Sprintf("sr:%d", ms),
		Section: "speedread",
		Ref:     mode,
		Seconds: store.Float(elapsed),
		At:      time.Now().UTC(),
	})
	return M{"id": id, "mode": mode, "wpm": wpm, "words": words, "elapsed": elapsed, "score": score}, nil
}

func s4ListResults(c *ctx) (any, error) {
	p, err := c.me()
	if err != nil {
		return nil, err
	}
	limit, err := s2QueryInt(c, "limit", 30)
	if err != nil {
		return nil, err
	}
	limit = clamp(limit, 1, 100)
	q := `SELECT id, mode, wpm, words, elapsed, score FROM speed_results WHERE pilot_id=?`
	args := []any{p.ID}
	if mode := c.q("mode"); mode != "" {
		q += ` AND mode=?`
		args = append(args, mode)
	}
	rows, err := c.rows(q+` ORDER BY id DESC LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	out := make([]M, 0, len(rows))
	for _, r := range rows {
		out = append(out, M{
			"id": integer(r["id"]), "mode": str(r["mode"]), "wpm": num(r["wpm"]),
			"words": integer(r["words"]), "elapsed": num(r["elapsed"]), "score": num(r["score"]),
		})
	}
	return out, nil
}

// ─── тренажёры: задания и подсчёт — internal/drills ───

// s4Grid — таблицы сохраняются под своими именами режимов.
var s4Grid = map[string]string{"schulte": "E-SHL", "gorbov": "E-GRB"}

func (c *ctx) s4History() (best, last map[string]float64, err error) {
	best, last = map[string]float64{}, map[string]float64{}
	if c.opt() == nil {
		return
	}
	rows, err := c.rows(`SELECT mode, MIN(score) AS low, MAX(score) AS high, MAX(created_at) AS at FROM speed_results WHERE pilot_id=? GROUP BY mode`, c.pid())
	if err != nil {
		return nil, nil, err
	}
	for _, r := range rows {
		mode := str(r["mode"])
		code, grid := s4Grid[mode]
		if !grid {
			code = mode
		}
		if drills.Kind(code) == "" {
			continue
		}
		if best[code] = num(r["high"]); grid || code == "E-FND" {
			best[code] = num(r["low"])
		}
		if t := store.ParseStamp(str(r["at"])); !t.IsZero() {
			last[code] = float64(t.Unix())
		}
	}
	return best, last, nil
}

// s4Book — текст книги, её язык и место чтения в словах; без доступа пусто.
func (c *ctx) s4Book(id int64) (text, lang string, place int, err error) {
	p := c.opt()
	if p == nil || id == 0 {
		return
	}
	if ok, err := c.a.DB.CanRead(c, p.ID, id); err != nil || !ok {
		return "", "", 0, err
	}
	doc, err := c.row(`SELECT lang FROM texts WHERE id=?`, id)
	if err != nil || doc == nil {
		return "", "", 0, err
	}
	if text, err = c.a.DB.RebuildOriginal(c, id); err != nil {
		return "", "", 0, err
	}
	pos, err := c.row(`SELECT sentence_id FROM pilot_texts WHERE pilot_id=? AND text_id=?`, p.ID, id)
	if err != nil {
		return "", "", 0, err
	}
	total, err := c.count(`SELECT COUNT(*) FROM segments WHERE text_id=?`, id)
	if err != nil {
		return "", "", 0, err
	}
	if pos != nil && total > 0 {
		place = int(min(1, num(pos["sentence_id"])/float64(total)) * float64(len(strings.Fields(text))))
	}
	lang, _, _ = strings.Cut(str(doc["lang"]), "-")
	return text, lang, place, nil
}

func s4Drill(c *ctx) (string, string, error) {
	code := c.param("code")
	kind := drills.Kind(code)
	if kind == "" || kind == "grid" {
		return "", "", herr(404, "drill not found")
	}
	return code, kind, nil
}

func init() {
	on("GET", "/api/speedread/drills", func(c *ctx) (any, error) {
		best, last, err := c.s4History()
		if err != nil {
			return nil, err
		}
		return drills.Catalog(best, last), nil
	})
	on("GET", "/api/speedread/drills/{code}", func(c *ctx) (any, error) {
		code, _, err := s4Drill(c)
		if err != nil {
			return nil, err
		}
		id, err := c.qr("text_id", 0, 0, 1<<31)
		if err != nil {
			return nil, err
		}
		wpm := 0.0
		if v := c.q("wpm"); v != "" {
			if wpm, err = strconv.ParseFloat(v, 64); err != nil || !(wpm >= 0 && wpm <= 2000) {
				return nil, herr(422, "invalid wpm")
			}
		}
		lang := c.qs("lang", "ru")
		if rlen(lang) > 8 {
			return nil, herr(422, "invalid lang")
		}
		text, book, place, err := c.s4Book(int64(id))
		if err != nil {
			return nil, err
		}
		if book != "" {
			lang = book
		}
		return drills.Make(code, text, lang, wpm, place, rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64()))), nil
	})
	on("POST", "/api/speedread/drills/{code}/finish", func(c *ctx) (any, error) {
		code, kind, err := s4Drill(c)
		if err != nil {
			return nil, err
		}
		f, err := s2Body(c)
		if err != nil {
			return nil, err
		}
		s := drills.Stats{Words: f.intIn("words", 0, 0, 2000), Right: f.intIn("right", 0, 0, 200), Total: f.intIn("total", 0, 0, 200),
			Pace: f.floatIn("pace", 0, 0, 2000), Level: f.intIn("level", -1, -1, 20), Found: f.intIn("found", 0, 0, 100), Errors: f.intIn("errors", 0, 0, 1000)}
		list, many := f.m["secs"].([]any)
		for _, x := range list {
			v, ok := s2Float(x)
			if !ok || v < 0 {
				return nil, herr(422, "invalid secs")
			}
			s.Secs = append(s.Secs, v)
		}
		if !many {
			s.Secs = []float64{max(0, f.float("secs", 0))}
		}
		if f.err != nil {
			return nil, f.err
		}
		if (kind == "read") != many || s.Right > s.Total || len(s.Secs) > 10 {
			return nil, herr(422, "bad stats")
		}
		if code == "E-TAC" && s.Level >= len(drills.Flash) || code == "E-PYR" && s.Level >= len(drills.Widths) {
			return nil, herr(422, "bad level")
		}
		res := drills.Finish(code, s)
		res["best"], res["record"], res["saved"] = nil, false, false
		p := c.opt()
		if p == nil {
			return res, nil
		}
		best, _, err := c.s4History()
		if err != nil {
			return nil, err
		}
		got := num(res["result"])
		if b, ok := best[code]; ok {
			res["best"], res["record"] = b, truthy(res["lower"]) && got < b || !truthy(res["lower"]) && got > b
		}
		sum := 0.0
		for _, x := range s.Secs {
			sum += x
		}
		if err := s2Tx(c, func(tx *sql.Tx) error {
			if _, err := tx.ExecContext(c, `INSERT INTO speed_results(pilot_id, mode, wpm, words, elapsed, score, created_at) VALUES(?,?,?,?,?,?,?)`,
				p.ID, code, num(res["wpm"]), s.Words, sum, got, nowStamp()); err != nil {
				return err
			}
			_, err := s2AddXP(c, tx, p.ID, 2)
			return err
		}); err != nil {
			return nil, err
		}
		res["saved"] = true
		return res, nil
	})
}
