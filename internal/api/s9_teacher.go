package api

import (
	"crypto/rand"
	"encoding/json"
	"strings"
	"time"
)

func init() {
	on("PATCH", "/api/teacher/pilots/{pilot_id}", s9TeacherFlag)
	on("GET", "/api/teacher/groups", s9TeacherGroups)
	on("POST", "/api/teacher/groups", s9TeacherGroupCreate)
	on("PATCH", "/api/teacher/groups/{group_id}", s9TeacherGroupRename)
	on("DELETE", "/api/teacher/groups/{group_id}", s9TeacherGroupDelete)
	on("GET", "/api/teacher/students", s9TeacherStudents)
	on("GET", "/api/teacher/groups/{group_id}/students", s9TeacherGroupStudents)
	on("POST", "/api/teacher/groups/{group_id}/members", s9TeacherAddMember)
	on("DELETE", "/api/teacher/groups/{group_id}/members/{pilot_id}", s9TeacherRemoveMember)
	on("POST", "/api/teacher/groups/{group_id}/code", s9TeacherNewCode)
	on("GET", "/api/teacher/mine", s9TeacherMine)
	on("POST", "/api/teacher/groups/{group_id}/share", s9TeacherShare)
	on("POST", "/api/teacher/join", s9TeacherJoin)
	on("POST", "/api/teacher/groups/{group_id}/leave", s9TeacherLeave)
	on("GET", "/api/teacher/tasks", s9TeacherTasks)
	on("GET", "/api/teacher/coverage", s9TeacherCoverage)
	on("GET", "/api/teacher/overview", s9TeacherOverview)
	on("POST", "/api/teacher/groups/{group_id}/assign", s9TeacherAssign)
	on("PATCH", "/api/teacher/batches/{batch}", s9TeacherBatchEdit)
	on("DELETE", "/api/teacher/batches/{batch}", s9TeacherBatchDelete)
	on("POST", "/api/teacher/tasks/{task_id}/review", s9TeacherReview)
	on("GET", "/api/teacher/attention", s9TeacherAttention)
	on("GET", "/api/teacher/groups/{group_id}/table", s9TeacherTable)
	on("GET", "/api/teacher/batches/{batch}/report", s9TeacherBatchReport)
	on("GET", "/api/teacher/students/{pilot_id}/report", s9TeacherStudentReport)
	on("GET", "/api/teacher/tasks/{task_id}", s9TeacherTask)
	on("POST", "/api/teacher/students/{pilot_id}/extra", s9TeacherExtra)
	on("GET", "/api/teacher/pick", s9TeacherPick)
	on("POST", "/api/teacher/pick", s9TeacherPickWords)
	on("GET", "/api/teacher/digest", s9TeacherDigestGet)
	on("PUT", "/api/teacher/digest", s9TeacherDigestPut)
	on("GET", "/api/teacher/digest/preview", s9TeacherDigestPreview)
}

func (c *ctx) requireTeacher() error {
	p, err := c.me()
	if err != nil {
		return err
	}
	if !p.IsTeacher && !c.isDeveloper() {
		return herr(403, "teacher access required")
	}
	return nil
}

func (c *ctx) ownedGroup() (M, error) {
	if err := c.requireTeacher(); err != nil {
		return nil, err
	}
	id, err := c.paramInt("group_id")
	if err != nil {
		return nil, err
	}
	g, err := c.row(`SELECT * FROM teacher_groups WHERE id=? AND teacher_id=?`, id, c.pid())
	if err != nil {
		return nil, err
	}
	if g == nil {
		return nil, herr(404, "group not found")
	}
	return g, nil
}

func (c *ctx) groupStudentIDs(gid int64) ([]int64, error) {
	rows, err := c.rows(`SELECT pilot_id FROM teacher_group_members WHERE group_id=? ORDER BY id`, gid)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for _, r := range rows {
		ids = append(ids, int64(integer(r["pilot_id"])))
	}
	return ids, nil
}

func (c *ctx) teacherStudentIDs() ([]int64, error) {
	rows, err := c.rows(`SELECT DISTINCT m.pilot_id FROM teacher_group_members m JOIN teacher_groups g ON g.id=m.group_id WHERE g.teacher_id=?`, c.pid())
	if err != nil {
		return nil, err
	}
	var ids []int64
	for _, r := range rows {
		ids = append(ids, int64(integer(r["pilot_id"])))
	}
	return ids, nil
}

func studentRow(p M) M {
	return M{"id": p["id"], "callsign": p["callsign"], "display_name": orEmpty(p["display_name"], str(p["callsign"])), "xp": integer(p["xp"])}
}

func (c *ctx) studentsForIDs(ids []int64) ([]M, error) {
	out := []M{}
	for _, id := range ids {
		p, err := c.row(`SELECT id, callsign, display_name, xp FROM pilots WHERE id=?`, id)
		if err != nil {
			return nil, err
		}
		if p != nil {
			out = append(out, studentRow(p))
		}
	}
	return out, nil
}

