package api

import (
	"crypto/md5"
	"encoding/hex"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/store"
)

func init() {
	on("POST", "/api/english/practice/tasks", epTaskCreate)
	on("GET", "/api/english/practice/tasks", epTaskList)
	on("GET", "/api/english/practice/count", epTaskCount)
	on("GET", "/api/english/practice/pack", epTaskPack)
	on("GET", "/api/english/practice/tasks/{task_id}/exercise", epTaskExercise)
	on("GET", "/api/english/practice/tasks/{task_id}", epTaskDetail)
	on("PUT", "/api/english/practice/tasks/{task_id}", epTaskUpdate)
	on("DELETE", "/api/english/practice/tasks/{task_id}", epTaskDelete)
	on("POST", "/api/english/practice/tasks/{task_id}/attempt", epTaskAttempt)
	on("GET", "/api/english/practice/tasks/{task_id}/events", epTaskEvents)
}

var epAttemptMu sync.Mutex

func (c *ctx) epTaskEvent(task M, kind string, actor any, detail string, doneAt any, day string) error {
	return c.exec(`INSERT OR IGNORE INTO practice_task_events(task_id, pilot_id, actor_id, kind, detail, created_at, done_at, day) VALUES(?,?,?,?,?,?,?,?)`,
		task["id"], task["pilot_id"], actor, kind, cut(detail, 200), nowStamp(), doneAt, day)
}

func epRoundKind(kind string, n int) string {
	if n <= 1 {
		return kind
	}
	return kind + "#" + itoa(n)
}

func epPracticeIDs(task M) []int {
	out := []int{}
	xs, _ := parseAny(orS(task["word_ids"], "[]"), nil).([]any)
	for _, x := range xs {
		switch v := x.(type) {
		case float64:
			if v == float64(int(v)) {
				out = append(out, int(v))
			}
		case string:
			if epDigits(v) {
				n, _ := strconv.Atoi(v)
				out = append(out, n)
			}
		}
	}
	return out[:min(50, len(out))]
}

func epItemKey(item M) string {
	typ := orS(epOr(item["type"]), "word")
	wid := integer(item["word_id"])
	src := strings.TrimSpace(epOr(item["source_id"]))
	label := strings.TrimSpace(epOr(item["label"]))
	ref := func(alt string) string {
		if wid != 0 {
			return itoa(wid)
		}
		return alt
	}
	var base string
	switch typ {
	case "word":
		base = "w:" + ref(src)
	case "sentence":
		base = "s:" + itoa(wid) + ":" + itoa(integer(item["sentence_index"]))
	case "cefr":
		base = "cefr:" + src + ":" + ref(label)
	case "grammar":
		base = "grammar:" + src + ":" + ref(label)
	case "warehouse":
		base = "wh:" + itoa(wid)
	default:
		base = "verb:" + src + ":" + label
	}
	if rlen(base) <= 64 {
		return base
	}
	sum := md5.Sum([]byte(base))
	return cut(base, 51) + "-" + hex.EncodeToString(sum[:])[:12]
}

func (c *ctx) epWordsByID(ids []int) (map[int]string, error) {
	out := map[int]string{}
	if len(ids) == 0 {
		return out, nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := c.rows(`SELECT id, word FROM vocab_words WHERE id IN (`+epMarks(len(ids))+`)`, args...)
	for _, r := range rows {
		out[integer(r["id"])] = str(r["word"])
	}
	return out, err
}

func (c *ctx) epPracticeItems(task M) ([]M, error) {
	out := []M{}
	if xs, ok := parseAny(orS(task["items"], "[]"), nil).([]any); ok && len(xs) > 0 {
		for _, x := range xs {
			if it, ok := x.(M); ok {
				it["key"] = orS(epOr(it["key"]), epItemKey(it))
				out = append(out, it)
			}
		}
		return out, nil
	}
	ids := epPracticeIDs(task)
	by, err := c.epWordsByID(ids)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		label, ok := by[id]
		if !ok {
			label = "#" + itoa(id)
		}
		out = append(out, M{"key": "w:" + itoa(id), "type": "word", "word_id": id, "label": label, "detail": "",
			"source_id": str(task["set_id"]), "sentence_index": nil})
	}
	return out, nil
}

type epTaskIn struct {
	title, note, setID, deadline, lang, kind string
	goal, target                             int
	kindSet                                  bool
	ids                                      []int
	items                                    []M
}

func epOptVal(p *int) any {
	if p == nil {
		return nil
	}
	return *p
}

var epPracticeTypes = epSet("word sentence cefr grammar warehouse verb")

