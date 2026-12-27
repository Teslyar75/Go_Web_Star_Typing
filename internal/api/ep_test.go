package api_test

import (
	"fmt"
	"net/http"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/api"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/gate"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/store"
)

const epBase = "/api/english"

func epSetup(t *testing.T) (http.Handler, *store.DB) {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "epBase.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	secret := []byte("01234567890123456789012345678901xx")
	return gate.New(&gate.Gate{
		Quota: quotaOK{}, Secret: secret, MaxBody: 1 << 20, Native: api.New(db, secret, false), NoPython: true,
		Problems: func() []string { return nil },
	}, fstest.MapFS{"index.html": {Data: []byte("<app>")}}), db
}

func epExec(t *testing.T, db *store.DB, q string, args ...any) {
	t.Helper()
	if _, err := db.SQL.Exec(q, args...); err != nil {
		t.Fatal(err)
	}
}

func epM(v any) map[string]any { return v.(map[string]any) }
func epL(v any) []any          { return v.([]any) }
func epN(v any) int            { return int(v.(float64)) }

func epEq(t *testing.T, what string, got, want any) {
	t.Helper()
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("%s: got %v, want %v", what, got, want)
	}
}

func TestEpBook(t *testing.T) {
	h, db := epSetup(t)
	a, b := pilot(t, h, "Alpha"), pilot(t, h, "Bravo")
	anon(t, h).do(401, "GET", epBase+"/book/hub", nil)

	doc := a.obj("POST", "/api/texts", J{"title": "Voyage", "lang": "en",
		"content": "The starship crosses the quiet nebula. Navigation systems are online now."})
	tid := epN(doc["id"])
	epExec(t, db, `UPDATE segments SET translation='Перевод' WHERE text_id=?`, tid)

	hub := a.list("GET", epBase+"/book/hub", nil)
	epEq(t, "hub", len(hub), 1)
	epEq(t, "hub before", epM(hub[0])["total"], 0)

	s := a.obj("POST", epBase+"/book/sync", J{})
	epEq(t, "added", s["added"], 2)
	epEq(t, "ready", s["ready"], 2)
	epEq(t, "resync", a.obj("POST", epBase+"/book/sync", J{"text_id": tid})["added"], 0)
	epEq(t, "due", epM(a.list("GET", epBase+"/book/hub", nil)[0])["due"], 2)

	q := a.list("GET", epBase+"/book/queue", nil)
	epEq(t, "queue", len(q), 2)
	card := epM(q[0])
	id := epN(card["id"])
	r := a.obj("POST", epBase+"/book/speech", J{"card_id": id, "alternatives": []string{card["original"].(string)}})
	epEq(t, "speech ok", r["ok"], true)
	epEq(t, "interval", r["interval"], 1)
	r = a.obj("POST", epBase+"/book/grade", J{"card_id": id, "grade": 3})
	epEq(t, "grade", r["interval"], 6)
	r = a.obj("POST", epBase+"/book/grade", J{"card_id": id, "grade": 1})
	epEq(t, "repeat", r["repeat"], true)
	a.do(422, "POST", epBase+"/book/grade", J{"card_id": id, "grade": 9})
	epEq(t, "due queue", len(a.list("GET", epBase+"/book/queue", nil)), 1)
	epEq(t, "all queue", len(a.list("GET", epBase+"/book/queue?due_only=false", nil)), 2)

	epEq(t, "b hub", len(b.list("GET", epBase+"/book/hub", nil)), 0)
	epEq(t, "b queue", len(b.list("GET", epBase+"/book/queue", nil)), 0)
	b.do(404, "POST", epBase+"/book/sync", J{"text_id": tid})
	b.do(404, "POST", epBase+"/book/speech", J{"card_id": id, "score": 90})
	b.do(404, "POST", epBase+"/book/grade", J{"card_id": id, "grade": 3})
}