func (c *ctx) groupCard(g M) (M, error) {
	n, err := c.count(`SELECT COUNT(*) FROM teacher_group_members WHERE group_id=?`, g["id"])
	if err != nil {
		return nil, err
	}
	ids, err := c.groupStudentIDs(int64(integer(g["id"])))
	if err != nil {
		return nil, err
	}
	tasks := 0
	if len(ids) > 0 {
		for _, sid := range ids {
			k, err := c.count(`SELECT COUNT(*) FROM practice_tasks WHERE creator_id=? AND pilot_id=?`, c.pid(), sid)
			if err != nil {
				return nil, err
			}
			tasks += k
		}
	}
	return M{"id": g["id"], "name": g["name"], "join_code": orEmpty(g["join_code"], ""), "student_count": n, "task_count": tasks}, nil
}

func newJoinCode() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	out := make([]byte, 8)
	for i := 0; i < 8; i++ {
		out[i] = codeChars[int(b[i])%len(codeChars)]
	}
	return string(out)
}

func (c *ctx) giveCurrent(gid, pilotID int64) error {
	today := today()
	rows, err := c.rows(`SELECT * FROM practice_tasks WHERE group_id=? AND batch!='' ORDER BY id`, gid)
	if err != nil {
		return err
	}
	have := map[string]bool{}
	mine, _ := c.rows(`SELECT batch FROM practice_tasks WHERE group_id=? AND pilot_id=?`, gid, pilotID)
	for _, r := range mine {
		have[str(r["batch"])] = true
	}
	for _, t := range rows {
		batch := str(t["batch"])
		if have[batch] || strings.HasPrefix(batch, "~") || (str(t["deadline"]) != "" && str(t["deadline"]) < today) {
			continue
		}
		have[batch] = true
		_, _ = c.insert(`INSERT INTO practice_tasks(creator_id, pilot_id, title, note, set_id, goal, deadline, word_ids, items, created_at, lang, group_id, batch, review, review_note, kind)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,'','',?)`,
			t["creator_id"], pilotID, t["title"], t["note"], t["set_id"], t["goal"], t["deadline"], t["word_ids"], t["items"], nowStamp(), t["lang"], gid, batch, orEmpty(t["kind"], "homework"))
	}
	return nil
}

func s9TeacherFlag(c *ctx) (any, error) {
	if _, err := c.me(); err != nil {
		return nil, err
	}
	if !c.isDeveloper() {
		return nil, herr(403, "developer access required")
	}
	id, err := c.paramInt("pilot_id")
	if err != nil {
		return nil, err
	}
	p, err := c.a.DB.PilotByID(c, id)
	if err != nil || p == nil {
		return nil, herr(404, "pilot not found")
	}
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	if err := c.exec(`UPDATE pilots SET is_teacher=? WHERE id=?`, b2i(truthy(b["is_teacher"])), id); err != nil {
		return nil, err
	}
	return M{"id": p.ID, "callsign": p.Callsign, "is_teacher": truthy(b["is_teacher"]) || c.isDeveloper()}, nil
}

func s9TeacherGroups(c *ctx) (any, error) {
	if err := c.requireTeacher(); err != nil {
		return nil, err
	}
	rows, err := c.rows(`SELECT * FROM teacher_groups WHERE teacher_id=? ORDER BY created_at, id`, c.pid())
	if err != nil {
		return nil, err
	}
	out := []M{}
	for _, g := range rows {
		card, err := c.groupCard(g)
		if err != nil {
			return nil, err
		}
		out = append(out, card)
	}
	return M{"groups": out}, nil
}

func s9TeacherGroupCreate(c *ctx) (any, error) {
	if err := c.requireTeacher(); err != nil {
		return nil, err
	}
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(str(b["name"]))
	if name == "" {
		return nil, herr(400, "name required")
	}
	id, err := c.insert(`INSERT INTO teacher_groups(teacher_id, name, join_code, created_at) VALUES(?,?,?,?)`, c.pid(), cut(name, 128), "", nowStamp())
	if err != nil {
		return nil, err
	}
	g, _ := c.row(`SELECT * FROM teacher_groups WHERE id=?`, id)
	return c.groupCard(g)
}

func s9TeacherGroupRename(c *ctx) (any, error) {
	g, err := c.ownedGroup()
	if err != nil {
		return nil, err
	}
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(str(b["name"]))
	if name == "" {
		return nil, herr(400, "name required")
	}
	if err := c.exec(`UPDATE teacher_groups SET name=? WHERE id=? AND teacher_id=?`, cut(name, 128), g["id"], c.pid()); err != nil {
		return nil, err
	}
	g["name"] = cut(name, 128)
	return c.groupCard(g)
}

