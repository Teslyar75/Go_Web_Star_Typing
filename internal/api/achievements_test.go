package api_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/api"
)

func achFind(list any, key string) J {
	for _, x := range ja(list) {
		if jm(x)["key"] == key {
			return jm(x)
		}
	}
	return nil
}

func TestAchievements(t *testing.T) {
	h := setup(t)
	a, b := pilot(t, h, "AchA"), pilot(t, h, "AchB")
	anon(t, h).do(401, "GET", "/api/achievements", nil)
	first := a.obj("GET", "/api/achievements?lang=de", nil)
	if first["done"] != 0.0 || achFind(first["items"], "de:gender_100") == nil {
		t.Fatal(first["done"])
	}
	now := float64(time.Now().Unix()) - 100
	events := []any{}
	for i := range 10 {
		events = append(events, J{"id": fmt.Sprintf("ach-%d", i), "at": now + float64(i), "section": "review", "lang": "en", "ref": "house", "ok": true})
	}
	a.obj("POST", "/api/journal", J{"events": events})
	fresh := a.obj("POST", "/api/achievements/check", nil)["new"]
	if achFind(fresh, "en:first_step") == nil || achFind(fresh, "en:perfect_session") == nil {
		t.Fatal(fresh)
	}
	if again := ja(a.obj("POST", "/api/achievements/check", nil)["new"]); len(again) != 0 {
		t.Fatal(again)
	}
	got := a.obj("GET", "/api/achievements", nil)
	if x := achFind(got["items"], "en:perfect_session"); x["earned"] != true || x["source"] != "server" {
		t.Fatal(x)
	}
	if achFind(got["items"], "en:gender_100") != nil {
		t.Fatal("gender in English")
	}
	ex := a.obj("POST", "/api/achievements", J{"items": []J{{"key": "cpm_200", "day": "2025-01-02", "value": 210}, {"key": "nope", "value": 1}, {"key": "cpm_300", "value": 100}}})
	if x := achFind(ex["items"], "cpm_200"); x["source"] != "device" || x["day"] != "2025-01-02" {
		t.Fatal(ex)
	}
	if achFind(ex["items"], "cpm_300") != nil {
		t.Fatal(ex)
	}
	a.do(422, "POST", "/api/achievements", J{})
	if r := a.obj("PUT", "/api/achievements/rating", J{"on": true}); r["in_rating"] != true {
		t.Fatal(r)
	}
	if a.obj("GET", "/api/achievements", nil)["in_rating"] != true {
		t.Fatal("rating not saved")
	}
	other := b.obj("GET", "/api/achievements", nil)
	if other["done"] != 0.0 || other["in_rating"] != false {
		t.Fatal("leak", other["done"])
	}
	data := a.obj("GET", "/api/achievements/data", nil)
	me := jm(data["pilot"])
	if me["callsign"] != "AchA" || me["pin_hash"] != nil || len(ja(data["study_events"])) != 10 || data["achievement_state"] != nil {
		t.Fatal(me)
	}
	if o := b.obj("GET", "/api/achievements/data", nil); o["study_events"] != nil || o["pilot_achievements"] != nil {
		t.Fatal("leak", o)
	}
}

func TestQuotes(t *testing.T) {
	t.Setenv("TRANSLATE_OFFLINE", "1")
	calls := 0
	defer api.StubQuotes(func(_ context.Context, u string) (any, error) {
		calls++
		if strings.Contains(u, "de.wikiquote.org") {
			return map[string]any{"expandtemplates": map[string]any{"wikitext": `<blockquote>Die Grenzen meiner Sprache bedeuten die Grenzen meiner Welt.</blockquote><cite>[[Ludwig Wittgenstein]]</cite>`}}, nil
		}
		if strings.Contains(u, "zenquotes") {
			return []any{map[string]any{"q": "Be kind.", "a": "Someone"}}, nil
		}
		return nil, errors.New("down")
	})()
	c := anon(t, setup(t))
	q := c.obj("GET", "/api/quotes/daily?lang=de", nil)
	if q["author"] != "Ludwig Wittgenstein" || q["source"] != "wikiquote" || q["lang"] != "de" {
		t.Fatal(q)
	}
	n := calls
	c.obj("GET", "/api/quotes/daily?lang=de", nil)
	if calls != n {
		t.Fatal("not cached")
	}
	z := c.obj("GET", "/api/quotes/daily?lang=fr", nil)
	if z["source"] != "zenquotes" || z["requested_lang"] != "fr" || z["lang"] != "en" {
		t.Fatal(z)
	}
	c.do(422, "GET", "/api/quotes/daily?lang=deu", nil)
	tr := c.obj("GET", "/api/quotes/translate?text=Hello&src=en&dst=ru", nil)
	if tr["tr"] != "[ru] Hello" || tr["approximate"] != true {
		t.Fatal(tr)
	}
	if same := c.obj("GET", "/api/quotes/translate?text=Hello&src=en&dst=en", nil); same["tr"] != "Hello" {
		t.Fatal(same)
	}
	c.do(400, "GET", "/api/quotes/translate?text=%20", nil)
}