func (c *ctx) epTaskBody() (*epTaskIn, error) {
	b, err := c.epBody()
	if err != nil {
		return nil, err
	}
	t := &epTaskIn{
		title: b.s("title", "", true, 1, 120), note: b.s("note", "", false, 0, 400), setID: b.s("set_id", "", false, 0, 0),
		goal: b.i("goal", 2, false, 1, 20), deadline: b.s("deadline", "", false, 0, 10), lang: b.s("lang", "en", false, 0, 8),
		kind: b.s("kind", "homework", false, 0, 0), kindSet: b.has("kind"),
	}
	if t.kind != "homework" && t.kind != "check" {
		b.bad("kind")
	}
	if p := b.optI("pilot_id", -epBig, epBig); p != nil {
		t.target = *p
	}
	var wids []int
	for _, x := range b.list("word_ids", 50) {
		n, ok := epInt(x)
		if !ok {
			b.bad("word_ids")
		}
		wids = append(wids, n)
	}
	var raw []M
	for _, x := range b.list("items", 100) {
		m, ok := x.(M)
		if !ok {
			b.bad("items")
			continue
		}
		ib := &epIn{m: m}
		it := M{"type": ib.s("type", "word", false, 0, 20), "word_id": epOptVal(ib.optI("word_id", -epBig, epBig)),
			"sentence_index": epOptVal(ib.optI("sentence_index", -epBig, epBig)), "source_id": ib.s("source_id", "", false, 0, 48),
			"label": ib.s("label", "", true, 1, 160), "detail": ib.s("detail", "", false, 0, 240), "meta": M{}}
		if mv, has := m["meta"]; has {
			meta, ok := mv.(M)
			if !ok {
				ib.bad("meta")
			}
			keys := make([]string, 0, len(meta))
			for k, v := range meta {
				switch v.(type) {
				case nil, string, float64, bool:
				default:
					ib.bad("meta")
				}
				keys = append(keys, k)
			}
			sort.Strings(keys)
			keep := M{}
			for _, k := range keys[:min(12, len(keys))] {
				keep[k] = meta[k]
			}
			it["meta"] = keep
		}
		if ib.err != nil && b.err == nil {
			b.err = ib.err
		}
		raw = append(raw, it)
	}
	if b.err != nil {
		return nil, b.err
	}
	if len(raw) == 0 {
		for _, w := range wids {
			raw = append(raw, M{"type": "word", "word_id": w, "label": "#" + itoa(w)})
		}
	}
	if !epPracticeLang(t.lang) {
		return nil, herr(400, "bad language")
	}
	need := map[int]bool{}
	var list []int
	types := map[string]bool{}
	for _, r := range raw {
		types[str(r["type"])] = true
		if w := integer(r["word_id"]); w > 0 && !need[w] {
			need[w] = true
			list = append(list, w)
		}
	}
	words, err := c.epWordsByID(list)
	if err != nil {
		return nil, err
	}
	if len(words) != len(need) {
		return nil, herr(400, "word not found")
	}
	levels := map[string]M{}
	if types["cefr"] {
		rows, err := c.epCefrLevelInfo("", c.isDev())
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			levels[str(r["id"])] = r
		}
	}
	lessons := map[string]bool{}
	if types["grammar"] {
		for _, r := range epGrammarIndex("") {
			lessons[str(r["id"])] = true
		}
	}
	t.ids, t.items = []int{}, []M{}
	seen, seenID := map[string]bool{}, map[int]bool{}
	for _, r := range raw {
		typ := epLower(orS(r["type"], "word"))
		if !epPracticeTypes[typ] {
			return nil, herr(400, "bad item type")
		}
		wid := integer(r["word_id"])
		var widV any
		if wid != 0 {
			widV = wid
		}
		idx := r["sentence_index"]
		src := strings.TrimSpace(str(r["source_id"]))
		if typ == "sentence" && (wid == 0 || idx == nil) {
			return nil, herr(400, "sentence needs word_id and sentence_index")
		}
		if t.lang != "en" && (wid != 0 || !epValidItem(t.lang, typ, str(r["source_id"]))) {
			return nil, herr(400, "item not found")
		}
		if typ == "cefr" {
			if _, ok := epLevelTitle(src); !ok {
				return nil, herr(400, "bad cefr level")
			}
			if info := levels[src]; !truthy(info["unlocked"]) {
				return nil, herr(403, orS(info["hint"], "level is locked"))
			}
		}
		if t.lang == "en" && typ == "grammar" && types["grammar"] && src != "" && !lessons[src] {
			return nil, herr(400, "lesson not found")
		}
		if typ == "verb" && types["verb"] && epFindVerb(src) == nil {
			return nil, herr(400, "verb not found")
		}
		label := cut(orS(strings.TrimSpace(str(r["label"])), words[wid], src, typ), 160)
		it := M{"type": typ, "word_id": widV, "sentence_index": idx, "source_id": cut(src, 48), "label": label,
			"detail": cut(str(r["detail"]), 240), "meta": obj(r["meta"])}
		key := epItemKey(it)
		it["key"] = key
		if seen[key] {
			continue
		}
		seen[key] = true
		t.items = append(t.items, it)
		if wid != 0 && !seenID[wid] {
			seenID[wid] = true
			t.ids = append(t.ids, wid)
		}
	}
	t.ids = t.ids[:min(50, len(t.ids))]
	if t.deadline != "" {
		if _, err := time.Parse("2006-01-02", t.deadline); err != nil {
			return nil, herr(400, "bad deadline")
		}
	}
	return t, nil
}