func s9TeacherGroupDelete(c *ctx) (any, error) {
	g, err := c.ownedGroup()
	if err != nil {
		return nil, err
	}
	_ = c.exec(`DELETE FROM teacher_group_members WHERE group_id=?`, g["id"])
	_ = c.exec(`DELETE FROM teacher_groups WHERE id=? AND teacher_id=?`, g["id"], c.pid())
	return M{"ok": true}, nil
}

func s9TeacherStudents(c *ctx) (any, error) {
	if err := c.requireTeacher(); err != nil {
		return nil, err
	}
	ids, err := c.teacherStudentIDs()
	if err != nil {
		return nil, err
	}
	st, err := c.studentsForIDs(ids)
	if err != nil {
		return nil, err
	}
	return M{"students": st}, nil
}

func s9TeacherGroupStudents(c *ctx) (any, error) {
	g, err := c.ownedGroup()
	if err != nil {
		return nil, err
	}
	ids, err := c.groupStudentIDs(int64(integer(g["id"])))
	if err != nil {
		return nil, err
	}
	st, err := c.studentsForIDs(ids)
	if err != nil {
		return nil, err
	}
	return M{"students": st}, nil
}

func s9TeacherAddMember(c *ctx) (any, error) {
	g, err := c.ownedGroup()
	if err != nil {
		return nil, err
	}
	if c.a.Public {
		return nil, herr(403, M{"code": "use_join_code"})
	}
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	sid := int64(integer(b["pilot_id"]))
	p, err := c.a.DB.PilotByID(c, sid)
	if err != nil || p == nil {
		return nil, herr(404, "pilot not found")
	}
	row, _ := c.row(`SELECT id FROM teacher_group_members WHERE group_id=? AND pilot_id=?`, g["id"], sid)
	if row == nil {
		_, _ = c.insert(`INSERT INTO teacher_group_members(group_id, pilot_id, share_activity) VALUES(?,?,0)`, g["id"], sid)
		_ = c.giveCurrent(int64(integer(g["id"])), sid)
	}
	ids, _ := c.groupStudentIDs(int64(integer(g["id"])))
	st, _ := c.studentsForIDs(ids)
	return M{"ok": true, "students": st}, nil
}

func s9TeacherRemoveMember(c *ctx) (any, error) {
	g, err := c.ownedGroup()
	if err != nil {
		return nil, err
	}
	pid, err := c.paramInt("pilot_id")
	if err != nil {
		return nil, err
	}
	_ = c.exec(`DELETE FROM teacher_group_members WHERE group_id=? AND pilot_id=?`, g["id"], pid)
	return M{"ok": true}, nil
}

func s9TeacherNewCode(c *ctx) (any, error) {
	g, err := c.ownedGroup()
	if err != nil {
		return nil, err
	}
	code := ""
	for code == "" {
		cand := newJoinCode()
		row, _ := c.row(`SELECT id FROM teacher_groups WHERE join_code=?`, cand)
		if row == nil {
			code = cand
		}
	}
	_ = c.exec(`UPDATE teacher_groups SET join_code=? WHERE id=?`, code, g["id"])
	return M{"join_code": code}, nil
}

func (c *ctx) joinView(g M) M {
	p, _ := c.row(`SELECT display_name, callsign FROM pilots WHERE id=?`, g["teacher_id"])
	teacher := ""
	if p != nil {
		teacher = orEmpty(p["display_name"], str(p["callsign"]))
	}
	return M{"id": g["id"], "name": g["name"], "teacher": teacher}
}

func s9TeacherMine(c *ctx) (any, error) {
	if _, err := c.me(); err != nil {
		return nil, err
	}
	rows, err := c.rows(`SELECT g.*, m.share_activity FROM teacher_groups g JOIN teacher_group_members m ON m.group_id=g.id WHERE m.pilot_id=? ORDER BY g.id`, c.pid())
	if err != nil {
		return nil, err
	}
	out := []M{}
	for _, g := range rows {
		v := c.joinView(g)
		v["share_activity"] = truthy(g["share_activity"])
		out = append(out, v)
	}
	return M{"groups": out}, nil
}

func s9TeacherShare(c *ctx) (any, error) {
	if _, err := c.me(); err != nil {
		return nil, err
	}
	gid, err := c.paramInt("group_id")
	if err != nil {
		return nil, err
	}
	row, err := c.row(`SELECT id FROM teacher_group_members WHERE group_id=? AND pilot_id=?`, gid, c.pid())
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, herr(404, "group not found")
	}
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	_ = c.exec(`UPDATE teacher_group_members SET share_activity=? WHERE group_id=? AND pilot_id=?`, b2i(truthy(b["on"])), gid, c.pid())
	return M{"share_activity": truthy(b["on"])}, nil
}

