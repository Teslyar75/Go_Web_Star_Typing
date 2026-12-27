package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/term"
)

func init() {
	on("GET", "/api/lounge/terminal/{kind}/state", s6TermState)
	on("GET", "/api/lounge/terminal/{kind}/reference", s6TermReference)
	on("POST", "/api/lounge/terminal/{kind}/exec", s6TermExec)
	on("POST", "/api/lounge/terminal/{kind}/reset", s6TermReset)
}

type s6TermContentUnavailable struct {
	kind, section string
}

func (e *s6TermContentUnavailable) Error() string {
	return e.kind + " trainer " + e.section + " are not seeded in the shared database"
}

func s6TermKind(c *ctx) (string, error) {
	k := strings.ToLower(strings.TrimSpace(c.param("kind")))
	if !term.ValidKinds[k] {
		return "", herr(404, "unknown terminal trainer: "+c.param("kind"))
	}
	return k, nil
}

func s6TermOwner(c *ctx) string {
	if p := c.opt(); p != nil {
		return term.OwnerKey(p.ID)
	}
	return term.OwnerKey(0)
}

func s6TermPilotID(c *ctx) int64 {
	if p := c.opt(); p != nil {
		return p.ID
	}
	return 0
}

func s6TermSeed(c *ctx, kind string) error {
	return s2SeedTrainer(c, kind)
}

func s6TermMissions(c *ctx, kind string) ([]M, error) {
	if err := s6TermSeed(c, kind); err != nil {
		return nil, err
	}
	rows, err := c.rows(`SELECT lesson_id, title_key, keys, body_json FROM content_lessons WHERE trainer=? ORDER BY order_no, lesson_id`, kind)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, &s6TermContentUnavailable{kind, "missions"}
	}
	xpTable := term.MissionXP[kind]
	missions := make([]M, len(rows))
	for i, r := range rows {
		body := s2LessonBody(r)
		id := str(body["id"])
		xp := 30
		if xpTable != nil {
			if v, ok := xpTable[id]; ok {
				xp = v
			}
		}
		if v, ok := body["xp"]; ok {
			if n, ok := s2Int(v); ok {
				xp = n
			}
		}
		body["xp"] = xp
		missions[i] = body
	}
	return missions, nil
}

func s6TermReferenceTopics(c *ctx, kind string) ([]M, error) {
	if err := s6TermSeed(c, kind); err != nil {
		return nil, err
	}
	rows, err := c.rows(`SELECT topic_id, title_key, blurb_key, theory_json, entries_json FROM content_references WHERE trainer=? ORDER BY order_no, topic_id`, kind)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, &s6TermContentUnavailable{kind, "references"}
	}
	topics := make([]M, len(rows))
	for i, r := range rows {
		topics[i] = M{
			"id": str(r["topic_id"]), "title": str(r["title_key"]), "blurb": str(r["blurb_key"]),
			"theory": s2Loads(str(r["theory_json"]), []any{}), "commands": s2Loads(str(r["entries_json"]), []any{}),
		}
	}
	return topics, nil
}

func s6TermWrapContent(err error) error {
	var u *s6TermContentUnavailable
	if errors.As(err, &u) {
		return herr(503, u.Error())
	}
	return err
}

func s6TermGetRow(c *ctx, ownerKey, kind string) (completedJSON, simJSON string, score int, err error) {
	err = c.db().QueryRowContext(c,
		`SELECT completed_json, sim_state_json, score FROM terminal_progress WHERE owner_key=? AND kind=?`,
		ownerKey, kind).Scan(&completedJSON, &simJSON, &score)
	if errors.Is(err, sql.ErrNoRows) {
		return "[]", "", 0, c.exec(
			`INSERT INTO terminal_progress(owner_key, kind, completed_json, sim_state_json, score) VALUES(?,?,?,?,?)`,
			ownerKey, kind, "[]", "", 0)
	}
	return
}

func s6CompletedList(raw string) []string {
	var v []any
	if json.Unmarshal([]byte(raw), &v) != nil {
		return nil
	}
	out := make([]string, 0, len(v))
	for _, x := range v {
		out = append(out, str(x))
	}
	return out
}

func s6TermStateBody(c *ctx, kind string) (M, error) {
	missions, err := s6TermMissions(c, kind)
	if err != nil {
		return nil, err
	}
	topics, err := s6TermReferenceTopics(c, kind)
	if err != nil {
		return nil, err
	}
	owner := s6TermOwner(c)
	completedJSON, simJSON, score, err := s6TermGetRow(c, owner, kind)
	if err != nil {
		return nil, err
	}
	doneSet := map[string]bool{}
	for _, id := range s6CompletedList(completedJSON) {
		doneSet[id] = true
	}
	sim := term.LoadSim(kind, simJSON)
	cwd, prompt := term.PromptFor(kind, sim)

	missionsOut := make([]M, len(missions))
	completedIDs := []string{}
	for i, m := range missions {
		id := str(m["id"])
		done := doneSet[id]
		if done {
			completedIDs = append(completedIDs, id)
		}
		missionsOut[i] = M{
			"id": m["id"], "title": m["title"], "subtitle": m["subtitle"],
			"desc": m["desc"], "hint": m["hint"], "expected": m["expected"],
			"xp": integer(m["xp"]), "done": done,
		}
	}
	refTopics := make([]map[string]any, len(topics))
	for i, t := range topics {
		refTopics[i] = map[string]any{
			"id": t["id"], "title": t["title"], "blurb": t["blurb"],
			"theory": t["theory"], "commands": t["commands"],
		}
	}
	out := M{
		"kind": kind, "title": term.TitleByKind[kind], "cwd": cwd, "prompt": prompt,
		"missions": missionsOut, "completed_ids": completedIDs, "score": score,
		"completions": term.CompletionsFromTopics(kind, refTopics),
	}
	term.DockerExtras(kind, sim, out)
	return out, nil
}

