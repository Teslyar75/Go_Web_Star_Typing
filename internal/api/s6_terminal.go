package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/termsim"
)

// Терминальные тренажёры Linux, Docker и PowerShell: стенд, миссии и подсказки.

func init() {
	on("GET", "/api/lounge/terminal/{kind}/state", s6TermState)
	on("GET", "/api/lounge/terminal/{kind}/reference", s6TermReference)
	on("POST", "/api/lounge/terminal/{kind}/exec", s6TermExec)
	on("POST", "/api/lounge/terminal/{kind}/mission", s6TermMission)
	on("POST", "/api/lounge/terminal/{kind}/hint", s6TermHint)
	on("POST", "/api/lounge/terminal/{kind}/reset", s6TermReset)
}

// s6Term — строка прогресса и восстановленный стенд.
type s6Term struct {
	c     *ctx
	kind  string
	owner string
	tr    *termsim.Trainer
	s     *termsim.Session
	done  []string
	score int
}

func s6TermOpen(c *ctx) (*s6Term, error) {
	kind := strings.ToLower(strings.TrimSpace(c.param("kind")))
	t := &s6Term{c: c, kind: kind, owner: "guest", tr: termsim.Get(kind)}
	if t.tr == nil {
		return nil, herr(404, "unknown terminal trainer: "+c.param("kind"))
	}
	if p := c.opt(); p != nil {
		t.owner = "pilot:" + str(p.ID)
	}
	var done, state string
	err := c.db().QueryRowContext(c, `SELECT completed_json, sim_state_json, score FROM terminal_progress WHERE owner_key=? AND kind=?`,
		t.owner, kind).Scan(&done, &state, &t.score)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	t.done = []string{}
	var list []any
	if json.Unmarshal([]byte(done), &list) == nil {
		for _, x := range list {
			t.done = append(t.done, str(x))
		}
	}
	t.s = termsim.Load(kind, state)
	return t, nil
}

func (t *s6Term) save() error {
	return t.c.exec(`INSERT INTO terminal_progress(owner_key, kind, completed_json, sim_state_json, score, updated_at) VALUES(?,?,?,?,?,?)
		ON CONFLICT(owner_key, kind) DO UPDATE SET completed_json=excluded.completed_json, sim_state_json=excluded.sim_state_json,
		score=excluded.score, updated_at=excluded.updated_at`, t.owner, t.kind, toJSON(t.done), t.s.Dump(), t.score, nowStamp())
}

func (t *s6Term) isDone(id string) bool {
	for _, x := range t.done {
		if x == id {
			return true
		}
	}
	return false
}

func (t *s6Term) state() M {
	cwd, prompt := t.s.Prompt()
	missions, ids := []M{}, []string{}
	for _, m := range t.tr.Missions {
		ok := t.isDone(m.ID)
		if ok {
			ids = append(ids, m.ID)
		}
		missions = append(missions, M{"id": m.ID, "title": m.Title, "subtitle": m.Subtitle, "desc": m.Desc, "hint": m.Hint,
			"tips": len(m.Tips), "xp": m.XP, "done": ok})
	}
	out := M{"kind": t.kind, "title": termsim.Titles[t.kind], "cwd": cwd, "prompt": prompt, "missions": missions,
		"completed_ids": ids, "score": t.score, "completions": t.tr.Completions(t.kind)}
	t.s.Extras(out)
	return out
}

func s6TermState(c *ctx) (any, error) {
	t, err := s6TermOpen(c)
	if err != nil {
		return nil, err
	}
	return t.state(), nil
}

func s6TermReference(c *ctx) (any, error) {
	kind := strings.ToLower(strings.TrimSpace(c.param("kind")))
	tr := termsim.Get(kind)
	if tr == nil {
		return nil, herr(404, "unknown terminal trainer: "+c.param("kind"))
	}
	total, supported := 0, 0
	for _, tp := range tr.Topics {
		for _, x := range tp.Commands {
			total++
			supported += b2i(x.Sim)
		}
	}
	return M{"kind": kind, "panel_title": tr.PanelTitle, "sim_hint": tr.SimHint, "real_hint": tr.RealHint,
		"total": total, "supported_count": supported, "topics": tr.Topics}, nil
}

