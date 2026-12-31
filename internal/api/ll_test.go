package api_test

import (
	"net/url"
	"path/filepath"
	"testing"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/api"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/store"
)

const llIT = "/api/languages/it"

func llO(v any) J     { return v.(map[string]any) }
func llA(v any) []any { return v.([]any) }
func llN(v any) int   { return int(v.(float64)) }

func llFirstSet(t *testing.T, c *client) (string, []string) {
	t.Helper()
	sets := c.list("GET", llIT+"/sets", nil)
	if len(sets) == 0 {
		t.Fatal("no sets")
	}
	id := llO(sets[0])["id"].(string)
	slugs := []string{}
	for _, w := range llA(c.obj("GET", llIT+"/sets/"+id, nil)["items"]) {
		slugs = append(slugs, llO(w)["slug"].(string))
	}
	return id, slugs
}

func TestLLCatalog(t *testing.T) {
	h := setup(t)
	g := anon(t, h)
	langs := llA(g.obj("GET", "/api/languages", nil)["languages"])
	if len(langs) != 5 || llO(langs[0])["level"] != "A1" || llN(llO(langs[0])["segments_total"]) != 10 {
		t.Fatal(langs)
	}
	if len(llA(g.obj("GET", "/api/ui-languages", nil)["languages"])) != 7 {
		t.Fatal("ui languages")
	}
	if len(llO(g.obj("GET", "/api/i18n/en", nil)["strings"])) == 0 {
		t.Fatal("i18n")
	}
	g.do(404, "GET", "/api/i18n/xx", nil)
	g.do(404, "GET", "/api/languages/xx", nil)
	g.do(503, "GET", "/api/languages/IT", nil)

	prof := g.obj("GET", llIT, nil)
	if llN(llO(prof["counts"])["vocab"]) == 0 || llN(llO(prof["counts"])["lessons"]) == 0 {
		t.Fatal(prof)
	}
	set, slugs := llFirstSet(t, g)
	page := g.obj("GET", llIT+"/sets/"+set+"?offset=2&limit=3&mark=main", nil)
	if len(llA(page["items"])) != 3 || llO(llA(page["items"])[0])["slug"] != slugs[2] || page["mark"] != "main" {
		t.Fatal(page)
	}
	g.do(404, "GET", llIT+"/sets/none", nil)
	g.do(422, "GET", llIT+"/sets/"+set+"?limit=500", nil)
	if llN(g.obj("GET", llIT+"/cefr/levels", nil)["total"]) == 0 {
		t.Fatal("cefr")
	}
	if c := g.obj("GET", llIT+"/cefr/a1?page_size=4", nil); c["level"] != "A1" || len(llA(c["words"])) != 4 {
		t.Fatal(c)
	}
	g.do(404, "GET", llIT+"/cefr/z9", nil)
	w := g.obj("GET", llIT+"/words/"+url.PathEscape(slugs[0]), nil)
	if w["slug"] != slugs[0] {
		t.Fatal(w)
	}
	g.obj("GET", llIT+"/lookup?q="+url.QueryEscape(slugs[0]), nil)
	g.do(422, "GET", llIT+"/lookup", nil)
	g.do(404, "GET", llIT+"/words/zzzzqqqqxxxx", nil)
	if g.obj("GET", llIT+"/word-of-day", nil)["word"] == "" {
		t.Fatal("word of day")
	}
	if len(g.list("GET", llIT+"/review?limit=5", nil)) != 5 || len(g.list("GET", llIT+"/warehouse?limit=3", nil)) != 3 {
		t.Fatal("guest queues")
	}
	if len(g.list("GET", llIT+"/lists", nil)) != 0 {
		t.Fatal("guest lists")
	}
	g.do(401, "POST", llIT+"/known", J{"slug": slugs[0]})
	g.do(401, "GET", llIT+"/warehouse/cards", nil)
	g.do(401, "GET", llIT+"/book/hub", nil)
}

