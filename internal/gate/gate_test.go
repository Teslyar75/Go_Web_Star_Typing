package gate

import (
	"compress/gzip"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/workers"
)

var secret = []byte(strings.Repeat("k", 40))

func token(sub string, exp int64, key []byte) string {
	e := base64.RawURLEncoding.EncodeToString
	body := e([]byte(`{"alg":"HS256","typ":"JWT"}`)) + "." + e(fmt.Appendf(nil, `{"sub":%q,"exp":%d}`, sub, exp))
	m := hmac.New(sha256.New, key)
	m.Write([]byte(body))
	return body + "." + e(m.Sum(nil))
}

type pool struct{ keys []uint64 }

func (p *pool) Pick(k uint64) *workers.Worker { p.keys = append(p.keys, k); return nil }
func (p *pool) Alive() (int, int)             { return 1, 1 }

type quota bool

func (q quota) Fits(context.Context, int64, int64) (bool, error) { return bool(q), nil }

func gate(room bool) (*Gate, *pool) {
	p := &pool{}
	return New(&Gate{Pool: p, Quota: quota(room), Secret: secret, Public: true, MaxBody: 1000, Problems: func() []string { return nil }},
		fstest.MapFS{"index.html": {Data: []byte("<app>")}, "assets/a.js": {Data: []byte(strings.Repeat("let a;", 500))},
			"mobile-module/index.html": {Data: []byte("<mobile>")}}), p
}

func call(g http.Handler, method, url, body string, head ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, url, strings.NewReader(body))
	for i := 0; i < len(head); i += 2 {
		r.Header.Set(head[i], head[i+1])
	}
	w := httptest.NewRecorder()
	g.ServeHTTP(w, r)
	return w
}

func TestTokenMustBeSignedAndFresh(t *testing.T) {
	now := time.Now()
	good := token("7", now.Unix()+60, secret)
	for tok, want := range map[string]int64{good: 7, token("7", now.Unix()-1, secret): 0, token("7", now.Unix()+60, []byte("x")): 0,
		token("-1", now.Unix()+60, secret): 0, "a.b": 0, "": 0} {
		if got := verify(tok, secret, now); got != want {
			t.Errorf("%q: %d, нужно %d", tok, got, want)
		}
	}
	none := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none"}`)) + good[strings.Index(good, "."):]
	if verify(none, secret, now) != 0 {
		t.Error("alg=none принят")
	}
}

func TestSamePilotSameWorkerAndLoginGoesFirst(t *testing.T) {
	g, p := gate(true)
	tok := token("7", time.Now().Unix()+60, secret)
	call(g, "GET", "/api/x", "", "Cookie", "st_token="+tok)
	call(g, "GET", "/api/y", "", "Authorization", "Bearer "+tok)
	call(g, "POST", "/api/pilots/login", "{}")
	if len(p.keys) != 3 || p.keys[0] != p.keys[1] || p.keys[0] == 0 || p.keys[2] != 0 {
		t.Fatal(p.keys)
	}
}

func TestRefusals(t *testing.T) {
	g, p := gate(false)
	tok := "st_token=" + token("7", time.Now().Unix()+60, secret)
	for name, x := range map[string]struct {
		code int
		got  *httptest.ResponseRecorder
	}{
		"чужой сайт":       {403, call(g, "POST", "/api/journal", "{}", "Cookie", tok, "Origin", "https://evil.example")},
		"соседний порт":    {403, call(g, "POST", "/api/journal", "{}", "Cookie", tok, "Origin", "http://localhost:5173")},
		"большой запрос":   {413, call(g, "POST", "/api/journal", strings.Repeat("a", 1001), "Cookie", tok)},
		"нет места":        {413, call(g, "POST", "/api/docs", "{}", "Cookie", tok)},
		"описание API":     {404, call(g, "GET", "/openapi.json", "")},
		"обновление":       {404, call(g, "POST", "/api/updates/apply", "")},
		"обход через ..":   {404, call(g, "GET", "/api/x/../updates/status", "")},
		"обход через //":   {404, call(g, "GET", "/api//updates/status", "")},
		"старый скрипт":    {404, call(g, "GET", "/assets/old.js", "")},
		"запись без входа": {401, call(g, "POST", "/api/english/ensure-word", "{}")},
		"запись в статику": {405, call(g, "POST", "/index.html", "")},
	} {
		if x.got.Code != x.code {
			t.Errorf("%s: %d, нужно %d", name, x.got.Code, x.code)
		}
	}
	if len(p.keys) != 0 {
		t.Error("запрещённое дошло до Python")
	}
	if b := call(g, "POST", "/api/docs", "{}", "Cookie", tok+"; st_ui_lang=de").Body.String(); !strings.Contains(b, "Speicherplatz") {
		t.Error(b)
	}
	if c := call(g, "POST", "/api/journal", "{}", "Cookie", tok, "Origin", "http://example.com").Code; c != 503 { // свой адрес, но процессов нет
		t.Error(c)
	}
}

