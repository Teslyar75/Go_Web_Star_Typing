package startyping_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/Teslyar75/Go_Web_Star_Typing/pkg/startyping"
)

func TestOpenServesCoreAPI(t *testing.T) {
	dir := t.TempDir()
	app, err := startyping.Open(startyping.Options{
		DataDir:     dir,
		Database:    filepath.Join(dir, "star_typing.db"),
		TTSCacheDir: filepath.Join(dir, "tts"),
		Listen:      "127.0.0.1:0",
		NoLimits:    true,
		Secret:      []byte("01234567890123456789012345678901xx"),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Close() })

	if _, err := os.Stat(filepath.Join(dir, "star_typing.db")); err != nil {
		t.Fatalf("sqlite file: %v", err)
	}

	h := app.Handler()
	assertOK(t, h, "GET", "/api/health")
	assertOK(t, h, "GET", "/api/pilots/roster")
	assertOK(t, h, "GET", "/api/languages")
	assertOK(t, h, "GET", "/api/tts/voices")
	assertOK(t, h, "GET", "/")

	token := register(t, h, "PkgPilot", "1234")
	docs := call(h, "GET", "/api/docs", "", "Authorization", "Bearer "+token)
	if docs.Code != http.StatusOK {
		t.Fatalf("/api/docs: %d %s", docs.Code, docs.Body.String())
	}

	anonDocs := call(h, "GET", "/api/docs", "")
	if anonDocs.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous /api/docs: %d %s", anonDocs.Code, anonDocs.Body.String())
	}

	if err := app.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestDefaultOptionsReadsEnv(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DATA_DIR", dir)
	t.Setenv("DATABASE", filepath.Join(dir, "custom.db"))
	t.Setenv("LISTEN", "127.0.0.1:18090,127.0.0.1:18091")
	t.Setenv("TTS_CACHE_DIR", filepath.Join(dir, "voice"))
	opts := startyping.DefaultOptions()
	if opts.DataDir != dir || opts.Database != filepath.Join(dir, "custom.db") {
		t.Fatalf("%+v", opts)
	}
	if opts.Listen != "127.0.0.1:18090" {
		t.Fatalf("listen %q", opts.Listen)
	}
	if opts.TTSCacheDir != filepath.Join(dir, "voice") || !opts.PureGo {
		t.Fatalf("%+v", opts)
	}
}

func assertOK(t *testing.T, h http.Handler, method, path string) {
	t.Helper()
	w := call(h, method, path, "")
	if w.Code != http.StatusOK {
		t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body.String())
	}
}

func call(h http.Handler, method, path, body string, hdr ...string) *httptest.ResponseRecorder {
	var rdr io.Reader
	if body != "" {
		rdr = bytes.NewReader([]byte(body))
	}
	r := httptest.NewRequest(method, path, rdr)
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func register(t *testing.T, h http.Handler, callsign, pin string) string {
	t.Helper()
	w := call(h, "POST", "/api/pilots/register", `{"callsign":"`+callsign+`","pin":"`+pin+`"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("register: %d %s", w.Code, w.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	tok, _ := out["token"].(string)
	if tok == "" {
		t.Fatalf("no token: %s", w.Body.String())
	}
	return tok
}
