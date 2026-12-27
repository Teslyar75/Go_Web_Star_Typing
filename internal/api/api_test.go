package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/api"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/gate"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/store"
)

type quotaOK struct{}

func (quotaOK) Fits(context.Context, int64, int64) (bool, error) { return true, nil }

func setup(t *testing.T) http.Handler {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "star_typing.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	secret := []byte("01234567890123456789012345678901xx")
	a := api.New(db, secret, false)
	return gate.New(&gate.Gate{
		Quota: quotaOK{}, Secret: secret, MaxBody: 1 << 20, Native: a, NoPython: true,
		Problems: func() []string { return nil },
	}, fstest.MapFS{"index.html": {Data: []byte("<app>")}})
}

func call(h http.Handler, method, url, body string, hdr ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, url, strings.NewReader(body))
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	if body != "" && r.Header.Get("Content-Type") == "" {
		r.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func register(t *testing.T, h http.Handler, cs, pin string) (token string, id float64) {
	t.Helper()
	w := call(h, "POST", "/api/pilots/register", `{"callsign":"`+cs+`","pin":"`+pin+`"}`)
	if w.Code != 200 {
		t.Fatalf("register %s: %d %s", cs, w.Code, w.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out["token"].(string), out["id"].(float64)
}

func TestPilotAuthAndIsolation(t *testing.T) {
	h := setup(t)
	tokA, idA := register(t, h, "Alpha", "1111")
	tokB, _ := register(t, h, "Beta", "2222")

	wa := call(h, "POST", "/api/sessions", `{"chars":50,"typed":50,"errors":0,"cpm":180,"acc":100}`,
		"Authorization", "Bearer "+tokA)
	if wa.Code != 200 {
		t.Fatal(wa.Body.String())
	}
	wb := call(h, "POST", "/api/sessions", `{"chars":30,"typed":30,"cpm":120,"acc":90}`,
		"Authorization", "Bearer "+tokB)
	if wb.Code != 200 {
		t.Fatal(wb.Body.String())
	}

	listA := call(h, "GET", "/api/sessions", "", "Authorization", "Bearer "+tokA)
	listB := call(h, "GET", "/api/sessions", "", "Authorization", "Bearer "+tokB)
	var rowsA, rowsB []map[string]any
	_ = json.Unmarshal(listA.Body.Bytes(), &rowsA)
	_ = json.Unmarshal(listB.Body.Bytes(), &rowsB)
	if len(rowsA) != 1 || len(rowsB) != 1 {
		t.Fatalf("a=%d b=%d", len(rowsA), len(rowsB))
	}
	if rowsA[0]["id"] == rowsB[0]["id"] {
		t.Fatal("shared session id")
	}
	if int(rowsA[0]["pilot_id"].(float64)) != int(idA) {
		t.Fatal(rowsA[0])
	}
	if call(h, "POST", "/api/sessions", `{"chars":1}`).Code != 401 {
		t.Fatal("anon write")
	}
}

func TestTextsOwnerIsolation(t *testing.T) {
	h := setup(t)
	tokA, _ := register(t, h, "Writer", "1111")
	tokB, _ := register(t, h, "Reader", "2222")

	created := call(h, "POST", "/api/texts", `{"title":"Secret","lang":"en","content":"Hello world. Second sentence."}`,
		"Authorization", "Bearer "+tokA)
	if created.Code != 200 {
		t.Fatal(created.Body.String())
	}
	var doc map[string]any
	_ = json.Unmarshal(created.Body.Bytes(), &doc)
	tid := strconv.Itoa(int(doc["id"].(float64)))

	if call(h, "GET", "/api/texts/"+tid+"/content", "", "Authorization", "Bearer "+tokA).Code != 200 {
		t.Fatal("owner read")
	}
	if call(h, "GET", "/api/texts/"+tid+"/content", "", "Authorization", "Bearer "+tokB).Code != 404 {
		t.Fatal("foreign read leak")
	}
	if call(h, "GET", "/api/texts/"+tid+"/segments", "", "Authorization", "Bearer "+tokB).Code != 404 {
		t.Fatal("foreign segments leak")
	}

	shelfA := call(h, "GET", "/api/library", "", "Authorization", "Bearer "+tokA)
	shelfB := call(h, "GET", "/api/library", "", "Authorization", "Bearer "+tokB)
	var libA, libB []map[string]any
	_ = json.Unmarshal(shelfA.Body.Bytes(), &libA)
	_ = json.Unmarshal(shelfB.Body.Bytes(), &libB)
	if len(libA) != 1 || len(libB) != 0 {
		t.Fatalf("shelf a=%d b=%d", len(libA), len(libB))
	}
	if call(h, "DELETE", "/api/library/"+tid, "", "Authorization", "Bearer "+tokB).Code != 404 {
		t.Fatal("foreign delete")
	}
}

func TestGuestLoginAndUnmigrated(t *testing.T) {
	h := setup(t)
	if call(h, "POST", "/api/pilots/guest", "{}").Code != 200 {
		t.Fatal("guest")
	}
	if call(h, "GET", "/api/health", "").Code != 200 {
		t.Fatal("health")
	}
	if call(h, "GET", "/healthz", "").Code != 200 {
		t.Fatal("healthz")
	}
	if w := call(h, "GET", "/api/orion/ping", ""); w.Code != 501 {
		t.Fatalf("want 501, got %d %s", w.Code, w.Body.String())
	}
}

func TestLoginWrongPIN(t *testing.T) {
	h := setup(t)
	_, _ = register(t, h, "Lock", "abcd")
	if call(h, "POST", "/api/pilots/login", `{"callsign":"Lock","pin":"wrong"}`).Code != 401 {
		t.Fatal("bad pin")
	}
}

func TestPreparedAndSummary(t *testing.T) {
	h := setup(t)
	tok, _ := register(t, h, "Type", "9999")
	auth := []string{"Authorization", "Bearer " + tok}
	doc := call(h, "POST", "/api/texts", `{"title":"T","lang":"en","content":"One two. Three!"}`, auth...)
	var body map[string]any
	_ = json.Unmarshal(doc.Body.Bytes(), &body)
	tid := strconv.Itoa(int(body["id"].(float64)))
	prep := call(h, "GET", "/api/texts/"+tid+"/prepared", "", auth...)
	if prep.Code != 200 || !bytes.Contains(prep.Body.Bytes(), []byte("one two")) {
		t.Fatal(prep.Body.String())
	}
	_ = call(h, "POST", "/api/sessions", `{"chars":20,"typed":20,"cpm":100,"acc":100}`, auth...)
	sum := call(h, "GET", "/api/sessions/summary", "", auth...)
	if sum.Code != 200 {
		t.Fatal(sum.Body.String())
	}
	var s map[string]any
	_ = json.Unmarshal(sum.Body.Bytes(), &s)
	if int(s["flights"].(float64)) != 1 || int(s["xp"].(float64)) <= 0 {
		t.Fatal(s)
	}
}

func TestHandlesMatcher(t *testing.T) {
	if !api.Handles(http.MethodPost, "/api/pilots/login") {
		t.Fatal("pilots")
	}
	for _, p := range []string{"/api/texts/upload", "/api/texts/extract", "/api/texts/bilingual", "/api/texts/glue-fix",
		"/api/texts/pdf/preview", "/api/texts/pdf/import"} {
		if !api.Handles(http.MethodPost, p) {
			t.Fatal(p)
		}
	}
	if !api.Handles(http.MethodGet, "/api/radio/favs") {
		t.Fatal("radio favs should be migrated")
	}
}
