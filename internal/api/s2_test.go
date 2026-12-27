package api_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/api"
)

func s2N(v any) float64 { f, _ := v.(float64); return f }
func s2O(v any) J       { m, _ := v.(J); return m }
func s2L(v any) []any   { l, _ := v.([]any); return l }

func s2Eq(t *testing.T, got, want any) {
	t.Helper()
	g, _ := json.Marshal(got)
	w, _ := json.Marshal(want)
	if string(g) != string(w) {
		t.Fatalf("got %s, want %s", g, w)
	}
}

func s2Detail(t *testing.T, c *client, code int, method, url string, body any, detail string) {
	t.Helper()
	s2Eq(t, s2O(c.do(code, method, url, body))["detail"], detail)
}

func TestS2Journal(t *testing.T) {
	h := setup(t)
	a, b, g := pilot(t, h, "Alpha"), pilot(t, h, "Beta"), anon(t, h)
	g.do(401, "GET", "/api/journal/days", nil)
	g.do(401, "POST", "/api/journal", J{"events": []any{}})

	now := float64(time.Now().Unix()) - 4000
	events := []any{}
	for i, d := range []float64{0, 20, 50, 410} {
		events = append(events, J{"id": fmt.Sprintf("e%d-x", i), "at": now + d, "section": "review", "lang": "fr", "ok": i != 1})
	}
	events = append(events, "?", J{"id": "bad", "at": "вчера", "section": "review"})
	s2Eq(t, a.obj("POST", "/api/journal", J{"events": events}), J{"taken": 4, "added": 4, "skipped": 2})
	s2Eq(t, a.obj("POST", "/api/journal", J{"events": events}), J{"taken": 4, "added": 0, "skipped": 2})

	out := a.obj("GET", "/api/journal/days?lang=fr&days=3", nil)
	s2Eq(t, out["sections"], []J{{"section": "review", "items": 4, "good": 3, "seconds": 50}})
	s2Eq(t, out["clients"], J{"mobile": 4})
	s2Eq(t, a.obj("GET", "/api/journal/days?lang=it", nil)["days"], []any{})
	s2Eq(t, b.obj("GET", "/api/journal/days", nil)["days"], []any{})
	s2Eq(t, b.obj("POST", "/api/journal", J{"events": events[:1]})["added"], 1)

	a.do(422, "POST", "/api/journal", J{})
	a.do(422, "GET", "/api/journal/days?days=0", nil)
	a.do(422, "GET", "/api/journal/days?lang=abcdefghi", nil)

	// Тот же заход из /api/sessions не считается второй раз.
	run := J{"mode": "cargo", "chars": 120, "typed": 125, "errors": 3, "cpm": 210.55, "elapsed": 34.2}
	a.obj("POST", "/api/sessions", J{"mode": "cargo", "lang": "ru", "chars": 120, "typed": 125, "errors": 3, "cpm": 210.55, "elapsed": 34.2, "acc": 97})
	s2Eq(t, a.obj("POST", "/api/journal", J{"events": []J{{"id": "x-run", "at": now, "section": "typing", "lang": "ru", "run": run}}}),
		J{"taken": 1, "added": 0, "skipped": 0})
	s2Eq(t, a.obj("GET", "/api/journal/days?lang=ru", nil)["sections"], []J{{"section": "typing", "items": 1, "good": 1, "seconds": 34}})
}