func s9TeacherJoin(c *ctx) (any, error) {
	p, err := c.me()
	if err != nil {
		return nil, err
	}
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	code := cleanCode(str(b["code"]))
	g, err := c.row(`SELECT * FROM teacher_groups WHERE join_code=?`, code)
	if err != nil {
		return nil, err
	}
	if g == nil || code == "" {
		return nil, herr(404, M{"code": "bad_code"})
	}
	if int64(integer(g["teacher_id"])) == p.ID {
		return nil, herr(400, M{"code": "own_group"})
	}
	if p.IsGuest {
		return nil, herr(403, M{"code": "guest"})
	}
	row, _ := c.row(`SELECT id FROM teacher_group_members WHERE group_id=? AND pilot_id=?`, g["id"], p.ID)
	joined := row != nil
	if truthy(b["agree"]) && !joined {
		_, _ = c.insert(`INSERT INTO teacher_group_members(group_id, pilot_id, share_activity) VALUES(?,?,0)`, g["id"], p.ID)
		_ = c.giveCurrent(int64(integer(g["id"])), p.ID)
		joined = true
	}
	v := c.joinView(g)
	v["joined"] = joined
	return v, nil
}

func s9TeacherLeave(c *ctx) (any, error) {
	if _, err := c.me(); err != nil {
		return nil, err
	}
	gid, err := c.paramInt("group_id")
	if err != nil {
		return nil, err
	}
	_ = c.exec(`DELETE FROM teacher_group_members WHERE group_id=? AND pilot_id=?`, gid, c.pid())
	return M{"ok": true}, nil
}

func (c *ctx) teacherTaskRows(groupID int64) ([]M, error) {
	ids, err := c.teacherStudentIDs()
	if err != nil {
		return nil, err
	}
	if groupID != 0 {
		g, err := c.row(`SELECT * FROM teacher_groups WHERE id=? AND teacher_id=?`, groupID, c.pid())
		if err != nil {
			return nil, err
		}
		if g == nil {
			return nil, herr(404, "group not found")
		}
		gids, err := c.groupStudentIDs(groupID)
		if err != nil {
			return nil, err
		}
		allow := map[int64]bool{}
		for _, id := range gids {
			allow[id] = true
		}
		var filtered []int64
		for _, id := range ids {
			if allow[id] {
				filtered = append(filtered, id)
			}
		}
		ids = filtered
	}
	var tasks []M
	for _, sid := range ids {
		rows, err := c.rows(`SELECT * FROM practice_tasks WHERE creator_id=? AND pilot_id=? ORDER BY created_at DESC, id DESC`, c.pid(), sid)
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, rows...)
	}
	return tasks, nil
}

func s9TeacherTasks(c *ctx) (any, error) {
	if err := c.requireTeacher(); err != nil {
		return nil, err
	}
	tasks, err := c.teacherTaskRows(int64(c.qi("group_id", 0)))
	if err != nil {
		return nil, err
	}
	views, err := c.epPracticeViews(tasks)
	if err != nil {
		return nil, err
	}
	for i, t := range tasks {
		p, _ := c.row(`SELECT id, callsign, display_name, xp FROM pilots WHERE id=?`, t["pilot_id"])
		if p == nil {
			p = M{"id": t["pilot_id"], "callsign": "#" + str(t["pilot_id"]), "display_name": "#" + str(t["pilot_id"]), "xp": 0}
		}
		views[i]["student"] = studentRow(p)
		gids := []int{}
		rows, _ := c.rows(`SELECT g.id FROM teacher_groups g JOIN teacher_group_members m ON m.group_id=g.id WHERE g.teacher_id=? AND m.pilot_id=?`, c.pid(), t["pilot_id"])
		for _, r := range rows {
			gids = append(gids, integer(r["id"]))
		}
		views[i]["group_ids"] = gids
	}
	if views == nil {
		views = []M{}
	}
	return M{"tasks": views}, nil
}

func s9TeacherCoverage(c *ctx) (any, error) {
	if err := c.requireTeacher(); err != nil {
		return nil, err
	}
	return M{"system": orEmpty(c.q("system"), "cefr"), "ref": c.q("ref"), "language": orEmpty(c.q("language"), "en"),
		"assigned": 0, "practiced": 0, "items": []M{}}, nil
}

