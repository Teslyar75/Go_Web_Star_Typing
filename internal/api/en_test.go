package api_test

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http/httptest"
	"strconv"
	"testing"
)

func enEq(t *testing.T, what string, got, want any) {
	t.Helper()
	g, _ := json.Marshal(got)
	w, _ := json.Marshal(want)
	if string(g) != string(w) {
		t.Fatalf("%s: got %s, want %s", what, g, w)
	}
}

func enM(v any) map[string]any { return v.(map[string]any) }
func enL(v any) []any          { return v.([]any) }
func enN(v any) int            { return int(v.(float64)) }

func TestEnglishCore(t *testing.T) {
	h := setup(t)
	a, b := pilot(t, h, "Alpha"), pilot(t, h, "Bravo")
	const p = "/api/english"

	seed := a.obj("POST", p+"/seed?batch=50", nil)
	enEq(t, "seed", seed["added"], 50)
	a.do(422, "POST", p+"/seed?batch=0", nil)

	words := anon(t, h).list("GET", p+"/words?limit=5", nil)
	enEq(t, "words", len(words), 5)
	enEq(t, "first", enM(words[0])["word"], "the")
	if enN(a.obj("GET", p+"/word-of-day", nil)["id"]) == 0 {
		t.Fatal("word-of-day")
	}

	// Повторение и изоляция прогресса.
	a.obj("POST", p+"/move", J{"word_id": 1, "bin": "favorite"})
	a.do(404, "POST", p+"/move", J{"word_id": 999999, "bin": "favorite"})
	a.do(422, "POST", p+"/move", J{"word_id": 1, "bin": "nope"})
	enEq(t, "fav a", len(a.list("GET", p+"/warehouse?bin=favorite", nil)), 1)
	enEq(t, "fav b", len(b.list("GET", p+"/warehouse?bin=favorite", nil)), 0)
	enEq(t, "due", enM(a.list("GET", p+"/warehouse?limit=3", nil)[0])["id"], 1)
	enEq(t, "inbox b", len(b.list("GET", p+"/warehouse?bin=inbox&limit=3", nil)), 3)

	r := a.obj("POST", p+"/review", J{"word_id": 2, "grade": 3})
	enEq(t, "interval", r["interval"], 1)
	enEq(t, "xp", r["english_xp"], 3)
	a.obj("POST", p+"/review", J{"word_id": 3, "grade": 1})
	a.do(422, "POST", p+"/review", J{"word_id": 3, "grade": 5})
	enEq(t, "log a", len(a.list("GET", p+"/log", nil)), 2)
	enEq(t, "log b", len(b.list("GET", p+"/log", nil)), 0)

	at := a.obj("POST", p+"/attempt", J{"word_id": 3, "score": 90})
	enEq(t, "attempt", at, J{"ok": true, "score": 90, "xp": 5})
	pr := a.obj("GET", p+"/progress", nil)
	enEq(t, "progress xp", pr["xp"], 9)
	enEq(t, "streak", pr["streak_days"], 1)
	enEq(t, "progress b", b.obj("GET", p+"/progress", nil)["xp"], 0)

	// Поиск и наборы.
	enEq(t, "lookup", a.obj("GET", p+"/lookup?q=case", nil)["slug"], "case")
	enEq(t, "lookup dev", a.obj("GET", p+"/lookup?q=dev:case", nil)["slug"], "dev:case")
	enEq(t, "lookup cefr", a.obj("GET", p+"/lookup?q=CD%20player", nil)["word"], "CD player")
	a.do(404, "GET", p+"/lookup?q=zzzzqqqq", nil)
	a.do(422, "GET", p+"/lookup", nil)
	sc := a.obj("GET", p+"/scan?q=dev:case&set=dev-interview", nil)
	enEq(t, "neighbors", len(enL(sc["neighbors"])), 2)

	sets := a.list("GET", p+"/sets", nil)
	enEq(t, "sets", len(sets), 5)
	enEq(t, "open", enM(sets[0])["unlocked"], true)
	enEq(t, "locked", enM(sets[1])["unlocked"], false)
	a.do(403, "GET", p+"/set/top-3000", nil)
	t.Setenv("DEV_PILOTS", "Bravo")
	enEq(t, "dev set", b.obj("GET", p+"/set/dev-interview?limit=2", nil)["unlocked"], true)
	t.Setenv("DEV_PILOTS", "")

	a.obj("POST", p+"/mark", J{"word_id": 4, "mark": "known"})
	enEq(t, "mark slug", a.obj("POST", p+"/mark", J{"slug": "a", "mark": "unknown"})["word_id"], 5)
	a.do(404, "POST", p+"/mark", J{"slug": "zzzzqqqq"})
	kn := a.obj("POST", p+"/known", J{"word_id": 6, "my_tr": "моё"})
	enEq(t, "known", kn["wh_state"], "shelf")
	enEq(t, "my-tr", a.obj("GET", p+"/words/6", nil)["translation"], "моё")
	enEq(t, "word b", b.obj("GET", p+"/words/6", nil)["known"], false)
	a.obj("POST", p+"/word/my-tr", J{"word_id": 6, "my_tr": ""})
	a.obj("POST", p+"/word/to-review", J{"word_id": 7})

	set := a.obj("GET", p+"/set/top-1000?mark=known", nil)
	enEq(t, "known mark", set["total"], 2)
	enEq(t, "marks", enM(set["marks"])["unknown"], 1)
	enEq(t, "b known", b.obj("GET", p+"/set/top-1000?status=known", nil)["total"], 0)
	a.obj("POST", p+"/mark", J{"word_id": 5, "mark": ""})
	main := a.obj("GET", p+"/set/top-1000?mark=main&limit=1&offset=0", nil)
	enEq(t, "main first", enM(enL(main["items"])[0])["id"], 1)
	for _, q := range []string{"sort=alpha", "sort=difficulty", "sort=freq", "sort=random&seed=3", "sort=random&mark=main", "pos=other", "pos=noun&difficulty=easy&length=mid&q=a"} {
		a.obj("GET", p+"/set/top-1000?limit=3&"+q, nil)
	}

	// Склад.
	wh := a.obj("GET", p+"/warehouse/cards", nil)
	enEq(t, "shelf", enM(wh["counts"])["shelf"], 2)
	enEq(t, "shelf b", enM(b.obj("GET", p+"/warehouse/cards", nil)["counts"])["shelf"], 0)
	a.do(400, "GET", p+"/warehouse/cards?state=x", nil)
	q := a.obj("POST", p+"/warehouse/quality", J{"word_id": 6, "group": "A", "score": 50})
	enEq(t, "low", []any{q["result"], q["need"]}, []any{"low", 80})
	q = a.obj("POST", p+"/warehouse/quality", J{"word_id": 6, "group": "A", "score": 90})
	enEq(t, "slot", []any{q["result"], q["key"], q["left_today"]}, []any{"ok", "a0", 3})
	enEq(t, "today", enM(a.obj("GET", p+"/warehouse/cards?state=today", nil)["counts"])["today"], 1)
	a.obj("POST", p+"/warehouse/quality/goal", J{"word_id": 6, "goal": 5})
	a.obj("PUT", p+"/settings", J{"quality_daily_cap": 0})
	for _, g := range []string{"A", "A", "A", "B"} {
		q = a.obj("POST", p+"/warehouse/quality", J{"word_id": 6, "group": g, "score": 95})
	}
	enEq(t, "complete", []any{q["complete"], q["state"], q["stars"]}, []any{true, "done", 2})
	enEq(t, "done", len(enL(a.obj("GET", p+"/warehouse/cards?state=done&diff=2", nil)["cards"])), 1)
	a.obj("POST", p+"/warehouse/move", J{"word_id": 6, "state": "shelf"})
	a.obj("POST", p+"/warehouse/move", J{"word_id": 6, "state": "away"})
	enEq(t, "away", enM(a.obj("GET", p+"/warehouse/cards?state=away", nil)["counts"])["away"], 1)

	enEq(t, "goal", a.obj("POST", p+"/warehouse/goal", J{"word_id": 8, "goal": 1})["goal"], 1)
	a.do(400, "POST", p+"/warehouse/goal", J{"word_id": 8, "goal": 4})
	enEq(t, "sel", a.obj("POST", p+"/warehouse/select", J{"word_id": 8, "sel": []bool{true}})["sel"], []bool{true, false, false})
	wa := a.obj("POST", p+"/warehouse/attempt", J{"word_id": 8, "key": -1, "score": 90})
	enEq(t, "next", wa["next_key"], 0)
	wa = a.obj("POST", p+"/warehouse/attempt", J{"word_id": 8, "key": 0, "score": 90})
	enEq(t, "cleared", enM(wa["result"])["status"], "cleared")

	// Списки.
	lists := a.list("GET", p+"/lists", nil)
	fav := strconv.Itoa(enN(enM(lists[0])["id"]))
	a.do(400, "DELETE", p+"/lists/"+fav, nil)
	l := a.obj("POST", p+"/lists", J{"name": " Мои "})
	enEq(t, "list name", l["name"], "Мои")
	lid := strconv.Itoa(enN(l["id"]))
	a.obj("POST", p+"/lists/"+lid+"/words", J{"word_id": 9})
	enEq(t, "list words", len(a.list("GET", p+"/lists/"+lid+"/words", nil)), 1)
	b.do(404, "GET", p+"/lists/"+lid+"/words", nil)
	b.do(404, "POST", p+"/lists/"+lid+"/words", J{"word_id": 9})
	b.do(404, "DELETE", p+"/lists/"+lid, nil)
	b.do(404, "DELETE", p+"/lists/"+lid+"/words/9", nil)

	// Миссии.
	m := a.obj("POST", p+"/missions/start", J{"mode": "speaking", "source": "list", "list_id": l["id"]})
	enEq(t, "mission list", enM(enL(m["tasks"])[0])["word_id"], 9)
	m = b.obj("POST", p+"/missions/start", J{"mode": "speaking", "source": "list", "list_id": l["id"]})
	enEq(t, "foreign list", m["length"], 10)
	for _, mode := range []string{"random", "speaking", "reading", "questions"} {
		m = a.obj("POST", p+"/missions/start", J{"mode": mode, "set_id": "cefr-b1-1", "length": 8})
		enEq(t, "mission "+mode, m["length"], 8)
		for _, x := range enL(m["tasks"]) {
			task := enM(x)
			if opts, ok := task["options"]; ok && enN(task["answer"]) >= len(enL(opts)) {
				t.Fatalf("bad answer %v", task)
			}
		}
	}
	for _, src := range []string{"due", "favorite", "inbox", "mistakes", "book"} {
		a.obj("POST", p+"/missions/start", J{"mode": "reading", "source": src})
	}
	m = a.obj("POST", p+"/missions/start", J{"mode": "questions", "single": "house"})
	enEq(t, "single", enM(enL(m["tasks"])[0])["word"], "house")

	a.obj("DELETE", p+"/lists/"+lid+"/words/9", nil)
	enEq(t, "empty list", len(a.list("GET", p+"/lists/"+lid+"/words", nil)), 0)
	a.obj("DELETE", p+"/lists/"+lid, nil)

	// Журнал и настройки.
	j := a.obj("GET", p+"/journal", nil)
	enEq(t, "weeks", len(enL(j["weeks"])), 12)
	enEq(t, "mistakes", enM(enL(j["mistakes"])[0])["word_id"], 3)
	enEq(t, "badge", enM(enL(j["badges"])[0])["ok"], true)
	jb := b.obj("GET", p+"/journal", nil)
	enEq(t, "badge b", enM(enL(jb["badges"])[0])["ok"], false)
	enEq(t, "accuracy b", enM(jb["accuracy"])["overall"], nil)
	s := a.obj("PUT", p+"/settings", J{"daily_goal": 50, "asr": false, "unknown": 1})
	enEq(t, "settings", []any{s["daily_goal"], s["asr"], s["unknown"]}, []any{50, false, nil})
	a.do(422, "PUT", p+"/settings", J{"daily_goal": "x"})
	enEq(t, "settings b", b.obj("GET", p+"/settings", nil)["daily_goal"], 30)

	// Книга.
	doc := a.obj("POST", "/api/texts", J{"title": "Book", "lang": "en", "content": "The quick brown fox jumps. Another sentence here."})
	fb := a.obj("POST", p+"/from-book", J{"text_id": doc["id"], "limit": 3})
	enEq(t, "from-book", fb["cards"], 3)
	b.do(404, "POST", p+"/from-book", J{"text_id": doc["id"]})
	a.do(404, "POST", p+"/from-book", J{"text_id": 9999})

	// Речь.
	st := a.obj("GET", p+"/asr/status?lang=de", nil)
	enEq(t, "asr status", []any{st["ok"], st["lang"]}, []any{false, "de"})
	a.do(400, "GET", p+"/asr/status?lang=xx", nil)
	a.do(503, "POST", p+"/asr", J{"expected": "hello"})
	as := a.obj("POST", p+"/asr", J{"expected": "I like tea", "alternatives": []string{"nope", "I like tea"}, "word_id": 10})
	enEq(t, "asr", []any{as["score"], as["passed"], as["transcript"], as["xp"]}, []any{100, true, "I like tea", 5})
	as = a.obj("POST", p+"/asr", J{"expected": "house", "mode": "word", "alternatives": []string{"houses"}})
	enEq(t, "asr word", as["score"], 100)
	as = a.obj("POST", p+"/asr", J{"expected": "Haus", "mode": "word", "lang": "de", "alternatives": []string{"Haus"}})
	enEq(t, "asr de", as["score"], 100)
	as = a.obj("POST", p+"/asr", J{"expected": "house", "alternatives": []string{}})
	enEq(t, "asr empty", as["error"], "no-words")

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("expected", "good morning")
	_ = mw.WriteField("alternatives", `["good morning"]`)
	_ = mw.WriteField("word_id", "11")
	_ = mw.Close()
	req := httptest.NewRequest("POST", p+"/asr", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+a.tok)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	var form map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &form)
	enEq(t, "asr form", form["score"], 100)
}
