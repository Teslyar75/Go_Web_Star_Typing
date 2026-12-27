package api_test

import (
	"fmt"
	"os"
	"testing"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/api"
)

func TestStage4Speedread(t *testing.T) {
	t.Setenv("TRANSLATE_OFFLINE", "1")
	h := setup(t)
	a, b := pilot(t, h, "SrA"), pilot(t, h, "SrB")
	g := anon(t, h)

	g.do(401, "POST", "/api/speedread/results", J{"mode": "rsvp", "wpm": 300, "words": 40, "elapsed": 8, "score": 0.8})
	out := a.obj("POST", "/api/speedread/results", J{"mode": "rsvp", "wpm": 320.5, "words": 50, "elapsed": 9.5, "score": 0.9})
	if int(s2N(out["id"])) == 0 || out["mode"] != "rsvp" {
		t.Fatal(out)
	}
	a.obj("POST", "/api/speedread/results", J{"mode": "schulte", "wpm": 0, "words": 25, "elapsed": 12, "score": 12})
	list := a.list("GET", "/api/speedread/results", nil)
	if len(list) != 2 {
		t.Fatal(list)
	}
	filtered := a.list("GET", "/api/speedread/results?mode=schulte", nil)
	if len(filtered) != 1 || s2O(filtered[0])["mode"] != "schulte" {
		t.Fatal(filtered)
	}
	if len(b.list("GET", "/api/speedread/results", nil)) != 0 {
		t.Fatal("isolation")
	}
	sum := a.obj("GET", "/api/sessions/summary", nil)
	if int(s2N(sum["xp"])) < 5 {
		t.Fatal(sum)
	}
	if !api.Handles("POST", "/api/speedread/results") || !api.Handles("GET", "/api/speedread/results") {
		t.Fatal("handles")
	}
}

func TestStage4Reader(t *testing.T) {
	os.Setenv("TRANSLATE_OFFLINE", "1")
	t.Cleanup(func() { os.Unsetenv("TRANSLATE_OFFLINE") })
	h := setup(t)
	a, b := pilot(t, h, "RdA"), pilot(t, h, "RdB")

	doc := a.obj("POST", "/api/texts", J{"title": "Book", "lang": "en", "content": "Hello world. Second line."})
	tid := int(s2N(doc["id"]))
	path := fmt.Sprintf("/api/reader/%d/bilingual", tid)
	rows := a.list("GET", path, nil)
	if len(rows) == 0 {
		t.Fatal("no segments")
	}
	b.do(404, "GET", path, nil)

	tr := a.obj("GET", "/api/reader/word-tr?q=Hello&src=en&dst=ru", nil)
	if tr["tr"] != "[ru] Hello" {
		t.Fatal(tr)
	}
	_ = a.obj("POST", "/api/reader/word-tr-batch", J{"words": []any{"Hello", "World", "Hello"}, "src": "en", "dst": "ru"})

	sync := a.obj("POST", "/api/reader/translate", J{"text_id": tid, "src_lang": "en", "dst_lang": "ru", "limit": 10, "async_mode": false})
	if sync["mode"] != "sync" {
		t.Fatal(sync)
	}
	st := a.obj("GET", "/api/reader/translate/status", nil)
	for _, k := range []string{"queued", "done", "last_filled", "pending"} {
		if _, ok := st[k]; !ok {
			t.Fatal(st)
		}
	}
	async := a.obj("POST", "/api/reader/translate", J{"text_id": tid, "async_mode": true})
	if async["mode"] != "async" {
		t.Fatal(async)
	}
	if !api.Handles("GET", "/api/reader/word-tr") || !api.Handles("GET", "/api/reader/1/bilingual") {
		t.Fatal("handles")
	}
}