func s9TeacherOverview(c *ctx) (any, error) {
	if err := c.requireTeacher(); err != nil {
		return nil, err
	}
	gid := int64(c.qi("group_id", 0))
	tasks, err := c.teacherTaskRows(gid)
	if err != nil {
		return nil, err
	}
	views, err := c.epPracticeViews(tasks)
	if err != nil {
		return nil, err
	}
	var sids []int64
	if gid != 0 {
		sids, _ = c.groupStudentIDs(gid)
	} else {
		sids, _ = c.teacherStudentIDs()
	}
	students, _ := c.studentsForIDs(sids)
	by := map[int]M{}
	for _, s := range students {
		id := integer(s["id"])
		by[id] = M{"id": id, "callsign": s["callsign"], "display_name": s["display_name"], "tasks": 0, "complete": 0, "pct": 0, "attempts": 0, "good_total": 0, "need_total": 0, "_done": 0, "_total": 0}
	}
	totalComplete, totalAttempts, totalGood, totalNeed, totalDone, totalItems := 0, 0, 0, 0, 0, 0
	for _, t := range views {
		sid := integer(t["pilot_id"])
		row := by[sid]
		if row == nil {
			row = M{"id": sid, "callsign": "#" + itoa(sid), "display_name": "#" + itoa(sid), "tasks": 0, "complete": 0, "pct": 0, "attempts": 0, "good_total": 0, "need_total": 0, "_done": 0, "_total": 0}
			by[sid] = row
		}
		attempts := 0
		if items, ok := t["items"].([]M); ok {
			for _, i := range items {
				attempts += integer(i["attempts"])
			}
		} else if items, ok := t["items"].([]any); ok {
			for _, x := range items {
				if m, ok := x.(map[string]any); ok {
					attempts += integer(m["attempts"])
				}
			}
		}
		row["tasks"] = integer(row["tasks"]) + 1
		if truthy(t["complete"]) {
			row["complete"] = integer(row["complete"]) + 1
			totalComplete++
		}
		row["attempts"] = integer(row["attempts"]) + attempts
		row["good_total"] = integer(row["good_total"]) + integer(t["good_total"])
		row["need_total"] = integer(row["need_total"]) + integer(t["need_total"])
		row["_done"] = integer(row["_done"]) + integer(t["done_items"])
		row["_total"] = integer(row["_total"]) + integer(t["total_items"])
		totalAttempts += attempts
		totalGood += integer(t["good_total"])
		totalNeed += integer(t["need_total"])
		totalDone += integer(t["done_items"])
		totalItems += integer(t["total_items"])
	}
	out := []M{}
	for _, row := range by {
		di, ti := integer(row["_done"]), integer(row["_total"])
		delete(row, "_done")
		delete(row, "_total")
		if ti > 0 {
			row["pct"] = 100 * di / ti
		}
		out = append(out, row)
	}
	avg := 0
	if totalItems > 0 {
		avg = 100 * totalDone / totalItems
	}
	return M{"students": len(out), "tasks": len(views), "complete": totalComplete, "avg_pct": avg, "attempts": totalAttempts, "good_total": totalGood, "need_total": totalNeed, "by_student": out}, nil
}

func s9TeacherAssign(c *ctx) (any, error) {
	g, err := c.ownedGroup()
	if err != nil {
		return nil, err
	}
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	ids, err := c.groupStudentIDs(int64(integer(g["id"])))
	if err != nil {
		return nil, err
	}
	var members []int64
	for _, id := range ids {
		if id != c.pid() {
			members = append(members, id)
		}
	}
	chosen := members
	if raw, ok := b["student_ids"].([]any); ok && len(raw) > 0 {
		want := map[int64]bool{}
		for _, x := range raw {
			want[int64(integer(x))] = true
		}
		chosen = nil
		for _, id := range members {
			if want[id] {
				chosen = append(chosen, id)
			}
		}
	}
	if len(chosen) == 0 {
		return nil, herr(400, M{"code": "no_students"})
	}
	items := b["items"]
	if items == nil {
		items = []any{}
	}
	rawItems, _ := json.Marshal(items)
	if string(rawItems) == "[]" || string(rawItems) == "null" {
		return nil, herr(400, M{"code": "no_items"})
	}
	wordIDs, _ := json.Marshal(b["word_ids"])
	if b["word_ids"] == nil {
		wordIDs = []byte("[]")
	}
	everyone := len(chosen) == len(members)
	batch := makeCode(24)
	if !everyone {
		batch = "~" + batch[:23]
	}
	kind := orEmpty(b["kind"], "homework")
	for _, pid := range chosen {
		_, err := c.insert(`INSERT INTO practice_tasks(creator_id, pilot_id, title, note, set_id, goal, deadline, word_ids, items, created_at, lang, group_id, batch, review, review_note, kind)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,'','',?)`,
			c.pid(), pid, cut(strings.TrimSpace(str(b["title"])), 120), cut(str(b["note"]), 400), str(b["set_id"]),
			max(1, integer(orEmptyNum(b["goal"], 2))), str(b["deadline"]), string(wordIDs), string(rawItems), nowStamp(),
			orEmpty(b["lang"], "en"), g["id"], batch, kind)
		if err != nil {
			return nil, err
		}
	}
	return M{"batch": batch, "tasks": len(chosen), "kind": kind}, nil
}

func orEmptyNum(v any, def int) any {
	if v == nil || str(v) == "" {
		return def
	}
	return v
}

