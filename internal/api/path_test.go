package api_test

import (
	"fmt"
	"net/url"
	"testing"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/api"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/mylingo"
)

func jm(v any) J       { return v.(map[string]any) }
func ja(v any) []any   { return v.([]any) }
func status(v any) any { return jm(jm(v)["info"])["status"] }

func TestPathProgress(t *testing.T) {
	h := setup(t)
	a, b := pilot(t, h, "PathA"), pilot(t, h, "PathB")
	for _, code := range []string{"de", "en"} {
		base := "/api/languages/" + code + "/path"
		lv := a.obj("GET", base, nil)
		if lv["level"] != "A1" || len(ja(lv["lessons"])) == 0 || lv["next"] != 0.0 {
			t.Fatal(lv["level"], lv["next"])
		}
		lesson := a.obj("GET", base+"/A1/1", nil)
		item := jm(ja(jm(ja(lesson["blocks"])[0])["items"])[0])
		key := item["key"].(string)
		card := a.obj("GET", base+"/A1/1/card?key="+url.QueryEscape(key), nil)
		if len(ja(card["steps"])) == 0 {
			t.Fatal(card)
		}
		a.do(422, "POST", base+"/A1/1/result", J{"key": key})
		anon(t, h).do(401, "POST", base+"/A1/1/result", J{"key": key, "score": 90})
		res := a.obj("POST", base+"/A1/1/result", J{"key": key, "step": 0, "score": 95})
		if status(ja(res["steps"])[0]) != "mastered" {
			t.Fatal(res)
		}
		other := b.obj("GET", base+"/A1/1/card?key="+url.QueryEscape(key), nil)
		if status(other) != "not_started" {
			t.Fatal("leak", other)
		}
		for _, bl := range ja(lesson["blocks"]) {
			it := jm(ja(jm(bl)["items"])[0])
			c := a.obj("GET", base+"/A1/1/card?key="+url.QueryEscape(it["key"].(string)), nil)
			if it["kind"] == "verb" {
				if len(ja(c["steps"])) != 12 {
					t.Fatal(c)
				}
				a.obj("POST", base+"/A1/1/result", J{"key": it["key"], "step": 0, "score": 90})
				a.obj("POST", base+"/A1/1/result", J{"key": it["key"], "mark": "known"})
				if len(jm(a.obj("GET", "/api/english/verbs/marks", nil)["marks"])) != 1 {
					t.Fatal("verb mark not shared")
				}
			}
		}
		a.do(404, "GET", base+"/A1/9999", nil)
	}
	if lv := a.obj("GET", "/api/languages/en/path?level=A2", nil); lv["unlocked"] != false {
		t.Fatal(lv)
	}
	a.do(403, "GET", "/api/languages/en/path/A2/1", nil)
	a.do(404, "GET", "/api/languages/xx/path", nil)
}

func TestDrillsAPI(t *testing.T) {
	h := setup(t)
	a, b := pilot(t, h, "DrillA"), pilot(t, h, "DrillB")
	for _, code := range []string{"fr", "en"} {
		base := "/api/languages/" + code + "/drills"
		home := a.obj("GET", base, nil)
		for _, d := range ja(home["drills"]) {
			name := jm(d)["name"].(string)
			s := a.obj("GET", base+"/"+name+"?level=A1", nil)
			card := jm(ja(s["cards"])[0])
			body := J{"level": "A1", "id": card["id"]}
			switch name {
			case "dictation":
				body["text"] = card["text"]
			case "shadow":
				body["said"] = []any{card["text"]}
			case "gender":
				body["option"] = ja(ja(s["options"])[0])[0]
			default:
				body["option"] = "0"
			}
			got := a.obj("POST", base+"/"+name+"/answer", body)
			if (name == "dictation" || name == "shadow") && got["ok"] != true {
				t.Fatal(name, got)
			}
			if name == "dictation" {
				body["text"] = "qqq"
				if miss := a.obj("POST", base+"/"+name+"/answer", body); len(ja(miss["missed"])) == 0 {
					t.Fatal(miss)
				}
			}
		}
		for _, d := range ja(a.obj("GET", base, nil)["drills"]) {
			if jm(jm(d)["stats"])["started"] != 1.0 {
				t.Fatal(d)
			}
		}
		for _, d := range ja(b.obj("GET", base, nil)["drills"]) {
			if jm(jm(d)["stats"])["started"] != 0.0 {
				t.Fatal("leak", d)
			}
		}
		a.do(404, "GET", base+"/nope?level=A1", nil)
	}
}