func TestEpCefrAndFormation(t *testing.T) {
	h, db := epSetup(t)
	a, b := pilot(t, h, "Alpha"), pilot(t, h, "Bravo")

	counts := a.obj("GET", epBase+"/cefr/counts", nil)
	epEq(t, "levels", len(epL(counts["levels"])), 8)
	lv := a.obj("GET", epBase+"/cefr/A1", nil)
	words := epL(lv["words"])
	epEq(t, "page", len(words), 24)
	w := epM(words[0])
	wid := epN(w["id"])
	if wid == 0 {
		t.Fatal("word id not attached")
	}
	epEq(t, "locked", a.obj("GET", epBase+"/cefr/A2", nil)["unlocked"], false)
	a.do(404, "GET", epBase+"/cefr/Z9", nil)

	epExec(t, db, `INSERT INTO card_progress(pilot_id, word_id, ease, interval, reps, due, bin, english_xp, known, my_tr, mark, returned_at, wh_state, wh_runs, wh_goal, wh_stars, wh_avg, wh_q, wh_run)
		VALUES(?,?,2.5,0,0,'2026-01-01','learned',0,1,'','known',0,'',0,2,0,0,'','')`, a.id, wid)
	epEq(t, "a known", a.obj("GET", epBase+"/cefr/levels", nil)["known"], 1)
	epEq(t, "b known", b.obj("GET", epBase+"/cefr/levels", nil)["known"], 0)
	epEq(t, "a card", epM(epL(a.obj("GET", epBase+"/cefr/A1", nil)["words"])[0])["known"], true)
	epEq(t, "b card", epM(epL(b.obj("GET", epBase+"/cefr/A1", nil)["words"])[0])["known"], false)
	epEq(t, "a mark", a.obj("GET", epBase+"/cefr/A1?mark=known", nil)["total"], 1)
	epEq(t, "b mark", b.obj("GET", epBase+"/cefr/A1?mark=known", nil)["total"], 0)

	epEq(t, "ensure", a.obj("POST", epBase+"/ensure-word", J{"word": w["word"]})["id"], wid)
	nw := a.obj("POST", epBase+"/ensure-word", J{"word": "zzqqxx", "translation": "т"})
	epEq(t, "ensure again", b.obj("POST", epBase+"/ensure-word", J{"word": "zzqqxx"})["id"], nw["id"])
	a.do(400, "POST", epBase+"/ensure-word", J{"word": " "})

	wf := a.obj("GET", epBase+"/word-formation", nil)
	eid := epM(epL(wf["entries"])[0])["id"]
	a.obj("POST", epBase+"/word-formation/known", J{"entry_id": eid})
	epEq(t, "rep", a.obj("POST", epBase+"/word-formation/rep", J{"entry_id": eid, "score": 90})["reps"], 1)
	epEq(t, "low rep", a.obj("POST", epBase+"/word-formation/rep", J{"entry_id": eid, "score": 80})["counted"], false)
	a.obj("POST", epBase+"/word-formation/target", J{"target": 10})
	a.do(400, "POST", epBase+"/word-formation/target", J{"target": 7})
	wa, wb := a.obj("GET", epBase+"/word-formation", nil), b.obj("GET", epBase+"/word-formation", nil)
	epEq(t, "a target", wa["rep_target"], 10)
	epEq(t, "b target", wb["rep_target"], 5)
	epEq(t, "a wf", epM(epL(wa["entries"])[0])["known"], true)
	epEq(t, "b wf", epM(epL(wb["entries"])[0])["known"], false)
	epEq(t, "b reps", epM(epL(wb["entries"])[0])["reps"], 0)

	ha, hb := a.obj("GET", epBase+"/hub-stats", nil), b.obj("GET", epBase+"/hub-stats", nil)
	epEq(t, "hub a", epM(ha["word_formation"])["known"], 1)
	epEq(t, "hub b", epM(hb["word_formation"])["known"], 0)
	epEq(t, "hub cefr", epM(ha["cefr"])["known"], 1)
	anon(t, h).obj("GET", epBase+"/hub-stats", nil)
}

func TestEpGrammar(t *testing.T) {
	h := setup(t)
	a, b := pilot(t, h, "Alpha"), pilot(t, h, "Bravo")
	idx := a.obj("GET", epBase+"/grammar/index", nil)
	epEq(t, "sources", len(epL(idx["sources"])), 2)
	a.do(400, "GET", epBase+"/grammar/index?source=x", nil)
	a.do(404, "GET", epBase+"/grammar/lessons/u999", nil)
	a.do(400, "GET", epBase+"/grammar/lessons/zz", nil)

	l := a.obj("GET", epBase+"/grammar/lessons/u001", nil)
	if len(epL(l["vocabulary"])) == 0 {
		t.Fatal("no vocabulary")
	}
	ex := epM(epL(l["exercises"])[0])
	r := a.obj("POST", epBase+"/grammar/check", J{"lesson_id": "u001", "drill_id": ex["id"], "answer": "nope nope"})
	epEq(t, "wrong", r["correct"], false)
	r = a.obj("POST", epBase+"/grammar/check", J{"lesson_id": "u001", "drill_id": ex["id"], "answer": r["correct_answer"]})
	epEq(t, "right", r["correct"], true)
	a.do(404, "POST", epBase+"/grammar/check", J{"lesson_id": "u001", "drill_id": "e999", "answer": "x"})

	epEq(t, "a worked", epM(epL(a.obj("GET", epBase+"/grammar/lessons/u001", nil)["exercises"])[0])["worked"], true)
	epEq(t, "b worked", epM(epL(b.obj("GET", epBase+"/grammar/lessons/u001", nil)["exercises"])[0])["worked"], false)
	a.obj("GET", epBase+"/grammar/lessons/adv001", nil)
}

