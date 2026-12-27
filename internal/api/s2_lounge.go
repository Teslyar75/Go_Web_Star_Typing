package api

import "database/sql"

func init() {
	on("POST", "/api/lounge/scores", s2PostScore)
	on("GET", "/api/lounge/scores", s2TopScores)
}

func s2PostScore(c *ctx) (any, error) {
	f, err := s2Body(c)
	if err != nil {
		return nil, err
	}
	game := f.str("game", "snake", 0, 32)
	f.need("score")
	score := f.intIn("score", 0, 0, 1_000_000)
	if f.err != nil {
		return nil, f.err
	}
	p := c.opt()
	var pid any
	callsign := "guest"
	if p != nil {
		pid, callsign = p.ID, p.Callsign
	}
	var id int64
	err = s2Tx(c, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(c, `INSERT INTO lounge_scores(pilot_id, callsign, game, score, created_at) VALUES(?,?,?,?,?)`,
			pid, callsign, game, score, nowStamp())
		if err != nil {
			return err
		}
		if id, err = res.LastInsertId(); err != nil {
			return err
		}
		if p != nil && score >= 30 {
			_, err = s2AddXP(c, tx, p.ID, max(1, score/25))
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return M{"id": id, "game": game, "score": score, "callsign": callsign}, nil
}

// s2TopScores — общая таблица рекордов всех пилотов.
func s2TopScores(c *ctx) (any, error) {
	limit, err := s2QueryInt(c, "limit", 20)
	if err != nil {
		return nil, err
	}
	q, args := `SELECT id, game, score, callsign FROM lounge_scores`, []any{}
	if game := c.q("game"); game != "" {
		q, args = q+` WHERE game=?`, append(args, game)
	}
	return c.rows(q+` ORDER BY score DESC, id LIMIT ?`, append(args, clamp(limit, 1, 50))...)
}
