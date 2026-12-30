package api_test

import (
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/api"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/gate"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/store"
)

// На своём компьютере пароль от 4 знаков, на открытом сервере от 8; буква кириллицы — один знак.
func TestPasswordLength(t *testing.T) {
	for _, c := range []struct {
		public bool
		least  int
	}{{false, 4}, {true, 8}} {
		db, err := store.Open(filepath.Join(t.TempDir(), "p.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = db.Close() })
		secret := []byte("01234567890123456789012345678901xx")
		h := gate.New(&gate.Gate{Quota: quotaOK{}, Secret: secret, MaxBody: 1 << 20, Native: api.New(db, secret, c.public), NoPython: true,
			Problems: func() []string { return nil }}, fstest.MapFS{"index.html": {Data: []byte("<app>")}})
		if got := anon(t, h).obj("GET", "/api/v1/auth/info", nil)["password_min"].(float64); int(got) != c.least {
			t.Fatalf("public=%v: password_min=%v", c.public, got)
		}
		for size, want := range map[int]int{c.least - 1: 400, c.least: 200} {
			nick := "Pilot" + string(rune('A'+size))
			anon(t, h).do(want, "POST", "/api/v1/auth/register", J{"nickname": nick, "password": strings.Repeat("ж", size), "consent": "self"})
		}
	}
}