func (c *ctx) teacherBatch(batch string) ([]M, error) {
	if err := c.requireTeacher(); err != nil {
		return nil, err
	}
	rows, err := c.rows(`SELECT * FROM practice_tasks WHERE creator_id=? AND batch=?`, c.pid(), batch)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, herr(404, "batch not found")
	}
	return rows, nil
}

func s9TeacherBatchEdit(c *ctx) (any, error) {
	rows, err := c.teacherBatch(c.param("batch"))
	if err != nil {
		return nil, err
	}
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	deadline := strings.TrimSpace(str(b["deadline"]))
	if deadline != "" {
		if _, err := time.Parse("2006-01-02", deadline); err != nil {
			return nil, herr(400, "bad deadline")
		}
	}
	for _, t := range rows {
		_ = c.exec(`UPDATE practice_tasks SET title=?, note=?, deadline=? WHERE id=? AND creator_id=?`,
			cut(strings.TrimSpace(str(b["title"])), 120), cut(str(b["note"]), 400), deadline, t["id"], c.pid())
	}
	return M{"tasks": len(rows)}, nil
}

func s9TeacherBatchDelete(c *ctx) (any, error) {
	rows, err := c.teacherBatch(c.param("batch"))
	if err != nil {
		return nil, err
	}
	for _, t := range rows {
		_ = c.exec(`DELETE FROM practice_tasks WHERE id=? AND creator_id=?`, t["id"], c.pid())
	}
	return M{"ok": true, "tasks": len(rows)}, nil
}

func s9TeacherReview(c *ctx) (any, error) {
	if err := c.requireTeacher(); err != nil {
		return nil, err
	}
	id, err := c.paramInt("task_id")
	if err != nil {
		return nil, err
	}
	t, err := c.row(`SELECT * FROM practice_tasks WHERE id=? AND creator_id=?`, id, c.pid())
	if err != nil {
		return nil, err
	}
	if t == nil {
		return nil, herr(404, "task not found")
	}
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	action := orEmpty(b["action"], str(b["review"]))
	if action != "accepted" && action != "returned" {
		action = "accepted"
	}
	_ = c.exec(`UPDATE practice_tasks SET review=?, review_note=? WHERE id=?`, action, cut(str(b["note"]), 400), id)
	_ = c.epTaskEvent(t, action, c.pid(), str(b["note"]), nowStamp(), today())
	t, _ = c.row(`SELECT * FROM practice_tasks WHERE id=?`, id)
	return c.epPracticeView(t)
}

func s9TeacherAttention(c *ctx) (any, error) {
	if err := c.requireTeacher(); err != nil {
		return nil, err
	}
	tasks, err := c.teacherTaskRows(int64(c.qi("group_id", 0)))
	if err != nil {
		return nil, err
	}
	views, err := c.epPracticeViews(tasks)
	if err != nil {
		return nil, err
	}
	signals := []M{}
	counts := M{"overdue": 0, "soon": 0, "stuck": 0, "idle": 0, "review": 0}
	day := today()
	for _, v := range views {
		kind := ""
		if str(v["review"]) == "pending" || truthy(v["needs_review"]) {
			kind = "review"
		} else if str(v["deadline"]) != "" && str(v["deadline"]) < day && !truthy(v["complete"]) {
			kind = "overdue"
		} else if str(v["deadline"]) == day && !truthy(v["complete"]) {
			kind = "soon"
		}
		if kind == "" {
			continue
		}
		counts[kind] = integer(counts[kind]) + 1
		signals = append(signals, M{"kind": kind, "task": v, "student": v["student"]})
	}
	ids, _ := c.teacherStudentIDs()
	return M{"signals": signals, "counts": counts, "students": len(ids), "tasks": len(views)}, nil
}

