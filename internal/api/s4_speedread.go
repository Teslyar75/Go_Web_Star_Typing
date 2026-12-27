package api

import (
	"database/sql"
	"fmt"
	"time"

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
