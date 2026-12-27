package desktop_test

import (
	"context"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Teslyar75/Go_Web_Star_Typing/pkg/desktop"
)

func TestStartEphemeralPortAndShutdown(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	srv, err := desktop.Start(ctx, desktop.Options{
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

	base := srv.URL()
	if !strings.HasPrefix(base, "http://127.0.0.1:") || strings.HasSuffix(base, ":0") {
		t.Fatalf("url %q", base)
	}

	client := &http.Client{Timeout: 5 * time.Second}
	for _, path := range []string{"/healthz", "/api/health", "/api/languages", "/"} {
		mustGET(t, client, base+path)
	}

	quiet, done := context.WithTimeout(context.Background(), 5*time.Second)
	defer done()
	if err := srv.Shutdown(quiet); err != nil {
		t.Fatal(err)
	}
	if err := srv.Shutdown(quiet); err != nil {
		t.Fatal(err)
	}

	_, err = client.Get(base + "/api/health")
	if err == nil {
		t.Fatal("server still accepted requests after shutdown")
	}
}

func mustGET(t *testing.T, client *http.Client, url string) {
	t.Helper()
	resp, err := client.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("%s: %d %s", url, resp.StatusCode, body)
	}
}
