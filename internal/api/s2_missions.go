package api

import (
	"database/sql"
	"errors"
	"sort"
	"strings"
)

func init() {
	on("GET", "/api/missions", s2ListMissions)
	on("GET", "/api/missions/drills", s2ListDrills)
	on("POST", "/api/missions/drills/{mission_id}/start", s2StartDrill)
	on("POST", "/api/missions/drills/{mission_id}/complete", s2CompleteDrill)
	on("GET", "/api/missions/key-errors", s2KeyErrorsRoute)
	on("POST", "/api/missions/repair/start", s2RepairStart)
	on("POST", "/api/missions/{mission_id}/claim", s2ClaimMission)
}

type s2Mission struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Done     bool   `json:"done"`
	Claimed  bool   `json:"claimed"`
	Progress int    `json:"progress"`
	Target   int    `json:"target"`
	RewardXP int    `json:"reward_xp"`
}

func s2MergeKeyStats(c *ctx, tx *sql.Tx, pid int64, stats map[string][]int) error {
	for key, pair := range stats {
		if key == "" || rlen(key) > 4 {
			continue
		}
		hits, errs := 0, 0
		if len(pair) > 0 {
			hits = pair[0]
		}
		if len(pair) > 1 {
			errs = pair[1]
		}
		if hits <= 0 && errs <= 0 {
			continue
		}
		if _, err := tx.ExecContext(c, `INSERT INTO pilot_key_stats(pilot_id, "key", hits, errors) VALUES(?,?,?,?)
			ON CONFLICT(pilot_id, "key") DO UPDATE SET hits=hits+excluded.hits, errors=errors+excluded.errors`,
			pid, key, hits, errs); err != nil {
			return err
		}
	}
	return nil
}

func s2Missions(c *ctx) ([]s2Mission, error) {
	p := c.opt()
	q := `SELECT COUNT(*) AS n, MAX(cpm) AS best FROM typing_sessions WHERE pilot_id IS NULL`
	var args []any
	xp := 0
	claimed := map[string]bool{}
	if p != nil {
		q, args, xp = `SELECT COUNT(*) AS n, MAX(cpm) AS best FROM typing_sessions WHERE pilot_id=?`, []any{p.ID}, p.XP
		ids, err := c.strs(`SELECT mission_id FROM mission_claims WHERE pilot_id=?`, p.ID)
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			claimed[id] = true
		}
	}
	r, err := c.row(q, args...)
	if err != nil {
		return nil, err
	}
	sessions, best := integer(r["n"]), num(r["best"])
	defs := []s2Mission{
		{ID: "m_first", Title: "Первый полёт", Progress: sessions, Target: 1, RewardXP: 10},
		{ID: "m_five", Title: "5 сессий набора", Progress: sessions, Target: 5, RewardXP: 25},
		{ID: "m_cpm150", Title: "CPM ≥ 150", Progress: b2i(best >= 150), Target: 1, RewardXP: 20},
		{ID: "m_xp100", Title: "Набрать 100 XP", Progress: min(xp, 100), Target: 100, RewardXP: 30},
		{ID: "m_twenty", Title: "20 сессий", Progress: sessions, Target: 20, RewardXP: 50},
	}
	for i := range defs {
		m := &defs[i]
		m.Done = m.Progress >= m.Target
		m.Claimed = claimed[m.ID]
		m.Progress = min(m.Progress, m.Target)
	}
	return defs, nil
}

func s2ListMissions(c *ctx) (any, error) { return s2Missions(c) }