func TestLLProgressIsolation(t *testing.T) {
	h := setup(t)
	a, b := pilot(t, h, "Anna"), pilot(t, h, "Boris")
	set, slugs := llFirstSet(t, a)

	k := a.obj("POST", llIT+"/known", J{"slug": slugs[0]})
	if k["known"] != true || k["wh_state"] != "shelf" || llN(k["xp"]) != 2 {
		t.Fatal(k)
	}
	a.obj("POST", llIT+"/mark", J{"slug": slugs[1], "mark": "unknown"})
	a.do(422, "POST", llIT+"/mark", J{"slug": slugs[1], "mark": "maybe"})
	if got := a.obj("GET", llIT+"/lookup?q="+url.QueryEscape(slugs[1]), nil)["mark"]; got != "unknown" {
		t.Fatal("lookup mark", got)
	}
	if got := b.obj("GET", llIT+"/lookup?q="+url.QueryEscape(slugs[1]), nil)["mark"]; got != "" {
		t.Fatal("mark leaked", got)
	}
	a.do(400, "POST", llIT+"/known", J{"slug": "  "})
	view := a.obj("GET", llIT+"/sets/"+set+"?mark=unknown", nil)
	if llN(view["total"]) != 1 || llN(llO(view["marks"])["known"]) != 1 {
		t.Fatal(view)
	}
	if b.obj("GET", llIT+"/words/"+slugs[0], nil)["known"] != false {
		t.Fatal("known leaked")
	}

	pr := a.obj("POST", llIT+"/practice", J{"source": "set", "set_id": set, "length": 6})
	if llN(pr["total"]) != 6 || len(llA(pr["missions"])) != 6 {
		t.Fatal(pr["total"])
	}
	m := llO(llA(pr["missions"])[0])
	if m["prompt"] == "" || len(llA(m["answer"])) != 1 {
		t.Fatal(m)
	}
	a.do(422, "POST", llIT+"/practice", J{})
	a.obj("POST", llIT+"/practice/answer", J{"slug": slugs[2], "ok": false})
	if ms := a.obj("POST", llIT+"/practice", J{"source": "mistakes"}); llA(ms["slugs"])[0] != slugs[2] {
		t.Fatal(ms)
	}
	if ms := b.obj("POST", llIT+"/practice", J{"source": "mistakes"}); llN(ms["total"]) != 0 {
		t.Fatal("mistakes leaked")
	}

	r := a.obj("POST", llIT+"/review", J{"slug": slugs[3], "quality": 4})
	if llN(r["interval"]) != 1 || llN(r["reps"]) != 1 {
		t.Fatal(r)
	}
	a.do(422, "POST", llIT+"/review", J{"slug": slugs[3], "quality": 9})

	a.obj("POST", llIT+"/warehouse/move", J{"slug": slugs[4], "state": "away"})
	a.do(400, "POST", llIT+"/warehouse/move", J{"slug": slugs[4], "state": "lost"})
	at := a.obj("POST", llIT+"/warehouse/attempt", J{"slug": slugs[4], "score": 90, "goal": 5})
	if at["gained"] != true || llN(at["goal"]) != 5 {
		t.Fatal(at)
	}
	cards := a.obj("GET", llIT+"/warehouse/cards?state=today", nil)
	if len(llA(cards["cards"])) != 1 || llN(llO(cards["counts"])["shelf"]) != 1 {
		t.Fatal(cards)
	}
	if len(llA(b.obj("GET", llIT+"/warehouse/cards", nil)["cards"])) != 0 {
		t.Fatal("warehouse leaked")
	}

	st := llO(a.obj("POST", llIT+"/settings", J{"settings": J{"daily_goal": "12", "autoplay": false, "junk": 1}})["settings"])
	if llN(st["daily_goal"]) != 12 || st["autoplay"] != false || st["junk"] != nil {
		t.Fatal(st)
	}
	pa, pb := a.obj("GET", llIT+"/progress", nil), b.obj("GET", llIT+"/progress", nil)
	if llN(llO(pa["today"])["goal"]) != 12 || llN(llO(pb["today"])["goal"]) != 30 || llN(llO(pb["xp"])["total"]) != 0 {
		t.Fatal(pa, pb)
	}
	ov := a.obj("GET", llIT+"/overview", nil)
	if llN(ov["streak"]) != 1 || len(llA(ov["sectors"])) == 0 {
		t.Fatal(ov)
	}
	for _, l := range llA(a.obj("GET", "/api/languages", nil)["languages"]) {
		if row := llO(l); row["code"] == "it" && row["started"] != true {
			t.Fatal(row)
		}
	}
}

