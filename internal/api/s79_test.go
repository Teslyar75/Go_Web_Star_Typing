package api_test

import (
	"archive/zip"
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func jpegStub() []byte { return []byte{0xff, 0xd8, 0xff, 0xd9} }

func multipartCall(h http.Handler, method, url, tok string, fields map[string]string, files map[string][]byte) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	wri := multipart.NewWriter(&buf)
	for k, v := range fields {
		_ = wri.WriteField(k, v)
	}
	for name, data := range files {
		part, _ := wri.CreateFormFile(name, name+".bin")
		_, _ = part.Write(data)
	}
	_ = wri.Close()
	r := httptest.NewRequest(method, url, &buf)
	r.Header.Set("Content-Type", wri.FormDataContentType())
	if tok != "" {
		r.Header.Set("Authorization", "Bearer "+tok)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestS7DocsIsolation(t *testing.T) {
	h := setup(t)
	a, b := pilot(t, h, "DocA"), pilot(t, h, "DocB")
	anon(t, h).do(401, "GET", "/api/docs", nil)

	created := a.obj("POST", "/api/docs", J{"title": "Секрет", "body": "только альфа"})
	id := created["id"]
	if created["title"] != "Секрет" {
		t.Fatal(created)
	}
	list := a.obj("GET", "/api/docs", nil)
	if len(list["items"].([]any)) != 1 {
		t.Fatal(list)
	}
	if len(b.obj("GET", "/api/docs", nil)["items"].([]any)) != 0 {
		t.Fatal("beta sees alpha docs")
	}
	b.do(404, "GET", "/api/docs/"+jsonNum(id), nil)
	b.do(404, "PUT", "/api/docs/"+jsonNum(id), J{"title": "hack", "body": "x", "rev": 1})
	b.do(404, "DELETE", "/api/docs/"+jsonNum(id), nil)

	saved := a.obj("PUT", "/api/docs/"+jsonNum(id), J{"title": "Секрет", "body": "правка", "rev": 1})
	if saved["rev"].(float64) != 2 {
		t.Fatal(saved)
	}
	code, raw := a.raw("GET", "/api/docs/"+jsonNum(id)+"/export?fmt=md", nil)
	if code != 200 || !strings.Contains(string(raw), "правка") {
		t.Fatalf("export %d %s", code, raw)
	}
	a.obj("DELETE", "/api/docs/"+jsonNum(id), nil)
	if len(a.obj("GET", "/api/docs", nil)["items"].([]any)) != 0 {
		t.Fatal("trashed still listed")
	}
	a.obj("POST", "/api/docs/"+jsonNum(id)+"/restore-trash", nil)
	if len(a.obj("GET", "/api/docs", nil)["items"].([]any)) != 1 {
		t.Fatal("restore failed")
	}
	tpl := a.obj("GET", "/api/docs/templates?lang=ru", nil)
	if len(tpl["items"].([]any)) < 3 {
		t.Fatal(tpl)
	}
}

func TestS7SlidesIsolation(t *testing.T) {
	h := setup(t)
	a, b := pilot(t, h, "SlideA"), pilot(t, h, "SlideB")
	anon(t, h).do(401, "GET", "/api/slides", nil)

	w := multipartCall(h, "POST", "/api/slides", a.tok, map[string]string{"w": "10", "h": "10", "name": "фото"}, map[string][]byte{
		"file": jpegStub(), "thumb": jpegStub(),
	})
	if w.Code != 200 {
		t.Fatalf("add slide: %d %s", w.Code, w.Body.String())
	}
	var added map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &added)
	id := jsonNum(added["id"])
	if len(a.obj("GET", "/api/slides", nil)["items"].([]any)) != 1 {
		t.Fatal("alpha list")
	}
	if len(b.obj("GET", "/api/slides", nil)["items"].([]any)) != 0 {
		t.Fatal("beta sees alpha slides")
	}
	b.do(404, "GET", "/api/slides/"+id+"/image", nil)
	b.do(404, "PATCH", "/api/slides/"+id, J{"name": "x"})
	code, raw := a.raw("GET", "/api/slides/"+id+"/image", nil)
	if code != 200 || len(raw) < 4 {
		t.Fatalf("image %d %d", code, len(raw))
	}
	a.obj("DELETE", "/api/slides/"+id, nil)
}

func TestS7SlideshowAndQuotes(t *testing.T) {
	h := setup(t)
	p := pilot(t, h, "Show")
	prov := p.obj("GET", "/api/slideshow/providers", nil)
	if prov["providers"] == nil && prov["items"] == nil && len(prov) == 0 {
		t.Fatal(prov)
	}
	q := anon(t, h).obj("GET", "/api/quotes/daily?lang=ru", nil)
	if q["text"] == nil && q["quote"] == nil && q["en"] == nil {
		if _, ok := q["items"]; !ok && q["text"] == nil {
			// daily quote payload varies; require a non-empty object
			if len(q) == 0 {
				t.Fatal(q)
			}
		}
	}
}

func TestS8CommAndOrionIsolation(t *testing.T) {
	h := setup(t)
	a, b := pilot(t, h, "CrewA"), pilot(t, h, "CrewB")
	anon(t, h).do(401, "GET", "/api/comm", nil)

	gw := call(h, "POST", "/api/pilots/guest", `{}`)
	if gw.Code != 200 {
		t.Fatalf("guest: %d %s", gw.Code, gw.Body.String())
	}
	ck := gw.Result().Cookies()
	if len(ck) == 0 {
		t.Fatal("guest cookie missing")
	}
	guestReq := call(h, "GET", "/api/comm", "", "Cookie", ck[0].Name+"="+ck[0].Value)
	if guestReq.Code != 401 {
		t.Fatalf("guest comm: %d %s", guestReq.Code, guestReq.Body.String())
	}

	a.obj("POST", "/api/comm", J{"text": "привет экипаж"})
	feed := b.obj("GET", "/api/comm", nil)
	items := feed["items"].([]any)
	if len(items) != 1 {
		t.Fatal(feed)
	}
	if items[0].(map[string]any)["text"] != "привет экипаж" {
		t.Fatal(items)
	}
	unread := b.obj("GET", "/api/comm/unread", nil)
	if unread["unread"].(float64) < 1 {
		t.Fatal(unread)
	}
	b.obj("POST", "/api/comm/read", J{})

	cfg := a.obj("GET", "/api/orion/config", nil)
	if cfg["mode"] == nil {
		t.Fatal(cfg)
	}
	chat := a.obj("POST", "/api/orion/chat", J{"text": "привет"})
	if chat["text"] == nil && chat["reply"] == nil && chat["message"] == nil {
		if len(chat) == 0 {
			t.Fatal(chat)
		}
	}
	msgsA := a.obj("GET", "/api/orion/messages", nil)
	msgsB := b.obj("GET", "/api/orion/messages", nil)
	if msgsA["total"].(float64) < 1 {
		t.Fatal(msgsA)
	}
	if msgsB["total"].(float64) != 0 {
		t.Fatal("beta sees alpha orion history")
	}
	st := a.obj("GET", "/api/orion/asr/status", nil)
	if st["ok"] != false {
		t.Fatal(st)
	}
}

func TestS9AccountsTeacherTTSImport(t *testing.T) {
	t.Setenv("DEV_PILOTS", "Teach")
	t.Setenv("TTS_CACHE_DIR", t.TempDir())
	h := setup(t)

	info := anon(t, h).obj("GET", "/api/v1/auth/info", nil)
	if info["password_min"].(float64) != 8 {
		t.Fatal(info)
	}
	reg := anon(t, h).obj("POST", "/api/v1/auth/register", J{"nickname": "Nova", "password": "password1"})
	if reg["token"] == nil {
		t.Fatal(reg)
	}
	login := anon(t, h).obj("POST", "/api/v1/auth/login", J{"nickname": "Nova", "password": "password1"})
	if login["token"] == nil {
		t.Fatal(login)
	}
	acc := &client{t, h, login["token"].(string), 0}
	sum := acc.obj("GET", "/api/v1/me/summary", nil)
	if sum["account"] == nil {
		t.Fatal(sum)
	}
	board := anon(t, h).obj("GET", "/api/v1/leaderboard", nil)
	if board["items"] == nil && board["pilots"] == nil && board["rows"] == nil {
		if len(board) == 0 {
			t.Fatal(board)
		}
	}

	voices := anon(t, h).obj("GET", "/api/tts/voices", nil)
	if len(voices["voices"].([]any)) < 5 {
		t.Fatal(voices)
	}
	anon(t, h).do(400, "GET", "/api/tts", nil)
	cache := os.Getenv("TTS_CACHE_DIR")
	key := sha1.Sum([]byte("en-US-AriaNeural|+0%|Hello"))
	if err := os.WriteFile(filepath.Join(cache, hex.EncodeToString(key[:])+".mp3"), []byte("ID3fake"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, raw := anon(t, h).raw("GET", "/api/tts?text=Hello&voice=en-US-AriaNeural&rate=1", nil)
	if code != 200 || string(raw) != "ID3fake" {
		t.Fatalf("tts cache %d %q", code, raw)
	}

	teach, student := pilot(t, h, "Teach"), pilot(t, h, "Pupil")
	student.do(403, "GET", "/api/teacher/groups", nil)
	g := teach.obj("POST", "/api/teacher/groups", J{"name": "7А"})
	gid := jsonNum(g["id"])
	codeJoin := teach.obj("POST", "/api/teacher/groups/"+gid+"/code", nil)["join_code"].(string)
	student.obj("POST", "/api/teacher/join", J{"code": codeJoin, "agree": true})
	mine := student.obj("GET", "/api/teacher/mine", nil)
	if len(mine["groups"].([]any)) != 1 {
		t.Fatal(mine)
	}
	other := pilot(t, h, "OtherT")
	other.do(403, "GET", "/api/teacher/groups/"+gid+"/students", nil)
	teach.obj("GET", "/api/teacher/groups/"+gid+"/table", nil)
	teach.obj("GET", "/api/teacher/overview", nil)

	meta := anon(t, h).obj("GET", "/api/meta", nil)
	if meta["app"] == nil {
		t.Fatal(meta)
	}
	guide := anon(t, h).obj("GET", "/api/guide/content?lang=ru", nil)
	if len(guide) == 0 {
		t.Fatal(guide)
	}
	upd := anon(t, h).obj("GET", "/api/updates/status", nil)
	if upd["available"] == nil && upd["ok"] == nil {
		t.Fatal(upd)
	}
	books := anon(t, h).obj("GET", "/api/catalog/bilinguis/list", nil)
	if books["items"] == nil && books["books"] == nil {
		if len(books) == 0 {
			t.Fatal(books)
		}
	}

	var zbuf bytes.Buffer
	zw := zip.NewWriter(&zbuf)
	fw, _ := zw.Create("profile.json")
	_, _ = fw.Write([]byte(`{"callsign":"Imported","name":"Imported"}`))
	_ = zw.Close()
	prev := multipartCall(h, "POST", "/api/import/preview", "", nil, map[string][]byte{"files": zbuf.Bytes()})
	// filename .bin won't be treated as zip; send as .zip via custom
	if prev.Code != 200 {
		prev = multipartNamed(h, "/api/import/preview", "pack.zip", zbuf.Bytes())
	}
	if prev.Code != 200 {
		t.Fatalf("preview %d %s", prev.Code, prev.Body.String())
	}
	var preview map[string]any
	_ = json.Unmarshal(prev.Body.Bytes(), &preview)
	token := preview["token"].(string)
	src := preview["pilots"].([]any)[0].(map[string]any)["source_id"].(string)
	committed := anon(t, h).obj("POST", "/api/import/commit", J{"token": token, "source_id": src, "mode": "new", "callsign": "Imported"})
	if committed["pilot"] == nil {
		t.Fatal(committed)
	}

	expCode, expBody := teach.raw("GET", "/api/import/export", nil)
	if expCode != 200 || len(expBody) < 20 {
		t.Fatalf("export %d %d", expCode, len(expBody))
	}
}

func multipartNamed(h http.Handler, url, filename string, data []byte) *httptest.ResponseRecorder {
	return multipartNamedTok(h, url, "files", filename, data, "")
}

func multipartNamedTok(h http.Handler, url, field, filename string, data []byte, tok string) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	wri := multipart.NewWriter(&buf)
	part, _ := wri.CreateFormFile(field, filename)
	_, _ = part.Write(data)
	_ = wri.Close()
	r := httptest.NewRequest("POST", url, &buf)
	r.Header.Set("Content-Type", wri.FormDataContentType())
	if tok != "" {
		r.Header.Set("Authorization", "Bearer "+tok)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func jsonNum(v any) string {
	switch n := v.(type) {
	case float64:
		return strings.TrimSuffix(strings.TrimSuffix(jsonFloat(n), ".0"), ".")
	case json.Number:
		return n.String()
	default:
		b, _ := json.Marshal(v)
		return strings.Trim(string(b), `"`)
	}
}

func jsonFloat(n float64) string {
	b, _ := json.Marshal(n)
	return string(b)
}
