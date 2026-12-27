package api

import (
	"database/sql"
	"encoding/json"
	"strings"
)

func init() {
	on("GET", "/api/portal/stats", s2PortalGet)
	on("POST", "/api/portal/started", s2PortalStarted)
	on("POST", "/api/portal/results", s2PortalResult)
	on("PUT", "/api/portal/mt-user", s2PortalUser)
	on("POST", "/api/portal/mt-sync", s2PortalSync)
}

const s2MaxResults = 5000

// s2PortalState — строка портала пилота; 0 — гость без входа.
func s2PortalState(c *ctx) (M, error) {
	pid := c.pid()
	if err := c.exec(`INSERT INTO portal_state(pilot_id, started, joined, mt_username, mt_profile, fetched_at, backoff_until, last_attempt)
		VALUES(?,0,?,'','',0,0,0) ON CONFLICT(pilot_id) DO NOTHING`, pid, unixNow()); err != nil {
		return nil, err
	}
	return c.row(`SELECT started, joined, mt_username, mt_profile, fetched_at, backoff_until, last_attempt FROM portal_state WHERE pilot_id=?`, pid)
}

func s2PortalStats(c *ctx, sync M) (M, error) {
	st, err := s2PortalState(c)
	if err != nil {
		return nil, err
	}
	name := ""
	if p := c.opt(); p != nil {
		name = or(p.DisplayName, p.Callsign)
	}
	rows, err := c.rows(`SELECT ts, mode, mode2, wpm, acc, time FROM portal_results WHERE pilot_id=? ORDER BY id`, c.pid())
	if err != nil {
		return nil, err
	}
	res := make([]s2Result, len(rows))
	for i, r := range rows {
		res[i] = s2Result{ts: num(r["ts"]), wpm: num(r["wpm"]), acc: num(r["acc"]), time: num(r["time"]),
			mode: str(r["mode"]), mode2: integer(r["mode2"])}
	}
	today := s2UTCDay(unixNow())
	var joined any
	if j := num(st["joined"]); j != 0 {
		joined = j
	}
	ours := s2SummarizeOurs(res, integer(st["started"]), name, joined, today)
	var mt M
	if raw := str(st["mt_profile"]); raw != "" {
		var prof any
		if json.Unmarshal([]byte(raw), &prof) == nil {
			if pm, ok := prof.(M); ok || !truthy(prof) {
				mt = s2SummarizeMT(pm)
			}
		}
	}
	var pace any
	if last := res[max(0, len(res)-10):]; len(last) > 0 {
		sum := 0.0
		for _, r := range last {
			sum += r.wpm
		}
		pace = s2RoundInt(sum / float64(len(last)))
	} else if mt != nil {
		sum, n := 0.0, 0
		for _, p := range mt["pbs"].([]M) {
			if w := num(p["wpm"]); w != 0 {
				sum += w
				n++
			}
		}
		if n > 0 {
			pace = s2RoundInt(sum / float64(n))
		}
	}
	var fetched, mtOut any
	if f := num(st["fetched_at"]); f != 0 {
		fetched = f
	}
	if mt != nil {
		mtOut = mt
	}
	if sync == nil {
		sync = M{}
	}
	return M{"mt_username": str(st["mt_username"]), "fetched_at": fetched, "ours": ours, "mt": mtOut,
		"merged": s2Merge(ours, mt, today), "average_pace": pace, "sync": sync}, nil
}

func s2PortalGet(c *ctx) (any, error) { return s2PortalStats(c, nil) }

func s2PortalStarted(c *ctx) (any, error) {
	if _, err := s2PortalState(c); err != nil {
		return nil, err
	}
	var n int
	err := c.db().QueryRowContext(c, `UPDATE portal_state SET started=started+1 WHERE pilot_id=? RETURNING started`, c.pid()).Scan(&n)
	if err != nil {
		return nil, err
	}
	return M{"started": n}, nil
}