func TestLLGrammar(t *testing.T) {
	h := setup(t)
	a, b := pilot(t, h, "Gram"), pilot(t, h, "Other")
	if len(a.list("GET", llIT+"/grammar/levels", nil)) == 0 || len(a.list("GET", llIT+"/grammar/tables?level=a1", nil)) == 0 {
		t.Fatal("grammar catalog")
	}
	list := a.obj("GET", llIT+"/grammar/lessons?level=a1", nil)
	id := llO(llA(list["lessons"])[0])["id"].(string)
	d := a.obj("GET", llIT+"/grammar/lessons/"+id, nil)
	ex := llA(d["exercises"])
	if len(ex) == 0 || len(llA(d["theory"])) == 0 {
		t.Fatal(d)
	}
	first := llO(ex[0])
	bad := a.obj("POST", llIT+"/grammar/check", J{"lesson_id": id, "drill_id": first["id"], "answer": "???"})
	if bad["correct"] != false || bad["feedback"] == "" {
		t.Fatal(bad)
	}
	for _, e := range ex {
		e := llO(e)
		ok := a.obj("POST", llIT+"/grammar/check", J{"lesson_id": id, "drill_id": e["id"], "answer": llA(e["a"])[0]})
		if ok["correct"] != true {
			t.Fatal(ok)
		}
	}
	if a.obj("GET", llIT+"/grammar/lessons/"+id, nil)["worked"] != true || b.obj("GET", llIT+"/grammar/lessons/"+id, nil)["worked"] != false {
		t.Fatal("lesson worked")
	}
	again := llA(a.obj("GET", llIT+"/grammar/lessons?level=a1", nil)["lessons"])
	if llO(again[len(again)-1])["id"] != id {
		t.Fatal("worked lesson should be last")
	}
	a.do(404, "POST", llIT+"/grammar/check", J{"lesson_id": id, "drill_id": "none", "answer": ""})
	a.do(404, "GET", llIT+"/grammar/lessons/none", nil)
	if llN(a.obj("GET", "/api/languages/en/grammar/lessons", nil)["total"]) != 0 {
		t.Fatal("en grammar")
	}

	// Ввод допускает раскрытый умлаут.
	de := "/api/languages/de/grammar/lessons"
	found := false
	for _, l := range llA(a.obj("GET", de+"?level=A1", nil)["lessons"]) {
		for _, e := range llA(a.obj("GET", de+"/"+llO(l)["id"].(string), nil)["exercises"]) {
			if e := llO(e); e["type"] == "fill" && len(llA(e["a"])) > 1 {
				found = true
				break
			}
		}
		if found {
			break
		}
	}
	if !found {
		t.Fatal("no fill variants")
	}
}

func TestLLReading(t *testing.T) {
	h := setup(t)
	a, b := pilot(t, h, "Reader1"), pilot(t, h, "Reader2")
	q := llA(a.obj("GET", llIT+"/reading/queue", nil)["items"])
	if len(q) == 0 {
		t.Fatal("empty reading queue")
	}
	slug := llO(q[1])["slug"].(string)
	s := a.obj("GET", llIT+"/reading/sentences/"+slug, nil)
	text := llO(llA(s["sentences"])[0])["text"].(string)

	low := a.obj("POST", llIT+"/reading/record", J{"slug": slug, "score": 10})
	if low["result"] != "low" || low["slot_key"] != "b00" {
		t.Fatal(low)
	}
	ok := a.obj("POST", llIT+"/reading/record", J{"slug": slug, "alternatives": []string{text}})
	if ok["result"] != "ok" || llN(ok["score"]) != 100 || llN(ok["quality_filled"]) != 1 {
		t.Fatal(ok)
	}
	second := a.obj("POST", llIT+"/reading/record", J{"slug": slug, "score": 90})
	if second["slot_key"] != "b01" {
		t.Fatal(second)
	}
	s = a.obj("GET", llIT+"/reading/sentences/"+slug, nil)
	if llO(llA(s["sentences"])[0])["quality_done"] != true {
		t.Fatal(s)
	}
	if llO(llA(a.obj("GET", llIT+"/reading/queue", nil)["items"])[0])["slug"] != slug {
		t.Fatal("started card should lead")
	}
	if llN(b.obj("GET", llIT+"/reading/sentences/"+slug, nil)["quality_filled"]) != 0 {
		t.Fatal("reading leaked")
	}
	a.do(404, "POST", llIT+"/reading/record", J{"slug": "none"})
}

