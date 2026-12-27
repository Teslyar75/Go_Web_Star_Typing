package mylingo_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Teslyar75/Go_Web_Star_Typing/pkg/mylingo"
)

func TestNewHandlerServesModuleAndAPI(t *testing.T) {
	dir := t.TempDir()
	module := filepath.Join(dir, "mobile-module")
	if err := os.MkdirAll(module, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(module, "index.html"), []byte("<html>mylingo-module</html>"), 0o600); err != nil {
		t.Fatal(err)
	}

	h, closeFn, err := mylingo.NewHandler(mylingo.Options{
		DataDir:     dir,
		Database:    filepath.Join(dir, "star_typing.db"),
		TTSCacheDir: filepath.Join(dir, "tts"),
		MobileDir:   module,
		NoLimits:    true,
		Secret:      []byte("01234567890123456789012345678901xx"),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = closeFn() })

	if mylingo.ProtocolVersion != 1 {
		t.Fatalf("protocol %d", mylingo.ProtocolVersion)
	}
	routes := mylingo.Routes()
	if len(routes) == 0 {
		t.Fatal("empty routes")
	}
	need := []string{"GET /api/languages", "GET /api/tts/voices", "GET /api/teacher/groups"}
	for _, want := range need {
		found := false
		for _, r := range routes {
			if r == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("missing route %s", want)
		}
	}

	assertContains(t, h, "/mobile-module/", "mylingo-module")
	assertOK(t, h, "/api/health")
	assertOK(t, h, "/api/languages")
	assertOK(t, h, "/api/tts/voices")

	token := register(t, h)
	assertAuthOK(t, h, "/api/languages/de/path", token)
	assertAuthOK(t, h, "/api/english/sets", token)
}

func assertOK(t *testing.T, h http.Handler, path string) {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
	if w.Code != http.StatusOK {
		body, _ := io.ReadAll(w.Body)
		t.Fatalf("%s: %d %s", path, w.Code, body)
	}
}

func assertContains(t *testing.T, h http.Handler, path, want string) {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
	body := w.Body.String()
	if w.Code != http.StatusOK || !strings.Contains(body, want) {
		t.Fatalf("%s: %d %s", path, w.Code, body)
	}
}

func assertAuthOK(t *testing.T, h http.Handler, path, token string) {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, path, nil)
	r.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
	}
}

func register(t *testing.T, h http.Handler) string {
	t.Helper()
	body := []byte(`{"callsign":"MylingoPilot","pin":"1234"}`)
	r := httptest.NewRequest(http.MethodPost, "/api/pilots/register", bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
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