func TestIntegrationPath(t *testing.T) {
	h := setup(t)
	a, b := pilot(t, h, "IntA"), pilot(t, h, "IntB")
	body := J{"progress": J{"de:w:1": J{"wordBest": 90, "at": 100}}, "marks": J{"s1": J{"marks": J{"x": "known"}}}, "full": true}
	out := a.obj("POST", "/api/integration/path", body)
	if jm(jm(out["progress"])["de:w:1"])["wordBest"] != 90.0 || jm(jm(jm(out["marks"])["s1"])["marks"])["x"] != "known" {
		t.Fatal(out)
	}
	if o := b.obj("GET", "/api/integration/path", nil); len(jm(o["progress"])) != 0 {
		t.Fatal("leak", o)
	}
	anon(t, h).do(401, "GET", "/api/integration/path", nil)
}

func TestIntegrationSync(t *testing.T) {
	h := setup(t)
	a, b := pilot(t, h, "SyncA"), pilot(t, h, "SyncB")
	delta := J{"callsign": "SyncA", "xp": 50, "missions": J{"en-01": 2}, "keys": J{"a": []int{5, 1}},
		"runs": []J{{"mode": "cargo", "chars": 100, "typed": 100, "cpm": 150, "elapsed": 40, "acc": 98, "ts": 1700000000}},
		"path": J{"w:house": J{"wordBest": 80, "at": 5}},
		"langs": J{
			"en": J{"known": []string{"house"}, "cards": J{"house": J{"interval": 3, "reps": 2}}, "scores": J{"go:4": 90}, "marks": J{"go": "known"},
				"lists": []J{{"name": "L", "slugs": []string{"house"}}}, "wf": []string{"x"}, "grammar": []string{"u001"}, "xp": 10},
			"de": J{"known": []string{"haus"}, "unsure": []string{"baum"}, "cards": J{"baum": J{"interval": 1, "reps": 1}}, "xp": 7},
		}}
	if r := a.obj("POST", "/api/integration/sync", delta); r["xp"] != 50.0 {
		t.Fatal(r)
	}
	b.do(409, "POST", "/api/integration/sync", delta)
	got := a.obj("GET", "/api/integration/sync", nil)
	en, de := jm(jm(got["langs"])["en"]), jm(jm(got["langs"])["de"])
	if ja(en["known"])[0] != "house" || jm(en["scores"])["go:past_simple"] != 90.0 || en["xp"] != 10.0 || len(ja(got["runs"])) != 1 {
		t.Fatal(en)
	}
	if ja(de["known"])[0] != "haus" || ja(de["unsure"])[0] != "baum" || de["xp"] != 7.0 {
		t.Fatal(de)
	}
	if _, ok := jm(got["path"])["w:house"]; !ok {
		t.Fatal(got["path"])
	}
	r := jm(a.obj("POST", "/api/integration/sync", delta)["report"])
	if r["runs"] != 0.0 || r["path"] != 0.0 {
		t.Fatal(r)
	}
	if o := b.obj("GET", "/api/integration/sync", nil); len(jm(o["path"])) != 0 || len(ja(o["runs"])) != 0 {
		t.Fatal("leak", o)
	}
	cards := a.obj("GET", "/api/typing-cards/en?source=known", nil)
	if cards["source"] != "known" || len(ja(cards["sources"])) != 6 {
		t.Fatal(cards)
	}
	if o := b.obj("GET", "/api/typing-cards/en?source=known", nil); o["total"] != 0.0 {
		t.Fatal("leak", o)
	}
	a.obj("GET", "/api/typing-cards/de", nil)
	a.do(404, "GET", "/api/typing-cards/xx", nil)
}

func TestLocalizeAndPartners(t *testing.T) {
	t.Setenv("TRANSLATE_OFFLINE", "1")
	t.Setenv("DEV_PILOTS", "Dev")
	h := setup(t)
	dev, user := pilot(t, h, "Dev"), pilot(t, h, "User")
	tr := jm(user.obj("POST", "/api/localize", J{"dst": "ru", "texts": []string{" дом ", "house"}})["tr"])
	if tr["дом"] != "дом" || len(tr) != 1 {
		t.Fatal(tr)
	}
	user.do(422, "POST", "/api/localize", J{"dst": "xx1", "texts": []string{}})
	p := J{"name": "Школа", "cities": []string{"г. Москва"}, "langs": []string{"de"}, "consent": true}
	user.do(403, "POST", "/api/courses/partners", p)
	id := dev.obj("POST", "/api/courses/partners", p)["id"]
	if ps := ja(anon(t, h).obj("GET", "/api/courses/partners?lang=de&city="+url.QueryEscape("москва"), nil)["partners"]); len(ps) != 1 {
		t.Fatal(ps)
	}
	dev.obj("DELETE", "/api/courses/partners/"+fmt.Sprint(id), nil)
}

func TestMyLingoRoutes(t *testing.T) {
	if m := mylingo.Missing(api.Handles); len(m) > 0 {
		t.Fatal(m)
	}
}