func epISO(v any) string {
	s := str(v)
	if s == "" {
		return ""
	}
	t := store.ParseStamp(s)
	if t.IsZero() {
		return ""
	}
	return t.Format("2006-01-02T15:04:05") + "Z"
}

func epStamp(v any) any {
	if s := isoTime(v); s != nil {
		return s
	}
	return ""
}

// epHasTeachers — таблицы групп учителя могут отсутствовать.
func (c *ctx) epHasTeachers() (bool, error) {
	n, err := c.count(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name IN ('teacher_groups','teacher_group_members')`)
	return n == 2, err
}

func (c *ctx) epStudents() (map[int64]bool, error) {
	out := map[int64]bool{}
	ok, err := c.epHasTeachers()
	if err != nil || !ok {
		return out, err
	}
	rows, err := c.rows(`SELECT m.pilot_id FROM teacher_group_members m JOIN teacher_groups g ON g.id=m.group_id WHERE g.teacher_id=?`, c.pid())
	for _, r := range rows {
		out[epID(r["pilot_id"])] = true
	}
	return out, err
}

func (c *ctx) epSeenByAuthor() (map[int64]bool, error) {
	s, err := c.epStudents()
	if err != nil {
		return nil, err
	}
	s[c.pid()] = true
	return s, nil
}

func (c *ctx) epCheckTarget(target int64) error {
	if target == c.pid() {
		return nil
	}
	p := c.opt()
	if p.IsTeacher || c.isDev() {
		s, err := c.epStudents()
		if err != nil {
			return err
		}
		if s[target] {
			return nil
		}
	}
	return herr(403, "target is not in your students")
}

func (c *ctx) epPracticeViews(tasks []M) ([]M, error) {
	out := make([]M, 0, len(tasks))
	names, groups := map[int64]string{}, map[int64]string{}
	teachers, err := c.epHasTeachers()
	if err != nil {
		return nil, err
	}
	me := c.pid()
	day := today()
	for _, t := range tasks {
		id, owner, creator := epID(t["id"]), epID(t["pilot_id"]), epID(t["creator_id"])
		rs, err := c.rows(`SELECT * FROM practice_reps WHERE task_id=? AND pilot_id=?`, id, owner)
		if err != nil {
			return nil, err
		}
		reps := map[string]M{}
		for _, r := range rs {
			reps[orS(r["item_key"], "w:"+itoa(integer(r["word_id"])))] = r
		}
		evs, err := c.rows(`SELECT * FROM practice_task_events WHERE task_id=? AND pilot_id=? ORDER BY id`, id, owner)
		if err != nil {
			return nil, err
		}
		marks := map[string]M{}
		for _, e := range evs {
			k, _, _ := strings.Cut(str(e["kind"]), "#")
			if k == "returned" {
				delete(marks, "completed")
			}
			marks[k] = e
		}
		view, err := c.epTaskView(t, me, reps)
		if err != nil {
			return nil, err
		}
		for k, v := range epTaskState(t, view, reps, marks, day) {
			view[k] = v
		}
		teacher := ""
		if creator != owner {
			n, ok := names[creator]
			if !ok {
				p, err := c.row(`SELECT display_name, callsign FROM pilots WHERE id=?`, creator)
				if err != nil {
					return nil, err
				}
				n = orS(p["display_name"], p["callsign"])
				names[creator] = n
			}
			teacher = n
		}
		group := ""
		if gid := epID(t["group_id"]); gid != 0 && teachers {
			n, ok := groups[gid]
			if !ok {
				g, err := c.row(`SELECT name FROM teacher_groups WHERE id=?`, gid)
				if err != nil {
					return nil, err
				}
				n = str(g["name"])
				groups[gid] = n
			}
			group = n
		}
		view["teacher"], view["group"] = teacher, group
		out = append(out, view)
	}
	return out, nil
}

func (c *ctx) epPracticeView(task M) (M, error) {
	vs, err := c.epPracticeViews([]M{task})
	if err != nil {
		return nil, err
	}
	return vs[0], nil
}

func epTaskState(t, view M, reps, marks map[string]M, day string) M {
	complete := truthy(view["complete"])
	items := view["items"].([]M)
	var done M
	if complete {
		done = marks["completed"]
	}
	doneAt := ""
	if done != nil {
		doneAt = orS(done["done_at"], done["created_at"])
	} else if complete {
		for _, r := range reps {
			doneAt = max(doneAt, str(r["updated_at"]))
		}
	}
	d := orS(done["day"], cut(doneAt, 10))
	deadline, review := str(t["deadline"]), str(t["review"])
	started, device := false, false
	for _, i := range items {
		started = started || integer(i["attempts"]) > 0
		device = device || integer(i["good"]) > integer(i["checked"])
	}
	state := "new"
	switch {
	case review == "accepted":
		state = "accepted"
	case complete:
		state = "done"
	case deadline != "" && deadline < day:
		state = "overdue"
	case review == "returned":
		state = "returned"
	case started:
		state = "progress"
	}
	received := doneAt
	if done != nil {
		received = str(done["created_at"])
	}
	return M{"state": state, "late": deadline != "" && d != "" && d > deadline, "done_at": epISO(doneAt), "received_at": epISO(received),
		"review": review, "review_note": str(t["review_note"]), "group_id": integer(t["group_id"]), "batch": str(t["batch"]), "device": device}
}

func (c *ctx) epTaskView(t M, me int64, reps map[string]M) (M, error) {
	items, err := c.epPracticeItems(t)
	if err != nil {
		return nil, err
	}
	owner, creator := epID(t["pilot_id"]), epID(t["creator_id"])
	lang := orS(t["lang"], "en")
	exam := str(t["kind"]) == "check"
	goal := max(1, orInt(t["goal"], 1))
	if exam {
		goal = 1
	}
	views := make([]M, 0, len(items))
	doneItems, goodTotal, scoreSum := 0, 0, 0
	byWord := map[int][]M{}
	var order []int
	for _, it := range items {
		row := clone(it)
		r := reps[str(it["key"])]
		good, attempts, checked, last := integer(r["good"]), integer(r["attempts"]), min(integer(r["good"]), integer(r["checked"])), integer(r["last_score"])
		misses := integer(r["misses"])
		if r != nil && misses == 0 && str(t["review"]) == "" {
			misses = max(0, attempts-good)
		}
		done := good >= goal
		if exam {
			row["passed"] = done
			done = attempts > 0
			if me != creator && !done && epWrittenWord(lang, it) {
				row["label"] = epOrAny(it["detail"], "…")
			}
		}
		row["good"], row["attempts"], row["checked"], row["last_score"] = good, attempts, checked, last
		row["misses"], row["streak"], row["done"] = misses, integer(r["streak"]), done
		views = append(views, row)
		doneItems += b2i(done)
		goodTotal += min(good, goal)
		scoreSum += last
		if w := integer(it["word_id"]); w != 0 {
			if byWord[w] == nil {
				order = append(order, w)
			}
			byWord[w] = append(byWord[w], row)
		}
	}
	pos := map[int]int{}
	for i, w := range epPracticeIDs(t) {
		if _, ok := pos[w]; !ok {
			pos[w] = i
		}
	}
	rank := func(w int) int {
		if p, ok := pos[w]; ok {
			return p
		}
		return 999
	}
	sort.SliceStable(order, func(i, j int) bool { return rank(order[i]) < rank(order[j]) })
	words, doneWords := []M{}, 0
	for _, w := range order {
		g := byWord[w]
		good, attempts, done, label := integer(g[0]["good"]), 0, true, g[0]["label"]
		named := false
		for _, i := range g {
			good = min(good, integer(i["good"]))
			attempts += integer(i["attempts"])
			done = done && truthy(i["done"])
			if !named && i["type"] == "word" {
				label, named = i["label"], true
			}
		}
		doneWords += b2i(done)
		words = append(words, M{"word_id": w, "word": label, "good": good, "attempts": attempts, "done": done})
	}
	role := "assigned"
	if creator == me {
		role = "created"
		if owner == me {
			role = "own"
		}
	}
	var result any
	pct := 0
	if n := len(views); n > 0 {
		pct = 100 * doneItems / n
		if exam {
			result = epRound(float64(scoreSum) / float64(n))
		}
	}
	return M{"id": t["id"], "title": t["title"], "note": t["note"], "set_id": t["set_id"], "pilot_id": t["pilot_id"],
		"creator_id": t["creator_id"], "goal": goal, "lang": lang, "deadline": t["deadline"], "role": role,
		"kind": orS(t["kind"], "homework"), "result": result, "created_at": isoTime(t["created_at"]),
		"words": words, "items": views, "total_words": len(words), "done_words": doneWords,
		"total_items": len(views), "done_items": doneItems, "good_total": goodTotal, "need_total": goal * len(views),
		"complete": len(views) > 0 && doneItems == len(views), "pct": pct}, nil
}

// epTask — задание, доступное автору или ученику.
func (c *ctx) epTask() (M, error) {
	p, err := c.me()
	if err != nil {
		return nil, err
	}
	id, err := c.paramInt("task_id")
	if err != nil {
		return nil, err
	}
	t, err := c.row(`SELECT * FROM practice_tasks WHERE id=?`, id)
	if err != nil {
		return nil, err
	}
	if t == nil {
		return nil, herr(404, "task not found")
	}
	if p.ID != epID(t["creator_id"]) && p.ID != epID(t["pilot_id"]) {
		return nil, herr(403, "forbidden")
	}
	return t, nil
}

func (c *ctx) epVisibleTask() (M, error) {
	t, err := c.epTask()
	if err != nil {
		return nil, err
	}
	seen, err := c.epSeenByAuthor()
	if err != nil {
		return nil, err
	}
	if !seen[epID(t["pilot_id"])] {
		return nil, herr(403, "forbidden")
	}
	return t, nil
}

func (c *ctx) epTaskByID(id int64) (M, error) {
	return c.row(`SELECT * FROM practice_tasks WHERE id=?`, id)
}

func (t *epTaskIn) args(me int64) (int64, []any) {
	target := int64(t.target)
	if target == 0 {
		target = me
	}
	return target, []any{target, strings.TrimSpace(t.title), strings.TrimSpace(t.note), strings.TrimSpace(t.setID), t.goal,
		strings.TrimSpace(t.deadline), toJSON(t.ids), toJSON(t.items), t.lang, t.kind}
}

func epTaskCreate(c *ctx) (any, error) {
	if _, err := c.me(); err != nil {
		return nil, err
	}
	in, err := c.epTaskBody()
	if err != nil {
		return nil, err
	}
	target, args := in.args(c.pid())
	if err := c.epCheckTarget(target); err != nil {
		return nil, err
	}
	id, err := c.insert(`INSERT INTO practice_tasks(creator_id, pilot_id, title, note, set_id, goal, deadline, word_ids, items, lang, kind, created_at, group_id, batch, review, review_note)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,0,'','','')`, append(append([]any{c.pid()}, args...), nowStamp())...)
	if err != nil {
		return nil, err
	}
	t, err := c.epTaskByID(id)
	if err != nil {
		return nil, err
	}
	if err := c.epTaskEvent(t, "assigned", c.pid(), orS(t["title"], "Задание #"+str(id)), nil, ""); err != nil {
		return nil, err
	}
	return c.epPracticeView(t)
}

func epTaskList(c *ctx) (any, error) {
	if _, err := c.me(); err != nil {
		return nil, err
	}
	rows, err := c.rows(`SELECT * FROM practice_tasks WHERE creator_id=? OR pilot_id=? ORDER BY created_at DESC, id DESC LIMIT 100`, c.pid(), c.pid())
	if err != nil {
		return nil, err
	}
	seen, err := c.epSeenByAuthor()
	if err != nil {
		return nil, err
	}
	var mine []M
	for _, r := range rows {
		if seen[epID(r["pilot_id"])] {
			mine = append(mine, r)
		}
	}
	views, err := c.epPracticeViews(mine)
	if err != nil {
		return nil, err
	}
	return M{"tasks": views}, nil
}

func epTaskCount(c *ctx) (any, error) {
	if _, err := c.me(); err != nil {
		return nil, err
	}
	rows, err := c.rows(`SELECT * FROM practice_tasks WHERE pilot_id=? AND creator_id<>? AND review<>'accepted'`, c.pid(), c.pid())
	if err != nil {
		return nil, err
	}
	views, err := c.epPracticeViews(rows)
	if err != nil {
		return nil, err
	}
	open, latest := 0, 0
	for _, v := range views {
		if v["state"] == "done" {
			continue
		}
		open++
		n, err := c.count(`SELECT MAX(id) FROM practice_task_events WHERE task_id=? AND pilot_id=? AND (kind='assigned' OR kind LIKE 'returned%')`, v["id"], c.pid())
		if err != nil {
			return nil, err
		}
		latest = max(latest, n)
	}
	return M{"open": open, "latest": latest}, nil
}

func epTaskPack(c *ctx) (any, error) {
	if _, err := c.me(); err != nil {
		return nil, err
	}
	rows, err := c.rows(`SELECT * FROM practice_tasks WHERE pilot_id=? ORDER BY created_at DESC, id DESC LIMIT 100`, c.pid())
	if err != nil {
		return nil, err
	}
	views, err := c.epPracticeViews(rows)
	if err != nil {
		return nil, err
	}
	for _, v := range views {
		exs := []M{}
		if s := v["state"]; s != "done" && s != "accepted" {
			for _, it := range v["items"].([]M) {
				ex, err := c.epExercise(str(v["lang"]), it)
				if err != nil {
					return nil, err
				}
				if v["kind"] == "check" {
					ex = epWithoutAnswers(ex)
				}
				exs = append(exs, ex)
			}
		}
		v["exercises"] = exs
	}
	return M{"tasks": views}, nil
}

func epTaskExercise(c *ctx) (any, error) {
	if _, err := c.me(); err != nil {
		return nil, err
	}
	if !c.epQHas("key") {
		return nil, herr(422, "key required")
	}
	key, err := c.epQStr("key", 64)
	if err != nil {
		return nil, err
	}
	t, err := c.epTask()
	if err != nil {
		return nil, err
	}
	items, err := c.epPracticeItems(t)
	if err != nil {
		return nil, err
	}
	for _, it := range items {
		if str(it["key"]) == key {
			ex, err := c.epExercise(orS(t["lang"], "en"), it)
			if err != nil {
				return nil, err
			}
			if str(t["kind"]) == "check" && c.pid() == epID(t["pilot_id"]) {
				return epWithoutAnswers(ex), nil
			}
			return ex, nil
		}
	}
	return nil, herr(404, "item is not in this task")
}

func epTaskDetail(c *ctx) (any, error) {
	t, err := c.epVisibleTask()
	if err != nil {
		return nil, err
	}
	return c.epPracticeView(t)
}

func epTaskUpdate(c *ctx) (any, error) {
	t, err := c.epTask()
	if err != nil {
		return nil, err
	}
	if epID(t["creator_id"]) != c.pid() {
		return nil, herr(403, "only the author can edit")
	}
	in, err := c.epTaskBody()
	if err != nil {
		return nil, err
	}
	if !in.kindSet {
		in.kind = str(t["kind"])
	}
	target, args := in.args(c.pid())
	if err := c.epCheckTarget(target); err != nil {
		return nil, err
	}
	if err := c.exec(`UPDATE practice_tasks SET pilot_id=?, title=?, note=?, set_id=?, goal=?, deadline=?, word_ids=?, items=?, lang=?, kind=? WHERE id=? AND creator_id=?`,
		append(args, t["id"], c.pid())...); err != nil {
		return nil, err
	}
	if t, err = c.epTaskByID(epID(t["id"])); err != nil {
		return nil, err
	}
	return c.epPracticeView(t)
}

func epTaskDelete(c *ctx) (any, error) {
	t, err := c.epTask()
	if err != nil {
		return nil, err
	}
	if epID(t["creator_id"]) != c.pid() {
		return nil, herr(403, "only the author can delete")
	}
	for _, q := range []string{`DELETE FROM practice_reps WHERE task_id=?`, `DELETE FROM practice_task_events WHERE task_id=?`, `DELETE FROM practice_tasks WHERE id=?`} {
		if err := c.exec(q, t["id"]); err != nil {
			return nil, err
		}
	}
	return M{"ok": true}, nil
}

func epTaskEvents(c *ctx) (any, error) {
	t, err := c.epVisibleTask()
	if err != nil {
		return nil, err
	}
	rows, err := c.rows(`SELECT * FROM practice_task_events WHERE task_id=? ORDER BY created_at, id LIMIT 100`, t["id"])
	if err != nil {
		return nil, err
	}
	out := []M{}
	for _, r := range rows {
		k, _, _ := strings.Cut(str(r["kind"]), "#")
		out = append(out, M{"kind": k, "actor_id": r["actor_id"], "detail": r["detail"], "created_at": epStamp(r["created_at"])})
	}
	return M{"task_id": t["id"], "events": out}, nil
}

var epDayRe = regexp.MustCompile(`^(\d{4}-\d\d-\d\d)?$`)

func epEventIDOK(s string) bool {
	for _, r := range s {
		if !epWordRune(r) && r != '.' && r != ':' && r != '-' {
			return false
		}
	}
	return true
}

func epParseTime(v any) (time.Time, bool) {
	switch x := v.(type) {
	case float64:
		if x > 2e10 {
			x /= 1000
		}
		return time.UnixMilli(int64(x * 1000)).UTC(), true
	case string:
		for _, f := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999999", "2006-01-02 15:04:05.999999999", "2006-01-02 15:04:05.999999999Z07:00", "2006-01-02T15:04", "2006-01-02"} {
			if t, err := time.Parse(f, x); err == nil {
				return t.UTC(), true
			}
		}
	}
	return time.Time{}, false
}

func epTaskAttempt(c *ctx) (any, error) {
	if _, err := c.me(); err != nil {
		return nil, err
	}
	b, err := c.epBody()
	if err != nil {
		return nil, err
	}
	wordID, idx := b.optI("word_id", -epBig, epBig), b.optI("sentence_index", -epBig, epBig)
	itemKey := b.optS("item_key", 64)
	score := b.i("score", 0, false, 0, 100)
	eventID, day := b.s("event_id", "", false, 0, 60), b.s("day", "", false, 0, 0)
	if !epEventIDOK(eventID) {
		b.bad("event_id")
	}
	if !epDayRe.MatchString(day) {
		b.bad("day")
	}
	var answers map[string]string
	if av := b.m["answers"]; av != nil {
		m, ok := av.(M)
		if !ok || len(m) > 60 {
			b.bad("answers")
		}
		answers = map[string]string{}
		for k, v := range m {
			s, ok := v.(string)
			if !ok {
				b.bad("answers")
			}
			answers[k] = s
		}
	}
	var given time.Time
	hasAt := b.m["done_at"] != nil
	if hasAt {
		var ok bool
		if given, ok = epParseTime(b.m["done_at"]); !ok {
			b.bad("done_at")
		}
	}
	if b.err != nil {
		return nil, b.err
	}
	t, err := c.epTask()
	if err != nil {
		return nil, err
	}
	items, err := c.epPracticeItems(t)
	if err != nil {
		return nil, err
	}
	var chosen M
	switch {
	case itemKey != nil && *itemKey != "":
		for _, i := range items {
			if str(i["key"]) == *itemKey {
				chosen = i
				break
			}
		}
	case wordID != nil && *wordID != 0 && idx != nil:
		for _, i := range items {
			if i["word_id"] != nil && integer(i["word_id"]) == *wordID && i["sentence_index"] != nil && integer(i["sentence_index"]) == *idx {
				chosen = i
				break
			}
		}
	case wordID != nil && *wordID != 0:
		for _, i := range items {
			if i["word_id"] == nil || integer(i["word_id"]) != *wordID {
				continue
			}
			if i["type"] == "word" {
				chosen = i
				break
			}
			if chosen == nil {
				chosen = i
			}
		}
	}
	if chosen == nil {
		return nil, herr(400, "item is not in this task")
	}
	key, lang, tid := str(chosen["key"]), orS(t["lang"], "en"), epID(t["id"])
	now := time.Now().UTC()
	doneAt := now
	if hasAt && !given.After(now) && !given.Before(now.AddDate(0, 0, -60)) {
		doneAt = given
	}
	if day != "" {
		d, err := time.Parse("2006-01-02", day)
		base, _ := time.Parse("2006-01-02", doneAt.Format("2006-01-02"))
		if err != nil || d.Sub(base).Abs() > 24*time.Hour {
			day = ""
		}
	}
	if day == "" {
		day = doneAt.Local().Format("2006-01-02")
	}
	exam := str(t["kind"]) == "check"
	if exam && answers == nil {
		ex, err := c.epExercise(lang, chosen)
		if err != nil {
			return nil, err
		}
		if ex["kind"] != "say" {
			return nil, herr(400, M{"code": "answer_in_writing"})
		}
	}
	var parts []epPart
	checked := false
	if answers != nil {
		var ok bool
		if score, parts, ok, err = c.epCheck(lang, chosen, answers); err != nil {
			return nil, err
		}
		if !ok {
			return nil, herr(400, "item has no written check")
		}
		checked = true
	}

	epAttemptMu.Lock()
	defer epAttemptMu.Unlock()
	again := false
	if eventID != "" {
		n, err := c.count(`SELECT COUNT(*) FROM study_events WHERE pilot_id=? AND event_id=?`, c.pid(), cut(eventID, 80))
		if err != nil {
			return nil, err
		}
		again = n > 0
	}
	rep, err := c.row(`SELECT * FROM practice_reps WHERE task_id=? AND pilot_id=? AND item_key=?`, tid, c.pid(), key)
	if err != nil {
		return nil, err
	}
	attempts, good, nChecked := integer(rep["attempts"]), integer(rep["good"]), integer(rep["checked"])
	misses, streak, last := integer(rep["misses"]), integer(rep["streak"]), integer(rep["last_score"])
	locked := exam && attempts > 0
	if locked {
		again, score, parts = true, last, nil
	}
	counted := score >= epPass
	if !again {
		attempts++
		last = score
		if counted {
			good++
			nChecked += b2i(checked)
			streak = 0
		} else {
			misses++
			streak++
		}
		if err := c.exec(`INSERT INTO practice_reps(task_id, pilot_id, word_id, item_key, good, checked, misses, streak, attempts, last_score, updated_at)
			VALUES(?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(task_id, pilot_id, item_key) DO UPDATE SET good=excluded.good, checked=excluded.checked,
			misses=excluded.misses, streak=excluded.streak, attempts=excluded.attempts, last_score=excluded.last_score, updated_at=excluded.updated_at`,
			tid, c.pid(), integer(chosen["word_id"]), key, good, nChecked, misses, streak, attempts, last, store.Stamp(doneAt)); err != nil {
			return nil, err
		}
		var at time.Time
		if hasAt {
			at = doneAt
		}
		if err := c.epPracticeLog(tid, lang, chosen, eventID, answers != nil, score, counted, parts, at, day); err != nil {
			return nil, err
		}
	}
	view, err := c.epPracticeView(t)
	if err != nil {
		return nil, err
	}
	vitems := view["items"].([]M)
	var row M
	for _, i := range vitems {
		if str(i["key"]) == key {
			row = i
			break
		}
	}
	if epID(t["pilot_id"]) == c.pid() {
		if err := c.epMarkTask(view, lang); err != nil {
			return nil, err
		}
		stamp := store.Stamp(doneAt)
		if attempts == 1 {
			if err := c.epTaskEvent(t, "started", c.pid(), "", stamp, day); err != nil {
				return nil, err
			}
		}
		if truthy(view["complete"]) {
			if str(t["review"]) == "returned" {
				if err := c.exec(`UPDATE practice_tasks SET review='' WHERE id=? AND pilot_id=?`, tid, c.pid()); err != nil {
					return nil, err
				}
			}
			n, err := c.count(`SELECT COUNT(*) FROM practice_task_events WHERE task_id=? AND kind LIKE 'returned%'`, tid)
			if err != nil {
				return nil, err
			}
			if err := c.epTaskEvent(t, epRoundKind("completed", n+1), c.pid(), "", stamp, day); err != nil {
				return nil, err
			}
		}
	}
	out := []M{}
	for _, p := range parts {
		out = append(out, M{"id": p.id, "ok": p.ok, "answer": p.answer, "why": p.why})
	}
	return M{"ok": true, "locked": locked, "counted": counted, "score": score, "parts": out, "need": epPass, "goal": view["goal"],
		"item_key": key, "word_id": chosen["word_id"], "good": row["good"], "attempts": row["attempts"], "done": row["done"],
		"complete": view["complete"],
		"task": M{"id": view["id"], "done_items": view["done_items"], "total_items": view["total_items"],
			"done_words": view["done_words"], "total_words": view["total_words"], "pct": view["pct"]}}, nil
}

func (c *ctx) epPracticeLog(tid int64, lang string, item M, eventID string, written bool, score int, counted bool, parts []epPart, at time.Time, day string) error {
	ev := func(section, ref string, ok bool) store.StudyEvent {
		return store.StudyEvent{Section: section, Ref: ref, OK: store.Bool(ok), Lang: lang, TaskID: &tid, At: at, Day: day, EventID: eventID}
	}
	n := 0
	for _, p := range parts {
		if p.ref == "" {
			continue
		}
		e := ev("grammar", p.ref, p.ok)
		e.Checked = true
		if n > 0 {
			e.Seconds = store.Float(0)
			if eventID != "" {
				e.EventID = eventID + "#" + itoa(n)
			}
		}
		n++
		if _, err := c.log(e); err != nil {
			return err
		}
	}
	if n > 0 {
		return nil
	}
	wid := integer(item["word_id"])
	if written || lang != "en" {
		ref := orS(epOr(item["source_id"]), epOr(item["label"]))
		if wid != 0 {
			ref = wordKey(wid)
		}
		e := ev("practice", ref, counted)
		e.Checked = written
		if !written {
			e.Score = store.Int(score)
		}
		_, err := c.log(e)
		return err
	}
	created := nowStamp()
	if !at.IsZero() {
		created = store.Stamp(at)
		if eventID == "" {
			eventID = "a:en:" + strconv.FormatInt(at.Round(time.Millisecond).UnixMilli(), 10)
		}
	}
	if err := c.exec(`INSERT INTO english_speech_attempts(pilot_id, word_id, mode, score, ok, created_at) VALUES(?,?,'practice',?,?,?)`,
		c.pid(), wid, score, b2i(counted), created); err != nil {
		return err
	}
	ref := ""
	if wid != 0 {
		ref = wordKey(wid)
	}
	e := ev("practice", ref, counted)
	e.Score, e.Day = store.Int(score), ""
	_, err := c.log(e)
	return err
}

// epMarkTask — закрытый пункт задания отмечается проработанным в курсе.
func (c *ctx) epMarkTask(view M, lang string) error {
	goal := max(1, integer(view["goal"]))
	for _, it := range view["items"].([]M) {
		done, ok := it["passed"]
		if !ok {
			done = it["done"]
		}
		if !truthy(done) {
			continue
		}
		src, label, good := epOr(it["source_id"]), epOr(it["label"]), integer(it["good"])
		var err error
		switch orS(epOr(it["type"]), "word") {
		case "word", "sentence", "cefr", "warehouse":
			ref := epOr(it["word_id"])
			if ref == "" && lang != "en" {
				ref = src
			}
			_, err = c.markWorked(lang, "word", wordKey(orS(ref, label)), good, goal, 0)
		case "verb":
			_, err = c.markWorked("en", "verb", verbKey(orS(src, label)), good, goal, 0)
		case "grammar":
			_, err = c.markWorked(lang, "lesson", lessonKey(orS(src, label)), good, goal, 0)
		}
		if err != nil {
			return err
		}
	}
	return nil
}
