package api_test

import (
	"net"
	"testing"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/api"
)

func TestStage5RadioFavs(t *testing.T) {
	h := setup(t)
	a, b := pilot(t, h, "RadA"), pilot(t, h, "RadB")
	g := anon(t, h)

	if len(g.list("GET", "/api/radio/favs", nil)) != 0 {
		t.Fatal("guest favs")
	}
	g.do(401, "PUT", "/api/radio/favs", []any{
		J{"url_resolved": "https://example.com/stream", "name": "X", "stationuuid": "u1"},
	})

	out := a.obj("PUT", "/api/radio/favs", []any{
		J{"url_resolved": "https://a.example/s1", "name": "Alpha", "stationuuid": "su1", "country": "UA", "extra": "drop"},
		J{"url_resolved": "https://a.example/s2", "name": "Beta", "stationuuid": "su2"},
	})
	if out["ok"] != true || int(s2N(out["count"])) != 2 {
		t.Fatal(out)
	}
	favs := a.list("GET", "/api/radio/favs", nil)
	if len(favs) != 2 {
		t.Fatal(favs)
	}
	row := s2O(favs[0])
	if _, ok := row["extra"]; ok {
		t.Fatal("extra leaked", row)
	}
	if len(b.list("GET", "/api/radio/favs", nil)) != 0 {
		t.Fatal("isolation")
	}

	a.obj("PUT", "/api/radio/favs", []any{})
	if len(a.list("GET", "/api/radio/favs", nil)) != 0 {
		t.Fatal("cleared")
	}

	g.do(400, "GET", "/api/radio/nowplaying?url=ftp://example.com/stream", nil)
	np := g.obj("GET", "/api/radio/nowplaying?url=http://127.0.0.1/stream", nil)
	if np["ok"] != false || np["title"] != nil {
		t.Fatal(np)
	}

	if !api.Handles("GET", "/api/radio/favs") || !api.Handles("PUT", "/api/radio/favs") {
		t.Fatal("handles")
	}
	if !api.Handles("GET", "/api/radio/stations/top") || !api.Handles("GET", "/api/radio/nowplaying") {
		t.Fatal("handles catalog")
	}
}

func TestStage5SSRFHelpers(t *testing.T) {
	// localhost must be blocked
	if net.ParseIP("127.0.0.1").IsLoopback() != true {
		t.Fatal("sanity")
	}
}