func TestLLLists(t *testing.T) {
	h := setup(t)
	a, b := pilot(t, h, "Lister"), pilot(t, h, "Stranger")
	_, slugs := llFirstSet(t, a)
	l := a.obj("POST", llIT+"/lists", J{"name": "  Мои  "})
	if l["name"] != "Мои" || l["kind"] != "custom" {
		t.Fatal(l)
	}
	id := l["id"].(string)
	base := llIT + "/lists/" + id
	a.obj("POST", base+"/words", J{"slug": slugs[0]})
	if r := a.obj("POST", base+"/words", J{"slug": slugs[0]}); llN(r["count"]) != 1 {
		t.Fatal(r)
	}
	a.do(404, "POST", base+"/words", J{"slug": "none"})
	if len(llA(a.obj("GET", base+"/words", nil)["items"])) != 1 {
		t.Fatal("list words")
	}
	if len(b.list("GET", llIT+"/lists", nil)) != 1 {
		t.Fatal("list leaked")
	}
	b.do(404, "GET", base+"/words", nil)
	b.do(404, "DELETE", base, nil)
	if r := a.obj("DELETE", base+"/words/"+slugs[0], nil); llN(r["count"]) != 0 {
		t.Fatal(r)
	}
	a.do(400, "DELETE", llIT+"/lists/favorites", nil)
	a.obj("DELETE", base, nil)
	if len(a.list("GET", llIT+"/lists", nil)) != 1 {
		t.Fatal("list not deleted")
	}
	a.do(422, "POST", llIT+"/lists", J{"name": ""})
}

func TestLLBook(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "book.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	h := api.New(db, []byte("01234567890123456789012345678901xx"), false)
	a, b := pilot(t, h, "Booker"), pilot(t, h, "Nobody")
	doc := a.obj("POST", "/api/texts", J{"title": "Libro", "lang": "it",
		"content": "Il gatto dorme sul divano. La casa è molto grande oggi."})
	tid := llN(doc["id"])
	if _, err := db.SQL.Exec(`UPDATE segments SET translation='перевод' WHERE text_id=?`, tid); err != nil {
		t.Fatal(err)
	}
	b.do(404, "POST", llIT+"/book/sync", J{"text_id": tid})
	s := a.obj("POST", llIT+"/book/sync", J{})
	if llN(s["books"]) != 1 || llN(s["added"]) == 0 || llN(s["ready"]) != llN(s["added"]) {
		t.Fatal(s)
	}
	if s2 := a.obj("POST", llIT+"/book/sync", J{"text_id": tid}); llN(s2["added"]) != 0 {
		t.Fatal(s2)
	}
	hub := a.list("GET", llIT+"/book/hub", nil)
	if len(hub) != 1 || llN(llO(hub[0])["due"]) != llN(s["added"]) {
		t.Fatal(hub)
	}
	if len(a.list("GET", "/api/languages/de/book/hub", nil)) != 0 {
		t.Fatal("foreign language book")
	}
	queue := a.list("GET", llIT+"/book/queue", nil)
	card := llO(queue[0])
	cid := llN(card["id"])
	sp := a.obj("POST", llIT+"/book/speech", J{"card_id": cid, "alternatives": []string{card["original"].(string)}})
	if sp["ok"] != true || llN(sp["score"]) != 100 || len(llA(sp["marks"])) == 0 {
		t.Fatal(sp)
	}
	gr := a.obj("POST", llIT+"/book/grade", J{"card_id": cid, "grade": 1})
	if gr["repeat"] != true || llN(gr["interval"]) != 1 {
		t.Fatal(gr)
	}
	a.do(422, "POST", llIT+"/book/grade", J{"card_id": cid, "grade": 6})
	b.do(404, "POST", llIT+"/book/grade", J{"card_id": cid, "grade": 3})
	b.do(404, "POST", llIT+"/book/speech", J{"card_id": cid, "score": 90})
	if len(b.list("GET", llIT+"/book/queue", nil)) != 0 || len(b.list("GET", llIT+"/book/hub", nil)) != 0 {
		t.Fatal("book leaked")
	}
	if len(a.list("GET", llIT+"/book/queue?due_only=false&limit=1", nil)) != 1 {
		t.Fatal("queue limit")
	}
}