func s9TeacherTable(c *ctx) (any, error) {
	g, err := c.ownedGroup()
	if err != nil {
		return nil, err
	}
	ids, _ := c.groupStudentIDs(int64(integer(g["id"])))
	var students []int64
	for _, id := range ids {
		if id != c.pid() {
			students = append(students, id)
		}
	}
	var tasks []M
	for _, sid := range students {
		rows, _ := c.rows(`SELECT * FROM practice_tasks WHERE creator_id=? AND pilot_id=? AND (group_id=0 OR group_id=?)`, c.pid(), sid, g["id"])
		tasks = append(tasks, rows...)
	}
	views, err := c.epPracticeViews(tasks)
	if err != nil {
		return nil, err
	}
	columns := map[string]M{}
	cells := map[int]M{}
	personal := map[int][]M{}
	for _, v := range views {
		pid := integer(v["pilot_id"])
		cell := M{"task_id": v["id"], "title": v["title"], "state": v["state"], "late": v["late"], "pct": v["pct"],
			"deadline": v["deadline"], "done_at": v["done_at"], "received_at": v["received_at"], "device": v["device"],
			"done_items": v["done_items"], "total_items": v["total_items"], "kind": v["kind"], "result": v["result"], "attempts": 0}
		if str(v["batch"]) == "" {
			personal[pid] = append(personal[pid], cell)
			continue
		}
		if columns[str(v["batch"])] == nil {
			columns[str(v["batch"])] = M{"batch": v["batch"], "title": v["title"], "note": v["note"], "lang": v["lang"],
				"deadline": v["deadline"], "total_items": v["total_items"], "goal": v["goal"], "kind": v["kind"], "created_at": v["created_at"]}
		}
		if cells[pid] == nil {
			cells[pid] = M{}
		}
		cells[pid][str(v["batch"])] = cell
	}
	rows := []M{}
	for _, id := range students {
		p, _ := c.row(`SELECT display_name, callsign FROM pilots WHERE id=?`, id)
		name := "#" + itoa(int(id))
		if p != nil {
			name = orEmpty(p["display_name"], str(p["callsign"]))
		}
		cl := cells[int(id)]
		if cl == nil {
			cl = M{}
		}
		pers := personal[int(id)]
		if pers == nil {
			pers = []M{}
		}
		rows = append(rows, M{"id": id, "name": name, "cells": cl, "personal": pers})
	}
	cols := []M{}
	for _, col := range columns {
		cols = append(cols, col)
	}
	return M{"id": g["id"], "name": g["name"], "join_code": orEmpty(g["join_code"], ""), "columns": cols, "students": rows}, nil
}

func s9TeacherBatchReport(c *ctx) (any, error) {
	rows, err := c.teacherBatch(c.param("batch"))
	if err != nil {
		return nil, err
	}
	views, err := c.epPracticeViews(rows)
	if err != nil {
		return nil, err
	}
	students := []M{}
	for _, v := range views {
		p, _ := c.row(`SELECT display_name, callsign FROM pilots WHERE id=?`, v["pilot_id"])
		name := "#" + str(v["pilot_id"])
		if p != nil {
			name = orEmpty(p["display_name"], str(p["callsign"]))
		}
		students = append(students, M{"id": v["pilot_id"], "name": name, "task_id": v["id"], "title": v["title"], "state": v["state"],
			"pct": v["pct"], "done_items": v["done_items"], "total_items": v["total_items"], "result": v["result"]})
	}
	return M{"batch": c.param("batch"), "students": students, "items": []M{}}, nil
}

func s9TeacherStudentReport(c *ctx) (any, error) {
	if err := c.requireTeacher(); err != nil {
		return nil, err
	}
	pid, err := c.paramInt("pilot_id")
	if err != nil {
		return nil, err
	}
	ids, _ := c.teacherStudentIDs()
	ok := false
	for _, id := range ids {
		if id == pid {
			ok = true
		}
	}
	if !ok {
		return nil, herr(404, "student not found")
	}
	p, _ := c.row(`SELECT id, callsign, display_name, xp FROM pilots WHERE id=?`, pid)
	tasks, _ := c.rows(`SELECT * FROM practice_tasks WHERE creator_id=? AND pilot_id=? ORDER BY id DESC`, c.pid(), pid)
	views, err := c.epPracticeViews(tasks)
	if err != nil {
		return nil, err
	}
	return M{"student": studentRow(p), "tasks": views}, nil
}

func s9TeacherTask(c *ctx) (any, error) {
	if err := c.requireTeacher(); err != nil {
		return nil, err
	}
	id, err := c.paramInt("task_id")
	if err != nil {
		return nil, err
	}
	t, err := c.row(`SELECT * FROM practice_tasks WHERE id=? AND creator_id=?`, id, c.pid())
	if err != nil {
		return nil, err
	}
	if t == nil {
		return nil, herr(404, "task not found")
	}
	view, err := c.epPracticeView(t)
	if err != nil {
		return nil, err
	}
	p, _ := c.row(`SELECT display_name, callsign FROM pilots WHERE id=?`, t["pilot_id"])
	name := "#" + str(t["pilot_id"])
	if p != nil {
		name = orEmpty(p["display_name"], str(p["callsign"]))
	}
	view["student"] = M{"id": t["pilot_id"], "name": name}
	evs, _ := c.rows(`SELECT * FROM practice_task_events WHERE task_id=? ORDER BY id`, id)
	events := []M{}
	for _, e := range evs {
		kind, _, _ := strings.Cut(str(e["kind"]), "#")
		detail := ""
		if strings.HasPrefix(str(e["kind"]), "returned") || strings.HasPrefix(str(e["kind"]), "accepted") {
			detail = str(e["detail"])
		}
		events = append(events, M{"kind": kind, "detail": detail, "at": isoTime(orEmpty(e["done_at"], str(e["created_at"]))), "received_at": isoTime(e["created_at"])})
	}
	view["events"] = events
	return view, nil
}

