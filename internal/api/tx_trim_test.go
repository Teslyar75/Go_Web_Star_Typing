package api_test

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestTxTrim(t *testing.T) {
	raw, err := os.ReadFile("../booktrim/testdata/data_book_trim.json")
	if err != nil {
		t.Fatal(err)
	}
	var d struct {
		Cases []struct{ Text, Cut string }
	}
	if err := json.Unmarshal(raw, &d); err != nil {
		t.Fatal(err)
	}
	book := d.Cases[0].Text
	h, _ := txDirect(t)
	a, b := pilot(t, h, "Alpha"), pilot(t, h, "Beta")
	anon(t, h).do(401, "POST", "/api/texts/trim-plan", J{"text": book})
	plan := a.obj("POST", "/api/texts/trim-plan", J{"text": book})
	if plan["by"] != "rules" || plan["reason"] == "" { // агента в проверке нет: по признакам и с причиной
		t.Fatal(plan)
	}
	var ranges []any
	for _, x := range plan["items"].([]any) {
		ranges = append(ranges, x.(map[string]any)["ranges"].([]any)...)
	}
	if r := a.obj("POST", "/api/texts/trim", J{"text": book, "ranges": ranges}); r["text"] != d.Cases[0].Cut {
		t.Fatal(r)
	}
	a.do(422, "POST", "/api/texts/trim", J{"text": book, "ranges": []any{}})
	id := a.obj("POST", "/api/texts", J{"title": "Дорога", "lang": "ru", "content": book})["id"]
	place := 0
	for _, s := range a.list("GET", "/api/texts/"+itoaF(id)+"/segments?limit=500", nil) {
		if m := s.(map[string]any); strings.HasPrefix(m["original"].(string), "Третья") {
			place = int(m["idx"].(float64))
		}
	}
	a.obj("PUT", "/api/library/"+itoaF(id)+"/position", J{"sentence_id": place, "mode": "book"})
	b.do(404, "POST", "/api/texts/trim", J{"text_id": id, "ranges": ranges})
	fresh := a.obj("POST", "/api/texts/trim", J{"text_id": id, "ranges": ranges, "title": "Дорога — только текст"})
	if fresh["text_id"] == id || fresh["title"] != "Дорога — только текст" {
		t.Fatal(fresh)
	}
	body := a.obj("GET", "/api/texts/"+itoaF(fresh["text_id"])+"/content", nil)["body"].(string)
	full := a.obj("GET", "/api/texts/"+itoaF(id)+"/content", nil)["body"].(string)
	if strings.Contains(body, "Критик") || !strings.Contains(full, "Критик") {
		t.Fatal("не то вырезано")
	}
	at := itoaF(a.obj("GET", "/api/library/"+itoaF(fresh["text_id"])+"/position", nil)["sentence_id"])
	if s := a.list("GET", "/api/texts/"+itoaF(fresh["text_id"])+"/segments?limit=1&offset="+at, nil); !strings.HasPrefix(s[0].(map[string]any)["original"].(string), "Третья") {
		t.Fatal(at, s)
	}
	a.do(400, "POST", "/api/texts/trim", J{"text_id": id, "ranges": []any{[]any{0, 9999}}})
}

func itoaF(v any) string { b, _ := json.Marshal(v); return string(b) }