func TestS2Missions(t *testing.T) {
	h := setup(t)
	a, b, g := pilot(t, h, "Alpha"), pilot(t, h, "Beta"), anon(t, h)
	if ms := g.list("GET", "/api/missions", nil); len(ms) != 5 || s2O(ms[0])["done"] != false {
		t.Fatal(ms)
	}
	s2Detail(t, a, 400, "POST", "/api/missions/m_first/claim", nil, "mission not complete")
	s2Detail(t, a, 404, "POST", "/api/missions/nope/claim", nil, "unknown mission")
	a.obj("POST", "/api/sessions", J{"chars": 40, "typed": 40, "cpm": 160, "acc": 100, "key_stats": J{"q": []int{6, 2}, "toolong": []int{9, 9}}})
	s2Eq(t, s2O(a.list("GET", "/api/missions", nil)[0])["done"], true)
	s2Eq(t, s2O(b.list("GET", "/api/missions", nil)[0])["done"], false)
	s2Eq(t, a.obj("POST", "/api/missions/m_first/claim", nil)["reward_xp"], 10)
	s2Detail(t, a, 400, "POST", "/api/missions/m_first/claim", nil, "already claimed")
	s2Eq(t, a.list("GET", "/api/missions/key-errors", nil), []J{{"key": "q", "hits": 6, "errors": 2, "rate": 0.25}})
	s2Eq(t, b.list("GET", "/api/missions/key-errors", nil), []any{})

	ds := a.list("GET", "/api/missions/drills?lang=en", nil)
	if len(ds) != 10 || s2O(ds[0])["unlocked"] != true || s2O(ds[1])["unlocked"] != false {
		t.Fatal(ds)
	}
	s2Eq(t, s2O(a.list("GET", "/api/missions/drills?lang=ru-RU", nil)[0])["id"], "ru-01")
	s2Detail(t, a, 403, "POST", "/api/missions/drills/en-02/start", nil, "drill locked")
	s2Detail(t, a, 404, "POST", "/api/missions/drills/xx/start", nil, "unknown drill")
	st := g.obj("POST", "/api/missions/drills/en-01/start", nil)
	if text := st["text"].(string); len(text) < 100 || strings.Trim(text, "fj ") != "" {
		t.Fatal(text)
	}
	for _, lang := range []string{"en", "ru"} {
		for _, d := range a.list("GET", "/api/missions/drills?unlock_all=1&lang="+lang, nil) {
			id := s2O(d)["id"].(string)
			if text := a.obj("POST", "/api/missions/drills/"+id+"/start?unlock_all=true", nil)["text"].(string); len(text) < 100 {
				t.Fatal(id, text)
			}
		}
	}

	g.do(401, "POST", "/api/missions/drills/en-01/complete", J{"acc": 99, "cpm": 80})
	a.do(422, "POST", "/api/missions/drills/en-01/complete", J{"acc": 99})
	done := a.obj("POST", "/api/missions/drills/en-01/complete", J{"acc": 99, "cpm": 80, "chars": 100, "key_stats": J{"j": []int{8, 2}}})
	s2Eq(t, done["stars"], 3)
	s2Eq(t, done["xp_gained"], 29)
	s2Eq(t, done["next_id"], "en-02")
	again := a.obj("POST", "/api/missions/drills/en-01/complete", J{"acc": 93, "cpm": 10, "chars": 100})
	s2Eq(t, again["best_stars"], 3)
	s2Eq(t, again["xp_gained"], 3)
	ds = a.list("GET", "/api/missions/drills", nil)
	s2Eq(t, s2O(ds[0])["attempts"], 2)
	s2Eq(t, s2O(ds[1])["unlocked"], true)
	s2Eq(t, s2O(b.list("GET", "/api/missions/drills", nil)[1])["unlocked"], false)

	sum := a.obj("GET", "/api/sessions/summary", nil)
	s2Eq(t, []any{sum["missions_done"], sum["mission_stars"]}, []int{1, 3})
	s2Eq(t, b.obj("GET", "/api/sessions/summary", nil)["missions_done"], 0)

	rep := a.obj("POST", "/api/missions/repair/start", J{"lang": "en"})
	s2Eq(t, rep["keys"], "qj")
	s2Eq(t, b.obj("POST", "/api/missions/repair/start", J{"lang": "ru", "weak": []string{"ж"}})["keys"], "ж")

	t.Setenv("DEV_PILOTS", "Beta")
	s2Eq(t, s2O(b.list("GET", "/api/missions/drills", nil)[9])["unlocked"], true)
}

func TestS2Portal(t *testing.T) {
	var calls atomic.Int32
	var status atomic.Int32
	status.Store(200)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/users/Zen/profile" {
			w.WriteHeader(404)
			return
		}
		w.WriteHeader(int(status.Load()))
		fmt.Fprintf(w, `{"data":{"name":"Zen","xp":1000,"typingStats":{"completedTests":100,"startedTests":120,"timeTyping":7200},
			"personalBests":{"time":{"15":[{"wpm":90.4,"acc":97,"language":"english"}],"30":[{"wpm":80,"acc":96}]}},
			"streak":3,"maxStreak":10,"testActivity":{"testsByDays":[5,0,7],"lastDay":%d}}}`, time.Now().UnixMilli())
	}))
	defer srv.Close()
	old := api.MonkeytypeURL
	api.MonkeytypeURL = srv.URL
	defer func() { api.MonkeytypeURL = old }()

	h := setup(t)
	a, b := pilot(t, h, "Alpha"), pilot(t, h, "Beta")
	s := a.obj("GET", "/api/portal/stats", nil)
	if s["mt"] != nil || s["average_pace"] != nil || s["fetched_at"] != nil {
		t.Fatal(s)
	}
	s2Eq(t, s["sync"], J{})
	s2Eq(t, a.obj("POST", "/api/portal/mt-sync", nil)["sync"], J{"status": "no_username"})
	s2Eq(t, a.obj("POST", "/api/portal/started", nil), J{"started": 1})
	a.do(422, "POST", "/api/portal/results", J{"wpm": 501})
	s = a.obj("POST", "/api/portal/results", J{"mode": "time", "mode2": 15, "wpm": 70, "acc": 95, "time": 15, "chars": J{"correct": 80}})
	ours := s2O(s["ours"])
	s2Eq(t, []any{ours["tests"], ours["started"], ours["streak"], ours["avg_acc"], s["average_pace"]}, []int{1, 1, 1, 95, 70})
	if len(s2L(ours["activity"])) != 365 {
		t.Fatal("activity")
	}

	a.obj("PUT", "/api/portal/mt-user", J{"username": " Zen "})
	s = a.obj("POST", "/api/portal/mt-sync", nil)
	s2Eq(t, s["sync"], J{"status": "ok"})
	s2Eq(t, s2O(s["mt"])["tests"], 100)
	merged := s2O(s["merged"])
	s2Eq(t, merged["tests"], 101)
	pbs := s2L(merged["pbs"])
	s2Eq(t, []any{s2O(pbs[0])["src"], s2O(pbs[1])["src"], s2O(pbs[2])["src"]}, []string{"ST", "MT", ""})
	s2Eq(t, a.obj("POST", "/api/portal/mt-sync", nil)["sync"], J{"status": "cached"})
	s2Eq(t, a.obj("POST", "/api/portal/mt-sync?force=true", nil)["sync"], J{"status": "ok"})
	if calls.Load() != 2 {
		t.Fatal(calls.Load())
	}

	other := b.obj("GET", "/api/portal/stats", nil)
	if other["mt"] != nil || other["mt_username"] != "" || s2N(s2O(other["ours"])["tests"]) != 0 {
		t.Fatal(other)
	}

	status.Store(429)
	s2Eq(t, a.obj("POST", "/api/portal/mt-sync?force=1", nil)["sync"], J{"status": "error", "error": "rate_limit"})
	s2Eq(t, s2O(a.obj("POST", "/api/portal/mt-sync?force=1", nil)["sync"])["status"], "backoff")

	b.obj("PUT", "/api/portal/mt-user", J{"username": "nobody"})
	s2Eq(t, b.obj("POST", "/api/portal/mt-sync", nil)["sync"], J{"status": "error", "error": "not_found"})
}