func s2PortalResult(c *ctx) (any, error) {
	f, err := s2Body(c)
	if err != nil {
		return nil, err
	}
	mode := f.str("mode", "words", 0, 0)
	mode2 := f.int("mode2", 0)
	wpm := f.floatIn("wpm", 0, 0, 500)
	raw := f.floatIn("raw", 0, 0, 600)
	acc := f.floatIn("acc", 0, 0, 100)
	cons := f.floatIn("consistency", 0, 0, 100)
	secs := f.floatIn("time", 0, 0, 7200)
	chars := map[string]int{}
	for k, v := range f.dict("chars") {
		n, ok := s2Int(v)
		if !ok {
			f.bad("chars")
		}
		chars[k] = n
	}
	ts := 0.0
	if f.m["ts"] != nil {
		ts = f.float("ts", 0)
	}
	if f.err != nil {
		return nil, f.err
	}
	switch mode {
	case "time", "words", "quote", "zen", "custom":
	default:
		mode = "custom"
	}
	if ts == 0 {
		ts = unixNow()
	}
	if _, err := s2PortalState(c); err != nil {
		return nil, err
	}
	pid := c.pid()
	err = s2Tx(c, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(c, `INSERT INTO portal_results(pilot_id, ts, mode, mode2, wpm, raw, acc, consistency, time, chars, created_at)
			VALUES(?,?,?,?,?,?,?,?,?,?,?)`, pid, ts, mode, mode2, wpm, raw, acc, cons, secs, toJSON(chars), nowStamp()); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRowContext(c, `SELECT COUNT(*) FROM portal_results WHERE pilot_id=?`, pid).Scan(&n); err != nil {
			return err
		}
		if _, err := tx.ExecContext(c, `UPDATE portal_state SET started=MAX(started, ?) WHERE pilot_id=?`, n, pid); err != nil {
			return err
		}
		if n > s2MaxResults {
			_, err := tx.ExecContext(c, `DELETE FROM portal_results WHERE pilot_id=? AND id IN
				(SELECT id FROM portal_results WHERE pilot_id=? ORDER BY id LIMIT ?)`, pid, pid, n-s2MaxResults)
			return err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s2PortalStats(c, nil)
}

func s2PortalUser(c *ctx) (any, error) {
	f, err := s2Body(c)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(f.str("username", "", 0, 64))
	if f.err != nil {
		return nil, f.err
	}
	if _, err := s2PortalState(c); err != nil {
		return nil, err
	}
	if err := c.exec(`UPDATE portal_state SET mt_username=?, mt_profile='', fetched_at=0, last_attempt=0
		WHERE pilot_id=? AND mt_username<>?`, name, c.pid(), name); err != nil {
		return nil, err
	}
	return s2PortalStats(c, nil)
}

// s2PortalSync — не чаще раза в 5 минут; force обходит интервал, но не паузу после 429.
func s2PortalSync(c *ctx) (any, error) {
	force, err := s2QueryBool(c, "force")
	if err != nil {
		return nil, err
	}
	st, err := s2PortalState(c)
	if err != nil {
		return nil, err
	}
	pid, now := c.pid(), unixNow()
	user := str(st["mt_username"])
	if user == "" {
		return s2PortalStats(c, M{"status": "no_username"})
	}
	if until := num(st["backoff_until"]); now < until {
		return s2PortalStats(c, M{"status": "backoff", "retry_at": until})
	}
	if !force && now-max(num(st["fetched_at"]), num(st["last_attempt"])) < s2SyncInterval {
		return s2PortalStats(c, M{"status": "cached"})
	}
	if err := c.exec(`UPDATE portal_state SET last_attempt=? WHERE pilot_id=?`, now, pid); err != nil {
		return nil, err
	}
	prof, ferr := s2FetchProfile(c, user)
	if ferr != nil {
		if ferr.Error() == "rate_limit" {
			if err := c.exec(`UPDATE portal_state SET backoff_until=? WHERE pilot_id=?`, now+s2SyncBackoff, pid); err != nil {
				return nil, err
			}
		}
		return s2PortalStats(c, M{"status": "error", "error": ferr.Error()})
	}
	if err := c.exec(`UPDATE portal_state SET mt_profile=?, fetched_at=? WHERE pilot_id=? AND mt_username=?`,
		toJSON(prof), now, pid, user); err != nil {
		return nil, err
	}
	return s2PortalStats(c, M{"status": "ok"})
}