func TestLoginIsLimitedPerAddress(t *testing.T) {
	g, _ := gate(true)
	last := 0
	for range 60 {
		last = call(g, "POST", "/api/v1/auth/login", "{}").Code
	}
	if last != 429 {
		t.Fatal(last)
	}
	if c := call(g, "GET", "/api/x", "").Code; c != 503 {
		t.Error("обычные запросы не должны страдать", c)
	}
}

func TestStatic(t *testing.T) {
	g, _ := gate(true)
	if b := call(g, "GET", "/languages/de", "").Body.String(); b != "<app>" {
		t.Error(b)
	}
	if b := call(g, "GET", "/mobile-module/", "").Body.String(); b != "<mobile>" {
		t.Error(b)
	}
	if w := call(g, "GET", "/mobile-module", ""); w.Code != 301 || w.Header().Get("Location") != "/mobile-module/" {
		t.Error(w.Code, w.Header())
	}
	w := call(g, "GET", "/assets/a.js", "", "Accept-Encoding", "gzip")
	z, err := gzip.NewReader(w.Body)
	if err != nil || !strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
		t.Fatal(err, w.Header())
	}
	if b, _ := io.ReadAll(z); len(b) != 3000 {
		t.Error(len(b))
	}
}

func TestWritesOfOnePilotGoOneByOne(t *testing.T) {
	q := queues{m: map[int64]*queue{}}
	var inside, worst atomic.Int32
	var wg sync.WaitGroup
	for range 30 {
		wg.Go(func() {
			leave, ok := q.enter(context.Background(), 1, 5*time.Second)
			if !ok {
				t.Error("не дождались")
				return
			}
			worst.Store(max(worst.Load(), inside.Add(1)))
			time.Sleep(time.Millisecond)
			inside.Add(-1)
			leave()
		})
	}
	wg.Wait()
	if worst.Load() != 1 || len(q.m) != 0 {
		t.Fatal(worst.Load(), len(q.m))
	}
	leave, _ := q.enter(context.Background(), 1, time.Second)
	if _, ok := q.enter(context.Background(), 1, 10*time.Millisecond); ok {
		t.Error("пустили без очереди")
	}
	if other, ok := q.enter(context.Background(), 2, 10*time.Millisecond); !ok {
		t.Error("чужая очередь мешает")
	} else {
		other()
	}
	leave()
}

func TestSpeechModel(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "m.tar.gz"), []byte{0x1f, 0x8b, 1}, 0o600); err != nil {
		t.Fatal(err)
	}
	s := newSite(fstest.MapFS{"index.html": {Data: []byte("<app>")}})
	get := func(p string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest("GET", p, nil))
		return w
	}
	if w := get("/models/m.tar.gz"); w.Code != 404 {
		t.Fatalf("без папки моделей: %d", w.Code)
	}
	s.models = dir
	if w := get("/models/m.tar.gz"); w.Code != 200 || w.Body.Len() != 3 || w.Header().Get("Content-Type") != "application/gzip" {
		t.Fatalf("модель: %d %v", w.Code, w.Header())
	}
	for _, p := range []string{"/models/no.tar.gz", "/models/a/m.tar.gz"} {
		if w := get(p); w.Code != 404 {
			t.Errorf("%s: %d", p, w.Code)
		}
	}
}