func TestS2Trainers(t *testing.T) {
	h := setup(t)
	a, b, g := pilot(t, h, "Alpha"), pilot(t, h, "Beta"), anon(t, h)
	for _, tr := range []string{"vim", "docker", "linux", "powershell"} {
		base := "/api/lounge/trainers/" + tr
		ls := g.obj("GET", base+"/lessons", nil)
		lessons := s2L(ls["lessons"])
		if len(lessons) == 0 || ls["content_version"] == "none" {
			t.Fatal(tr, ls["content_version"])
		}
		id := s2O(lessons[0])["id"].(string)
		s2Eq(t, g.obj("GET", base+"/lessons/"+id, nil), lessons[0])
		if len(s2L(g.obj("GET", base+"/references", nil)["topics"])) == 0 {
			t.Fatal(tr)
		}
	}
	s2Detail(t, g, 404, "GET", "/api/lounge/trainers/chess/lessons", nil, "unknown trainer")
	s2Detail(t, g, 404, "GET", "/api/lounge/trainers/vim/lessons/nope", nil, "lesson not found")
	url := "/api/lounge/trainers/vim/lessons/motion_basic/done"
	g.do(401, "POST", url, nil)
	s2Detail(t, a, 404, "POST", "/api/lounge/trainers/vim/lessons/nope/done", nil, "lesson not found")
	want := J{"trainer": "vim", "done": []string{"motion_basic"}, "state": J{"motion_basic": J{"done": true}}}
	s2Eq(t, a.obj("POST", url, nil), want)
	s2Eq(t, a.obj("POST", url, nil), want)
	s2Eq(t, a.obj("GET", "/api/lounge/trainers/vim/progress", nil), want)
	empty := J{"trainer": "vim", "done": []string{}, "state": J{}}
	s2Eq(t, b.obj("GET", "/api/lounge/trainers/vim/progress", nil), empty)
	s2Eq(t, g.obj("GET", "/api/lounge/trainers/vim/progress", nil), empty)
}

func TestS2LoungeScores(t *testing.T) {
	h := setup(t)
	a, b, g := pilot(t, h, "Alpha"), pilot(t, h, "Beta"), anon(t, h)
	s2Eq(t, g.list("GET", "/api/lounge/scores", nil), []any{})
	s := a.obj("POST", "/api/lounge/scores", J{"score": 100})
	s2Eq(t, []any{s["game"], s["callsign"], s["score"]}, []any{"snake", "Alpha", 100})
	s2Eq(t, g.obj("POST", "/api/lounge/scores", J{"game": "tetris", "score": 50})["callsign"], "guest")
	a.do(422, "POST", "/api/lounge/scores", J{"score": -1})
	a.do(422, "POST", "/api/lounge/scores", J{})
	all := g.list("GET", "/api/lounge/scores", nil)
	if len(all) != 2 || s2N(s2O(all[0])["score"]) != 100 {
		t.Fatal(all)
	}
	if l := g.list("GET", "/api/lounge/scores?game=tetris&limit=5", nil); len(l) != 1 {
		t.Fatal(l)
	}
	s2Eq(t, a.obj("GET", "/api/sessions/summary", nil)["xp"], 4)
	s2Eq(t, b.obj("GET", "/api/sessions/summary", nil)["xp"], 0)
	if !api.Handles("GET", "/api/lounge/terminal/linux/state") {
		t.Fatal("terminal routes should be handled in Go (Stage 6)")
	}
}
