package api_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/api"
)

// Ник и ↻ в «Бортжурнале» — та же активность в таблице под ними и на мостике.
func TestJournalMonkeytypeFillsTheTable(t *testing.T) {
	calls, auth := 0, ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		switch {
		case strings.HasPrefix(r.URL.Path, "/results"):
			if auth = r.Header.Get("Authorization"); auth != "ApeKey good" {
				w.WriteHeader(470)
				return
			}
			fmt.Fprint(w, `{"data":[{"wpm":100},{"wpm":110}]}`)
		case strings.Contains(r.URL.Path, "nobody"):
			w.WriteHeader(404)
		case strings.Contains(r.URL.Path, "limit"):
			w.WriteHeader(429)
		default:
			fmt.Fprintf(w, `{"data":{"name":"Zen","xp":1000,"typingStats":{"completedTests":100},
				"testActivity":{"testsByDays":[5,0,7],"lastDay":%d}}}`, time.Now().UnixMilli())
		}
	}))
	defer srv.Close()
	old := api.MonkeytypeURL
	api.MonkeytypeURL = srv.URL
	defer func() { api.MonkeytypeURL = old }()

	h := setup(t)
	a, b := pilot(t, h, "Alpha"), pilot(t, h, "Beta")
	a.do(400, "POST", "/api/portal/sync", nil)
	s2Eq(t, a.obj("POST", "/api/portal/creds", J{"username": " Zen ", "apekey": nil})["username"], "Zen")
	p := a.obj("POST", "/api/portal/sync?force=true", nil)
	s := a.obj("GET", "/api/portal/stats", nil)
	s2Eq(t, []any{p["status"], s["mt_username"], s2O(s["mt"])["tests"]}, []any{"ok", "Zen", 100})
	s2Eq(t, p["fetched_at"], s["fetched_at"])
	days := 0.0
	for _, d := range s2L(s2O(s["merged"])["activity"]) {
		days += s2N(s2L(d)[1])
	}
	s2Eq(t, days, 12)
	s2Eq(t, s2O(p["summary"])["tests"], 100)
	s2Eq(t, a.obj("POST", "/api/portal/sync", nil)["status"], "fresh")
	s2Eq(t, a.obj("POST", "/api/portal/mt-sync", nil)["sync"], J{"status": "cached"})
	if calls != 1 {
		t.Fatal("лишние запросы к Monkeytype:", calls)
	}

	// ApeKey: неверный — предупреждение, профиль остаётся; верный — темп по последним результатам
	a.obj("POST", "/api/portal/creds", J{"username": "Zen", "apekey": "bad"})
	s2Eq(t, a.obj("POST", "/api/portal/sync?force=true", nil)["warning"], "Неверный ApeKey")
	a.obj("POST", "/api/portal/creds", J{"username": "Zen", "apekey": "good"})
	p = a.obj("POST", "/api/portal/sync?force=true", nil)
	s2Eq(t, []any{p["warning"], p["pace"], p["has_key"]}, []any{"", 105, true})

	// сменили ник в таблице — панель знает; стёрли в панели — таблица пуста
	a.obj("PUT", "/api/portal/mt-user", J{"username": "Other"})
	p = a.obj("GET", "/api/portal", nil)
	s2Eq(t, []any{p["username"], p["fetched_at"]}, []any{"Other", 0})
	a.obj("POST", "/api/portal/creds", J{"username": ""})
	s = a.obj("GET", "/api/portal/stats", nil)
	if s["mt_username"] != "" || s["mt"] != nil {
		t.Fatal(s)
	}

	b.obj("POST", "/api/portal/creds", J{"username": "nobody"})
	s2Eq(t, b.do(502, "POST", "/api/portal/sync", nil), J{"detail": "Пилот Monkeytype не найден"})
	b.obj("POST", "/api/portal/creds", J{"username": "limit"})
	s2Eq(t, b.do(502, "POST", "/api/portal/sync", nil), J{"detail": "Лимит запросов Monkeytype — попробуйте позже"})
	s2Eq(t, b.obj("POST", "/api/portal/sync?force=true", nil)["status"], "backoff")
}