func s2ClaimMission(c *ctx) (any, error) {
	p, err := c.me()
	if err != nil {
		return nil, err
	}
	ms, err := s2Missions(c)
	if err != nil {
		return nil, err
	}
	id := c.param("mission_id")
	for _, m := range ms {
		if m.ID != id {
			continue
		}
		if !m.Done {
			return nil, herr(400, "mission not complete")
		}
		if m.Claimed {
			return nil, herr(400, "already claimed")
		}
		xp := 0
		err := s2Tx(c, func(tx *sql.Tx) error {
			res, err := tx.ExecContext(c, `INSERT INTO mission_claims(pilot_id, mission_id, claimed_at) VALUES(?,?,?)
				ON CONFLICT(pilot_id, mission_id) DO NOTHING`, p.ID, id, nowStamp())
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n == 0 {
				return herr(400, "already claimed")
			}
			xp, err = s2AddXP(c, tx, p.ID, m.RewardXP)
			return err
		})
		if err != nil {
			return nil, err
		}
		return M{"ok": true, "reward_xp": m.RewardXP, "xp": xp}, nil
	}
	return nil, herr(404, "unknown mission")
}

type s2DrillOut struct {
	ID        string `json:"id"`
	Lang      string `json:"lang"`
	Num       int    `json:"num"`
	Title     string `json:"title"`
	Sector    string `json:"sector"`
	Keys      string `json:"keys"`
	New       string `json:"new"`
	Goal      int    `json:"goal"`
	Unlocked  bool   `json:"unlocked"`
	BestStars int    `json:"best_stars"`
	Attempts  int    `json:"attempts"`
}

func s2DrillsFor(c *ctx, lang string, unlockAll bool) ([]s2DrillOut, error) {
	lang = s2DrillLang(lang)
	progress := map[string][2]int{}
	pid := c.pid()
	if pid != 0 {
		rows, err := c.rows(`SELECT mission_id, best_stars, attempts FROM drill_progress WHERE pilot_id=?`, pid)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			if id := str(r["mission_id"]); strings.HasPrefix(id, lang+"-") {
				progress[id] = [2]int{integer(r["best_stars"]), integer(r["attempts"])}
			}
		}
	}
	all := unlockAll || c.isDev()
	out := []s2DrillOut{}
	for _, m := range s2Drills {
		if m.Lang != lang {
			continue
		}
		unlocked := m.Num == 1 || pid != 0 && progress[s2DrillID(lang, m.Num-1)][0] >= 1
		pr := progress[m.ID]
		out = append(out, s2DrillOut{m.ID, m.Lang, m.Num, m.Title, m.Sector, m.Keys, m.New, m.Goal, unlocked || all, pr[0], pr[1]})
	}
	return out, nil
}

func s2ListDrills(c *ctx) (any, error) {
	unlock, err := s2QueryBool(c, "unlock_all")
	if err != nil {
		return nil, err
	}
	return s2DrillsFor(c, c.qs("lang", "en"), unlock)
}

func s2OpenDrill(c *ctx, unlock bool) (*s2Drill, error) {
	m := s2DrillByID[c.param("mission_id")]
	if m == nil {
		return nil, herr(404, "unknown drill")
	}
	ds, err := s2DrillsFor(c, m.Lang, unlock)
	if err != nil {
		return nil, err
	}
	if !ds[m.Num-1].Unlocked {
		return nil, herr(403, "drill locked")
	}
	return m, nil
}

func s2StartDrill(c *ctx) (any, error) {
	unlock, err := s2QueryBool(c, "unlock_all")
	if err != nil {
		return nil, err
	}
	m, err := s2OpenDrill(c, unlock)
	if err != nil {
		return nil, err
	}
	return M{"mission_id": m.ID, "title": m.Title, "text": s2MissionText(m), "goal": m.Goal, "keys": m.Keys}, nil
}