func s6TermState(c *ctx) (any, error) {
	kind, err := s6TermKind(c)
	if err != nil {
		return nil, err
	}
	out, err := s6TermStateBody(c, kind)
	return out, s6TermWrapContent(err)
}

func s6TermReference(c *ctx) (any, error) {
	kind, err := s6TermKind(c)
	if err != nil {
		return nil, err
	}
	topics, err := s6TermReferenceTopics(c, kind)
	if err != nil {
		return nil, s6TermWrapContent(err)
	}
	meta := term.RefByKind[kind]
	topicsOut := make([]M, len(topics))
	total, supported := 0, 0
	for i, tp := range topics {
		cmdsIn, _ := tp["commands"].([]any)
		cmdsOut := make([]M, 0, len(cmdsIn))
		for _, raw := range cmdsIn {
			cm, _ := raw.(map[string]any)
			if cm == nil {
				continue
			}
			cmd := str(cm["cmd"])
			example := cmd
			if ex := str(cm["example"]); ex != "" {
				example = ex
			}
			simFlag := truthy(cm["sim"])
			if simFlag {
				supported++
			}
			total++
			cmdsOut = append(cmdsOut, M{
				"cmd": cmd, "desc": str(cm["desc"]), "example": example, "sim": simFlag,
			})
		}
		topicsOut[i] = M{
			"id": tp["id"], "title": tp["title"], "blurb": tp["blurb"],
			"theory": tp["theory"], "commands": cmdsOut,
		}
	}
	return M{
		"kind": kind, "panel_title": meta.PanelTitle, "sim_hint": meta.SimHint, "real_hint": meta.RealHint,
		"total": total, "supported_count": supported, "topics": topicsOut,
	}, nil
}

func s6TermExec(c *ctx) (any, error) {
	kind, err := s6TermKind(c)
	if err != nil {
		return nil, err
	}
	missions, err := s6TermMissions(c, kind)
	if err != nil {
		return nil, s6TermWrapContent(err)
	}
	f, err := s2Body(c)
	if err != nil {
		return nil, err
	}
	cmd := strings.TrimSpace(f.str("cmd", "", 0, 8000))
	missionID := f.str("mission_id", "", 0, 32)

	owner := s6TermOwner(c)
	completedJSON, simJSON, score, err := s6TermGetRow(c, owner, kind)
	if err != nil {
		return nil, err
	}
	done := s6CompletedList(completedJSON)
	doneSet := map[string]bool{}
	for _, id := range done {
		doneSet[id] = true
	}
	sim := term.LoadSim(kind, simJSON)

	if cmd == "" {
		cwd, prompt := term.PromptFor(kind, sim)
		out := M{
			"output": "", "exit_code": 0, "cwd": cwd, "prompt": prompt,
			"solved": false, "solved_mission_id": nil, "xp_gained": 0,
			"completed_ids": done, "score": score,
		}
		term.DockerExtras(kind, sim, out)
		return out, nil
	}

	var output string
	var exitCode int
	switch kind {
	case "docker":
		output, exitCode = sim.(*term.DockerSim).Execute(cmd)
	default:
		output, exitCode = sim.(*term.FakeTerminal).Execute(cmd)
	}

	var target M
	if missionID != "" {
		for _, m := range missions {
			if str(m["id"]) == missionID {
				target = m
				break
			}
		}
	} else {
		for _, m := range missions {
			if !doneSet[str(m["id"])] {
				target = m
				break
			}
		}
	}

	solved := false
	var solvedID any
	xpGained := 0
	if target != nil {
		tid := str(target["id"])
		if term.CheckMission(kind, tid, sim, output) {
			solved = true
			solvedID = tid
			if !doneSet[tid] {
				done = append(done, tid)
				xpGained = integer(target["xp"])
				if xpGained == 0 {
					xpGained = 30
				}
				score += xpGained
				completedJSON = toJSON(done)
			}
		}
	}

	simJSON = term.DumpSim(kind, sim)
	if err := s6TermSave(c, owner, kind, completedJSON, simJSON, score); err != nil {
		return nil, err
	}

	if xpGained > 0 {
		if err := s6TermAward(c, kind, score, xpGained); err != nil {
			return nil, err
		}
	}

	cwd, prompt := term.PromptFor(kind, sim)
	out := M{
		"output": output, "exit_code": exitCode, "cwd": cwd, "prompt": prompt,
		"solved": solved, "solved_mission_id": solvedID, "xp_gained": xpGained,
		"completed_ids": done, "score": score,
	}
	term.DockerExtras(kind, sim, out)
	return out, nil
}

func s6TermSave(c *ctx, owner, kind, completedJSON, simJSON string, score int) error {
	_, err := c.db().ExecContext(c,
		`UPDATE terminal_progress SET completed_json=?, sim_state_json=?, score=?, updated_at=? WHERE owner_key=? AND kind=?`,
		completedJSON, simJSON, score, nowStamp(), owner, kind)
	return err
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
	kind, err := s6TermKind(c)
	if err != nil {
		return nil, err
	}
	f, err := s2Body(c)
	if err != nil {
		return nil, err
	}
	clear := f.bool("clear_progress", false)
	owner := s6TermOwner(c)
	completedJSON, _, score, err := s6TermGetRow(c, owner, kind)
	if err != nil {
		return nil, err
	}
	simJSON := ""
	if clear {
		completedJSON = "[]"
		score = 0
	}
	if err := s6TermSave(c, owner, kind, completedJSON, simJSON, score); err != nil {
		return nil, err
	}
	out, err := s6TermStateBody(c, kind)
	return out, s6TermWrapContent(err)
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