func s6TermExec(c *ctx) (any, error) {
	t, err := s6TermOpen(c)
	if err != nil {
		return nil, err
	}
	f, err := s2Body(c)
	if err != nil {
		return nil, err
	}
	if f.m["mission_id"] == nil {
		delete(f.m, "mission_id")
	}
	cmd, id := strings.TrimSpace(f.str("cmd", "", 0, 1000)), f.str("mission_id", "", 0, 32)
	if f.err != nil {
		return nil, f.err
	}
	// Без номера миссии — песочница: команды выполняются, но ничего не засчитывается.
	m := t.tr.Find(id)
	if m != nil && t.s.Run.Mission != m.ID {
		t.s.Begin(m)
	}
	output, code := "", 0
	if cmd != "" {
		output, code = t.s.Sim.Execute(cmd)
	}
	solved, gained, note, after := false, 0, "", ""
	if m != nil && cmd != "" {
		if code == 0 {
			t.s.Run.Log = append(t.s.Run.Log, cmd)
		}
		if solved = m.Solved(t.kind, t.s.Sim, output, t.s.Run.Log); solved {
			after = m.After
			if !t.isDone(m.ID) {
				t.done = append(t.done, m.ID)
				gained = m.Reward(t.s.Run.Tips)
				t.score += gained
			}
			t.s.Run = termsim.Run{}
		} else {
			note = m.Note(t.s.Run.Log)
		}
	}
	if err := t.save(); err != nil {
		return nil, err
	}
	if gained > 0 {
		if err := s6TermAward(c, t.kind, t.score, gained); err != nil {
			return nil, err
		}
	}
	cwd, prompt := t.s.Prompt()
	out := M{"output": output, "exit_code": code, "cwd": cwd, "prompt": prompt, "solved": solved, "solved_mission_id": nil,
		"after": after, "note": note, "xp_gained": gained, "completed_ids": t.done, "score": t.score}
	if solved {
		out["solved_mission_id"] = m.ID
	}
	t.s.Extras(out)
	return out, nil
}

// s6TermTarget читает mission_id и находит миссию.
func s6TermTarget(c *ctx) (*s6Term, *termsim.Mission, error) {
	t, err := s6TermOpen(c)
	if err != nil {
		return nil, nil, err
	}
	f, err := s2Body(c)
	if err != nil {
		return nil, nil, err
	}
	f.need("mission_id")
	id := f.str("mission_id", "", 0, 32)
	if f.err != nil {
		return nil, nil, f.err
	}
	m := t.tr.Find(id)
	if m == nil {
		return nil, nil, herr(404, "unknown mission")
	}
	return t, m, nil
}

// s6TermMission открывает миссию: стенд готов ещё до первой команды.
func s6TermMission(c *ctx) (any, error) {
	t, m, err := s6TermTarget(c)
	if err != nil {
		return nil, err
	}
	t.s.Begin(m)
	cwd, prompt := t.s.Prompt()
	return M{"mission_id": m.ID, "cwd": cwd, "prompt": prompt}, t.save()
}

// s6TermHint отдаёт подсказки по одной, после последней — решение.
func s6TermHint(c *ctx) (any, error) {
	t, m, err := s6TermTarget(c)
	if err != nil {
		return nil, err
	}
	if t.s.Run.Mission != m.ID {
		t.s.Begin(m)
	}
	out := M{"n": len(m.Tips), "total": len(m.Tips), "tip": "", "solution": append([]string{}, m.Expected...)}
	if n := t.s.Run.Tips; n < len(m.Tips) {
		t.s.Run.Tips = n + 1
		out["n"], out["tip"], out["solution"] = n+1, m.Tips[n], []string{}
	} else {
		t.s.Run.Tips = termsim.Solution
	}
	return out, t.save()
}

func s6TermAward(c *ctx, kind string, terminalScore, xpGained int) error {
	p := c.opt()
	var pid any
	callsign := "guest"
	if p != nil {
		pid, callsign = p.ID, p.Callsign
	}
	return s2Tx(c, func(tx *sql.Tx) error {
		if p != nil {
			if _, err := s2AddXP(c, tx, p.ID, xpGained); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(c, `INSERT INTO lounge_scores(pilot_id, callsign, game, score, created_at) VALUES(?,?,?,?,?)`,
			pid, callsign, kind, terminalScore, nowStamp())
		return err
	})
}

func s6TermReset(c *ctx) (any, error) {
	t, err := s6TermOpen(c)
	if err != nil {
		return nil, err
	}
	f, err := s2Body(c)
	if err != nil {
		return nil, err
	}
	clear := f.bool("clear_progress", false)
	if f.err != nil {
		return nil, f.err
	}
	t.s = termsim.Load(t.kind, "")
	if clear {
		t.done, t.score = []string{}, 0
	}
	if err := t.save(); err != nil {
		return nil, err
	}
	return t.state(), nil
}

func (f *s2Form) bool(k string, def bool) bool {
	if !f.has(k) {
		return def
	}
	b, ok := s2Bool(f.m[k])
	if !ok {
		f.bad(k)
		return def
	}
	return b
}