func s2CompleteDrill(c *ctx) (any, error) {
	p, err := c.me()
	if err != nil {
		return nil, err
	}
	unlock, err := s2QueryBool(c, "unlock_all")
	if err != nil {
		return nil, err
	}
	f, err := s2Body(c)
	if err != nil {
		return nil, err
	}
	f.need("acc")
	f.need("cpm")
	acc, cpm := f.float("acc", 0), f.float("cpm", 0)
	chars := f.int("chars", 0)
	f.int("errors", 0)
	stats := f.keyStats("key_stats")
	if f.err != nil {
		return nil, f.err
	}
	m, err := s2OpenDrill(c, unlock)
	if err != nil {
		return nil, err
	}
	stars := s2Stars(acc, cpm, float64(m.Goal))
	gained, best, xp := 0, 0, 0
	err = s2Tx(c, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(c, `SELECT best_stars FROM drill_progress WHERE pilot_id=? AND mission_id=?`, p.ID, m.ID).Scan(&best)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			best = stars
			gained = s2StarsXP(stars, chars)
			_, err = tx.ExecContext(c, `INSERT INTO drill_progress(pilot_id, mission_id, best_stars, attempts, updated_at) VALUES(?,?,?,1,?)`,
				p.ID, m.ID, stars, nowStamp())
		case err == nil:
			if stars > best {
				gained = s2StarsXP(stars-best, chars)
				best = stars
			} else if stars > 0 {
				gained = max(1, s2StarsXP(stars, chars)/4)
			}
			_, err = tx.ExecContext(c, `UPDATE drill_progress SET best_stars=?, attempts=attempts+1, updated_at=? WHERE pilot_id=? AND mission_id=?`,
				best, nowStamp(), p.ID, m.ID)
		}
		if err != nil {
			return err
		}
		if err := s2MergeKeyStats(c, tx, p.ID, stats); err != nil {
			return err
		}
		xp, err = s2AddXP(c, tx, p.ID, gained)
		return err
	})
	if err != nil {
		return nil, err
	}
	var nextID, nextTitle any
	if n := s2DrillByID[s2DrillID(m.Lang, m.Num+1)]; n != nil {
		nextID, nextTitle = n.ID, n.Title
	}
	return M{"stars": stars, "best_stars": best, "xp_gained": gained, "xp": xp, "passed": stars > 0,
		"goal": m.Goal, "next_id": nextID, "next_title": nextTitle}, nil
}

type s2KeyError struct {
	Key    string  `json:"key"`
	Hits   int     `json:"hits"`
	Errors int     `json:"errors"`
	Rate   float64 `json:"rate"`
}

func s2KeyErrors(c *ctx, pid int64, limit int) ([]s2KeyError, error) {
	rows, err := c.rows(`SELECT "key", hits, errors FROM pilot_key_stats WHERE pilot_id=? ORDER BY id`, pid)
	if err != nil {
		return nil, err
	}
	out := []s2KeyError{}
	for _, r := range rows {
		hits, errs := integer(r["hits"]), integer(r["errors"])
		total := hits + errs
		if total < 3 {
			continue
		}
		out = append(out, s2KeyError{str(r["key"]), hits, errs, s2Round(float64(errs)/float64(total), 4)})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Rate != out[j].Rate {
			return out[i].Rate > out[j].Rate
		}
		return out[i].Errors > out[j].Errors
	})
	return out[:min(len(out), clamp(limit, 1, 48))], nil
}

func s2KeyErrorsRoute(c *ctx) (any, error) {
	p, err := c.me()
	if err != nil {
		return nil, err
	}
	limit, err := s2QueryInt(c, "limit", 24)
	if err != nil {
		return nil, err
	}
	return s2KeyErrors(c, p.ID, limit)
}

func s2RepairStart(c *ctx) (any, error) {
	p, err := c.me()
	if err != nil {
		return nil, err
	}
	f, err := s2Body(c)
	if err != nil {
		return nil, err
	}
	lang := s2DrillLang(f.str("lang", "en", 0, 0))
	weak := []string{}
	for _, v := range f.list("weak") {
		s, ok := v.(string)
		if !ok {
			f.bad("weak")
		}
		weak = append(weak, s)
	}
	if f.err != nil {
		return nil, f.err
	}
	if len(weak) == 0 {
		top, err := s2KeyErrors(c, p.ID, 6)
		if err != nil {
			return nil, err
		}
		for _, k := range top[:min(4, len(top))] {
			weak = append(weak, k.Key)
		}
	}
	return M{"mission_id": "repair", "title": "Repair", "text": s2RepairText(weak, lang), "goal": 100, "keys": strings.Join(weak, "")}, nil
}