func s9TeacherExtra(c *ctx) (any, error) {
	if err := c.requireTeacher(); err != nil {
		return nil, err
	}
	pid, err := c.paramInt("pilot_id")
	if err != nil {
		return nil, err
	}
	ids, _ := c.teacherStudentIDs()
	ok := false
	for _, id := range ids {
		if id == pid {
			ok = true
		}
	}
	if !ok {
		return nil, herr(404, "student not found")
	}
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	wanted := map[string]bool{}
	if raw, ok := b["keys"].([]any); ok {
		for _, x := range raw {
			wanted[str(x)] = true
		}
	}
	tasks, _ := c.rows(`SELECT * FROM practice_tasks WHERE creator_id=? AND pilot_id=?`, c.pid(), pid)
	byLang := map[string][]M{}
	for _, t := range tasks {
		items, err := c.epPracticeItems(t)
		if err != nil {
			return nil, err
		}
		for _, it := range items {
			if wanted[str(it["key"])] {
				lang := orEmpty(t["lang"], "en")
				byLang[lang] = append(byLang[lang], it)
			}
		}
	}
	if len(byLang) == 0 {
		return nil, herr(400, M{"code": "no_items"})
	}
	made := []int64{}
	for lang, items := range byLang {
		id, err := c.insert(`INSERT INTO practice_tasks(creator_id, pilot_id, title, note, set_id, goal, deadline, word_ids, items, created_at, lang, group_id, batch, review, review_note, kind)
			VALUES(?,?,?,?, '', ?, ?, '[]', ?, ?, ?, 0, '', '', '', 'homework')`,
			c.pid(), pid, cut(str(b["title"]), 120), cut(str(b["note"]), 400), max(1, integer(orEmptyNum(b["goal"], 2))), str(b["deadline"]), toJSON(items), nowStamp(), lang)
		if err != nil {
			return nil, err
		}
		made = append(made, id)
	}
	return M{"tasks": made}, nil
}

func s9TeacherPick(c *ctx) (any, error) {
	if err := c.requireTeacher(); err != nil {
		return nil, err
	}
	lang, kind := orEmpty(c.q("lang"), "en"), orEmpty(c.q("kind"), "word")
	if kind != "word" && kind != "grammar" && kind != "verb" {
		return nil, herr(400, "bad query")
	}
	return c.epPick(lang, kind, c.q("q"), strings.ToUpper(c.q("level")), max(0, c.qi("offset", 0)), 40)
}

func s9TeacherPickWords(c *ctx) (any, error) {
	if err := c.requireTeacher(); err != nil {
		return nil, err
	}
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	var words []string
	if raw, ok := b["words"].([]any); ok {
		for _, x := range raw {
			words = append(words, cut(str(x), 64))
		}
	}
	return c.epFindWords(orEmpty(b["lang"], "en"), words)
}

func (c *ctx) digestView() (M, error) {
	row, err := c.row(`SELECT * FROM teacher_digests WHERE pilot_id=?`, c.pid())
	if err != nil {
		return nil, err
	}
	mode := "off"
	if row != nil {
		mode = str(row["mode"])
	}
	acc, _ := c.accountOfPilot(c.pid())
	email := acc != nil && str(acc["email"]) != "" && truthy(acc["email_verified"])
	return M{"mode": mode, "mail": mailOn(), "email": email}, nil
}

func s9TeacherDigestGet(c *ctx) (any, error) {
	if err := c.requireTeacher(); err != nil {
		return nil, err
	}
	return c.digestView()
}

func s9TeacherDigestPut(c *ctx) (any, error) {
	if err := c.requireTeacher(); err != nil {
		return nil, err
	}
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	mode, lang := str(b["mode"]), orEmpty(b["lang"], "ru")
	if mode != "off" && mode != "daily" && mode != "weekly" {
		return nil, herr(422, "bad mode")
	}
	row, _ := c.row(`SELECT * FROM teacher_digests WHERE pilot_id=?`, c.pid())
	last := ""
	if row != nil {
		last = str(row["last_day"])
		if (str(row["mode"]) == "" || str(row["mode"]) == "off") && mode != "off" {
			last = today()
		}
		_ = c.exec(`UPDATE teacher_digests SET mode=?, lang=?, last_day=? WHERE pilot_id=?`, mode, lang, last, c.pid())
	} else {
		if mode != "off" {
			last = today()
		}
		_, _ = c.insert(`INSERT INTO teacher_digests(pilot_id, mode, lang, last_day) VALUES(?,?,?,?)`, c.pid(), mode, lang, last)
	}
	return c.digestView()
}

func s9TeacherDigestPreview(c *ctx) (any, error) {
	if err := c.requireTeacher(); err != nil {
		return nil, err
	}
	return M{"subject": "Сводка учителя", "text": "Задания и прогресс учеников."}, nil
}
