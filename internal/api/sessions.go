package api

import (
	"database/sql"
	"net/http"
	"strconv"
	"strings"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/store"
)

func (a *API) serveSessions(w http.ResponseWriter, r *http.Request, p string) {
	rest := strings.TrimPrefix(strings.TrimPrefix(p, "/api/sessions"), "/")
	switch {
	case r.Method == http.MethodPost && rest == "":
		a.saveSession(w, r)
	case r.Method == http.MethodGet && rest == "":
		a.listSessions(w, r)
	case r.Method == http.MethodGet && rest == "summary":
		a.sessionSummary(w, r)
	case r.Method == http.MethodPost && rest == "reset":
		a.resetSessions(w, r)
	default:
		fail(w, http.StatusNotFound, "not found")
	}
}

func (a *API) saveSession(w http.ResponseWriter, r *http.Request) {
	p := a.requirePilot(w, r)
	if p == nil {
		return
	}
	var body struct {
		TextID     *int64           `json:"text_id"`
		Mode       string           `json:"mode"`
		Lang       string           `json:"lang"`
		Chars      int              `json:"chars"`
		Typed      int              `json:"typed"`
		Errors     int              `json:"errors"`
		Elapsed    float64          `json:"elapsed"`
		CPM        float64          `json:"cpm"`
		Acc        float64          `json:"acc"`
		Rhythm     float64          `json:"rhythm"`
		BestStreak int              `json:"best_streak"`
		KeyStats   map[string][]int `json:"key_stats"`
	}
	if err := readJSON(r, &body); err != nil {
		fail(w, http.StatusBadRequest, "bad json")
		return
	}
	if body.Mode == "" {
		body.Mode = "cargo"
	}
	if body.Lang == "" {
		body.Lang = "en"
	}
	row := &store.TypingSession{
		PilotID: sql.NullInt64{Int64: p.ID, Valid: true}, Mode: body.Mode, Lang: body.Lang,
		Chars: body.Chars, Typed: body.Typed, Errors: body.Errors, Elapsed: body.Elapsed,
		CPM: body.CPM, Acc: body.Acc, Rhythm: body.Rhythm, BestStreak: body.BestStreak,
	}
	if body.TextID != nil {
		row.TextID = sql.NullInt64{Int64: *body.TextID, Valid: true}
	}
	if err := a.DB.SaveSession(r.Context(), row); err != nil {
		fail(w, http.StatusInternalServerError, "db")
		return
	}
	c := &ctx{Context: r.Context(), a: a, w: w, r: r, pilot: p, loaded: true}
	if _, err := c.log(store.StudyEvent{
		Section: "typing", Lang: row.Lang, Ref: row.Mode,
		Score: store.Int(s2RoundInt(max(0, min(100, row.Acc)))), OK: store.Bool(row.Acc >= 95),
		Seconds: store.Float(max(0, min(6*3600, row.Elapsed))),
		EventID: store.RunID(row.Mode, row.Chars, row.Typed, row.Errors, row.CPM, row.Elapsed),
	}); err != nil {
		fail(w, http.StatusInternalServerError, "db")
		return
	}
	xp := store.XPForSession(body.Chars, body.Acc, body.CPM)
	_ = a.DB.AddXP(r.Context(), p.ID, xp)
	if len(body.KeyStats) > 0 {
		if err := s2Tx(c, func(tx *sql.Tx) error { return s2MergeKeyStats(c, tx, p.ID, body.KeyStats) }); err != nil {
			fail(w, http.StatusInternalServerError, "db")
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id": row.ID, "pilot_id": p.ID, "mode": row.Mode, "lang": row.Lang,
		"chars": row.Chars, "typed": row.Typed, "errors": row.Errors, "elapsed": row.Elapsed,
		"cpm": row.CPM, "acc": row.Acc,
	})
}

func (a *API) listSessions(w http.ResponseWriter, r *http.Request) {
	p := a.requirePilot(w, r)
	if p == nil {
		return
	}
	limit := 30
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			limit = n
		}
	}
	if limit < 1 {
		limit = 1
	}
	if limit > 100 {
		limit = 100
	}
	rows, err := a.DB.ListSessions(r.Context(), p.ID, limit)
	if err != nil {
		fail(w, http.StatusInternalServerError, "db")
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, s := range rows {
		item := map[string]any{
			"id": s.ID, "pilot_id": p.ID, "mode": s.Mode, "lang": s.Lang,
			"chars": s.Chars, "typed": s.Typed, "errors": s.Errors, "elapsed": s.Elapsed,
			"cpm": s.CPM, "acc": s.Acc,
		}
		out = append(out, item)
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *API) sessionSummary(w http.ResponseWriter, r *http.Request) {
	p := a.requirePilot(w, r)
	if p == nil {
		return
	}
	rows, err := a.DB.AllSessions(r.Context(), p.ID)
	if err != nil {
		fail(w, http.StatusInternalServerError, "db")
		return
	}
	var runs []store.TypingSession
	for _, s := range rows {
		if s.Typed > 0 || s.Chars > 0 {
			runs = append(runs, s)
		}
	}
	last10 := runs
	if len(last10) > 10 {
		last10 = last10[len(last10)-10:]
	}
	best, avgAcc, avgCPM, totalTime := 0.0, 0.0, 0.0, 0.0
	totalChars := 0
	for _, s := range runs {
		if s.CPM > best {
			best = s.CPM
		}
		totalTime += s.Elapsed
		totalChars += s.Chars
	}
	if n := len(last10); n > 0 {
		for _, s := range last10 {
			avgAcc += s.Acc
			avgCPM += s.CPM
		}
		avgAcc /= float64(n)
		avgCPM /= float64(n)
	}
	rank, _, hi := store.RankFor(p.XP)
	chart := runs
	if len(chart) > 30 {
		chart = chart[len(chart)-30:]
	}
	runsOut := make([]map[string]any, 0, len(chart))
	for _, s := range chart {
		runsOut = append(runsOut, map[string]any{
			"cpm": round1(s.CPM), "acc": round1(s.Acc), "chars": s.Chars, "elapsed": s.Elapsed,
		})
	}
	var xpNext any
	var xpToNext any
	if hi != nil {
		xpNext = *hi
		xpToNext = *hi - p.XP
	}
	var done, stars int
	if err := a.DB.SQL.QueryRowContext(r.Context(), `SELECT COALESCE(SUM(best_stars>0),0), COALESCE(SUM(best_stars),0)
		FROM drill_progress WHERE pilot_id=?`, p.ID).Scan(&done, &stars); err != nil {
		fail(w, http.StatusInternalServerError, "db")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"flights": len(runs), "total_time": round1(totalTime), "total_chars": totalChars,
		"best_cpm": round1(best), "avg_cpm_10": round1(avgCPM), "avg_acc_10": round1(avgAcc),
		"xp": p.XP, "rank": rank, "xp_next": xpNext, "xp_to_next": xpToNext,
		"missions_done": done, "missions_total": 20, "mission_stars": stars, "runs": runsOut,
	})
}

func (a *API) resetSessions(w http.ResponseWriter, r *http.Request) {
	p := a.requirePilot(w, r)
	if p == nil {
		return
	}
	if err := a.DB.ResetSessions(r.Context(), p.ID); err != nil {
		fail(w, http.StatusInternalServerError, "db")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func round1(v float64) float64 {
	return s2Round(v, 1)
}