func TestEpVerbs(t *testing.T) {
	h := setup(t)
	a, b := pilot(t, h, "Alpha"), pilot(t, h, "Bravo")
	list := a.obj("GET", epBase+"/verbs?limit=5", nil)
	epEq(t, "list", len(epL(list["items"])), 5)

	a.obj("POST", epBase+"/verbs/mark", J{"lemma": "Go", "mark": "known"})
	a.do(422, "POST", epBase+"/verbs/mark", J{"lemma": "go", "mark": "x"})
	epEq(t, "a marks", epM(a.obj("GET", epBase+"/verbs/marks", nil)["marks"])["go"], "known")
	epEq(t, "b marks", len(epM(b.obj("GET", epBase+"/verbs/marks", nil)["marks"])), 0)
	epEq(t, "a view", a.obj("GET", epBase+"/verbs?view=known", nil)["total"], 1)
	epEq(t, "b view", b.obj("GET", epBase+"/verbs?view=known", nil)["total"], 0)

	a.obj("POST", epBase+"/verbs/score", J{"lemma": "take", "tense": "past_simple", "score": 90})
	epEq(t, "best", a.obj("POST", epBase+"/verbs/score", J{"lemma": "take", "tense": "past_simple", "score": 40})["best_score"], 90)
	epEq(t, "b scores", len(epM(b.obj("GET", epBase+"/verbs/scores", nil)["scores"])), 0)

	p := a.obj("POST", epBase+"/verbs/progress", J{"lemma": "make", "step": 2, "score": 85})
	epEq(t, "step", epM(epL(epM(p["item"])["steps"])[2])["status"], "mastered")
	a.do(422, "POST", epBase+"/verbs/progress", J{"lemma": "make", "mark": "known"})
	da, dbb := a.obj("GET", epBase+"/verbs/make", nil), b.obj("GET", epBase+"/verbs/make", nil)
	epEq(t, "tenses", len(epL(da["tenses"])), 12)
	epEq(t, "a info", epM(epM(da["item"])["info"])["status"], "in_progress")
	epEq(t, "b info", epM(epM(dbb["item"])["info"])["status"], "not_started")
	a.do(404, "GET", epBase+"/verbs/zzzz", nil)

	cj := a.obj("GET", epBase+"/verbs/go/conjugation", nil)
	epEq(t, "conj", epM(epM(epM(cj["tables"])["affirmative"])["past_simple"])["I"], "I went")
	epEq(t, "q", epM(epM(epM(cj["tables"])["question"])["present_simple"])["he"], "Does he go?")
}

func TestEpPhrasal(t *testing.T) {
	h := setup(t)
	a, b := pilot(t, h, "Alpha"), pilot(t, h, "Bravo")
	all := a.obj("GET", epBase+"/phrasal-verbs", nil)
	v := epM(epL(all["verbs"])[0])
	e := epM(epL(v["entries"])[0])
	id := e["id"]
	epEq(t, "by verb", len(epL(a.obj("GET", epBase+"/phrasal-verbs/"+v["verb"].(string), nil)["verbs"])), 1)
	if len(epL(a.obj("GET", epBase+"/phrasal-verbs/search?q="+v["verb"].(string), nil)["results"])) == 0 {
		t.Fatal("search empty")
	}
	a.do(422, "GET", epBase+"/phrasal-verbs/search", nil)

	a.obj("POST", epBase+"/phrasal-verbs/known", J{"entry_id": id, "known": true})
	epEq(t, "a known", len(epL(a.obj("GET", epBase+"/phrasal-verbs/known", nil)["known_ids"])), 1)
	epEq(t, "b known", len(epL(b.obj("GET", epBase+"/phrasal-verbs/known", nil)["known_ids"])), 0)
	epEq(t, "rep", a.obj("POST", epBase+"/phrasal-verbs/reps", J{"entry_id": id, "score": 90})["count"], 1)
	epEq(t, "b rep", b.obj("POST", epBase+"/phrasal-verbs/reps", J{"entry_id": id, "score": 10})["count"], 0)
	a.obj("POST", epBase+"/phrasal-verbs/rep-target", J{"target": 15})
	a.do(422, "POST", epBase+"/phrasal-verbs/rep-target", J{"target": 3})
	epEq(t, "a target", a.obj("GET", epBase+"/phrasal-verbs", nil)["rep_target"], 15)
	epEq(t, "b target", b.obj("GET", epBase+"/phrasal-verbs", nil)["rep_target"], 5)
	epEq(t, "unmark", len(epL(a.obj("POST", epBase+"/phrasal-verbs/known", J{"entry_id": id, "known": false})["known_ids"])), 0)
}

func TestEpPractice(t *testing.T) {
	h, db := epSetup(t)
	a, b := pilot(t, h, "Alpha"), pilot(t, h, "Bravo")
	anon(t, h).do(401, "GET", epBase+"/practice/tasks", nil)
	w := a.obj("POST", epBase+"/ensure-word", J{"word": "house"})
	wid := epN(w["id"])
	wk := fmt.Sprintf("w:%d", wid)

	task := a.obj("POST", epBase+"/practice/tasks", J{"title": "T", "goal": 1, "items": []J{
		{"type": "word", "word_id": wid, "label": "house"},
		{"type": "verb", "source_id": "go", "label": "go"},
	}})
	u := fmt.Sprintf("%s/practice/tasks/%d", epBase, epN(task["id"]))
	epEq(t, "items", task["total_items"], 2)
	epEq(t, "state", task["state"], "new")

	for _, m := range []string{"GET", "DELETE"} {
		b.do(403, m, u, nil)
	}
	b.do(403, "PUT", u, J{"title": "X"})
	b.do(403, "GET", u+"/events", nil)
	b.do(403, "GET", u+"/exercise?key="+wk, nil)
	b.do(403, "POST", u+"/attempt", J{"item_key": wk, "score": 100})
	epEq(t, "b list", len(epL(b.obj("GET", epBase+"/practice/tasks", nil)["tasks"])), 0)
	epEq(t, "b pack", len(epL(b.obj("GET", epBase+"/practice/pack", nil)["tasks"])), 0)
	a.do(403, "POST", epBase+"/practice/tasks", J{"title": "X", "pilot_id": b.id})
	a.do(400, "POST", epBase+"/practice/tasks", J{"title": "X", "word_ids": []int{9999999}})

	pack := epM(epL(a.obj("GET", epBase+"/practice/pack", nil)["tasks"])[0])
	epEq(t, "pack", len(epL(pack["exercises"])), 2)
	ex := a.obj("GET", u+"/exercise?key="+wk, nil)
	epEq(t, "kind", ex["kind"], "word")

	r := a.obj("POST", u+"/attempt", J{"item_key": wk, "answers": J{"text": "qqq"}, "event_id": "e1"})
	epEq(t, "miss", r["counted"], false)
	r = a.obj("POST", u+"/attempt", J{"item_key": wk, "answers": J{"text": "qqq"}, "event_id": "e1"})
	epEq(t, "dedup", r["attempts"], 1)
	r = a.obj("POST", u+"/attempt", J{"word_id": wid, "answers": J{"text": ex["label"]}})
	epEq(t, "hit", r["score"], 100)
	r = a.obj("POST", u+"/attempt", J{"item_key": "verb:go:go", "answers": J{"v2": "went", "v3": "gone"}})
	epEq(t, "complete", r["complete"], true)
	epEq(t, "done", a.obj("GET", u, nil)["state"], "done")
	epEq(t, "events", len(epL(a.obj("GET", u+"/events", nil)["events"])), 3)

	epEq(t, "update", a.obj("PUT", u, J{"title": "T2", "word_ids": []int{wid}})["title"], "T2")
	a.obj("DELETE", u, nil)
	a.do(404, "GET", u, nil)

	// Учитель назначает срез ученику.
	epExec(t, db, `CREATE TABLE teacher_groups(id INTEGER PRIMARY KEY, teacher_id INTEGER, name TEXT)`)
	epExec(t, db, `CREATE TABLE teacher_group_members(id INTEGER PRIMARY KEY, group_id INTEGER, pilot_id INTEGER)`)
	epExec(t, db, `UPDATE pilots SET is_teacher=1 WHERE id=?`, a.id)
	epExec(t, db, `INSERT INTO teacher_groups VALUES(1,?,'G')`, a.id)
	epExec(t, db, `INSERT INTO teacher_group_members(group_id, pilot_id) VALUES(1,?)`, b.id)
	task = a.obj("POST", epBase+"/practice/tasks", J{"title": "Exam", "pilot_id": b.id, "kind": "check", "word_ids": []int{wid}})
	u = fmt.Sprintf("%s/practice/tasks/%d", epBase, epN(task["id"]))
	epEq(t, "open", b.obj("GET", epBase+"/practice/count", nil)["open"], 1)
	epEq(t, "hidden", b.obj("GET", u+"/exercise?key="+wk, nil)["label"], "")
	b.do(403, "DELETE", u, nil)
	b.do(400, "POST", u+"/attempt", J{"item_key": wk, "score": 100})
	r = b.obj("POST", u+"/attempt", J{"item_key": wk, "answers": J{"text": "house"}})
	epEq(t, "exam", r["complete"], true)
	epEq(t, "locked", b.obj("POST", u+"/attempt", J{"item_key": wk, "answers": J{"text": "x"}})["locked"], true)
	epEq(t, "result", a.obj("GET", u, nil)["result"], 100)
	epEq(t, "closed", b.obj("GET", epBase+"/practice/count", nil)["open"], 0)
}
