package api_test

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"regexp"
	"strings"
	"testing"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/api"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/courses"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/termsim"
)

//go:embed testdata/wed_routes.txt
var siteRoutes string

func termAnswer(t *testing.T, kind, id string) []string {
	t.Helper()
	m := termsim.Get(kind).Find(id)
	if m == nil {
		t.Fatal("нет миссии", id)
	}
	return m.Expected
}

// Все адреса сервера Wed_Star_Typing_Version (снято с его OpenAPI) обслуживает Go.
func TestSiteRoutes(t *testing.T) {
	param := regexp.MustCompile(`\{[^}]+\}`)
	n := 0
	for _, line := range strings.Split(strings.TrimSpace(siteRoutes), "\n") {
		n++
		method, path, _ := strings.Cut(line, " ")
		ok := false
		for _, v := range []string{"1", "linux", "de", "facts"} {
			ok = ok || api.Handles(method, param.ReplaceAllString(path, v))
		}
		if !ok {
			t.Errorf("нет: %s", line)
		}
	}
	if n < 400 {
		t.Fatal(n)
	}
}

func pngBytes(w, h int) []byte {
	var b bytes.Buffer
	_ = png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, w, h)))
	return b.Bytes()
}

func upload(t *testing.T, c *client, url string, data []byte) map[string]any {
	t.Helper()
	w := multipartCall(c.h, "POST", url, c.tok, nil, map[string][]byte{"file": data})
	if w.Code != 200 {
		t.Fatalf("%s: %d %s", url, w.Code, w.Body)
	}
	var m map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &m)
	return m
}

func TestDocFilesAndSchemes(t *testing.T) {
	h := setup(t)
	a, b := pilot(t, h, "SchA"), pilot(t, h, "SchB")
	tpl := a.obj("GET", "/api/docs/scheme/templates", nil)
	items := tpl["items"].([]any)
	if len(items) < 5 || len(tpl["blocks"].(map[string]any)) != 9 {
		t.Fatal(len(items), tpl["blocks"])
	}
	var flow, site any
	for _, x := range items {
		m := x.(map[string]any)
		if m["kind"] == "flow" && flow == nil {
			flow = m["data"]
		}
		if m["kind"] == "site" {
			site = m["data"]
		}
	}
	doc := a.obj("POST", "/api/docs/scheme", J{"title": "Схема", "data": flow})
	id := jsonNum(doc["id"])
	keys := doc["schemes"].([]any)
	if doc["kind"] != "flow" || len(keys) != 1 || doc["words"].(float64) != 0 {
		t.Fatal(doc)
	}
	key := keys[0].(string)
	for _, f := range []string{"json", "png", "svg"} {
		if code, raw := a.raw("GET", "/api/docs/"+id+"/schemes/"+key+"?fmt="+f, nil); code != 200 || len(raw) < 100 {
			t.Fatal(f, code)
		}
	}
	a.do(400, "GET", "/api/docs/"+id+"/schemes/"+key+"?fmt=zip", nil)
	if code, raw := a.raw("GET", "/api/docs/"+id+"/files/"+key, nil); code != 200 || !bytes.HasPrefix(raw, []byte("\x89PNG")) {
		t.Fatal("картинка схемы", code)
	}
	b.do(404, "GET", "/api/docs/"+id+"/files/"+key, nil)
	a.do(422, "POST", "/api/docs/"+id+"/schemes", J{"data": J{"kind": "x"}})

	// правка схемы: новая метка, прежняя версия хранит старую
	next := a.obj("POST", "/api/docs/scheme/from-steps", J{"text": "- Начало\n- Сварить кофейник\n- Конец"})["data"]
	saved := a.obj("PUT", "/api/docs/"+id, J{"title": "Схема", "body": doc["body"], "rev": 1, "scheme": J{"key": key, "data": next}})
	if k := saved["schemes"].([]any); len(k) != 1 || k[0] == key {
		t.Fatal(saved)
	}
	vers := a.obj("GET", "/api/docs/"+id+"/versions", nil)["items"].([]any)
	old := a.obj("GET", "/api/docs/"+id+"/versions/"+jsonNum(vers[0].(map[string]any)["id"]), nil)
	if !strings.Contains(old["body"].(string), key) {
		t.Fatal(old)
	}
	if n := len(a.obj("GET", "/api/docs?q=%D0%BA%D0%BE%D1%84%D0%B5%D0%B9%D0%BD%D0%B8%D0%BA", nil)["items"].([]any)); n != 1 {
		t.Fatal("поиск по надписям схемы", n)
	}

	// картинка и макет в тексте, выгрузка и обратный импорт
	text := a.obj("POST", "/api/docs", J{"title": "Отчёт", "body": "x"})
	tid := jsonNum(text["id"])
	pic := upload(t, a, "/api/docs/"+tid+"/files", pngBytes(900, 300))
	mock := a.obj("POST", "/api/docs/"+tid+"/schemes", J{"data": site})
	if pic["width"].(float64) != 900 || !strings.Contains(pic["token"].(string), "|560]") {
		t.Fatal(pic)
	}
	body := "Начало\n" + pic["token"].(string) + "\nсередина\n" + mock["token"].(string) + "\nконец"
	a.obj("PUT", "/api/docs/"+tid, J{"title": "Отчёт", "body": body, "rev": 1})
	for _, f := range []string{"txt", "md", "html", "docx", "stdoc", "pdf"} {
		code, raw := a.raw("GET", "/api/docs/"+tid+"/export?fmt="+f, nil)
		if code != 200 || len(raw) == 0 {
			t.Fatal(f, code)
		}
		if f == "stdoc" || f == "docx" {
			w := multipartNamed2(a, "/api/docs/import", "Отчёт."+f, raw)
			if !strings.Contains(w["body"].(string), "середина") || strings.Count(w["body"].(string), "](st:") < 2 {
				t.Fatal(f, w)
			}
			if f == "stdoc" && len(w["schemes"].([]any)) != 1 {
				t.Fatal(w)
			}
		}
	}
	// метка из своего документа переносит файл, чужая — нет
	copyA := a.obj("POST", "/api/docs", J{"title": "копия", "body": mock["token"]})
	copyB := b.obj("POST", "/api/docs", J{"title": "чужая", "body": mock["token"]})
	if len(copyA["schemes"].([]any)) != 1 || len(copyB["schemes"].([]any)) != 0 {
		t.Fatal(copyA, copyB)
	}
}

func multipartNamed2(c *client, url, name string, data []byte) map[string]any {
	w := multipartNamedTok(c.h, url, "file", name, data, c.tok)
	var m map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &m)
	if w.Code != 200 {
		c.t.Fatalf("%s: %d %s", url, w.Code, w.Body)
	}
	return m
}

func TestTerminalMissionHintReset(t *testing.T) {
	h := setup(t)
	for _, kind := range []string{"linux", "docker", "powershell"} {
		a := pilot(t, h, "Term"+kind)
		base := "/api/lounge/terminal/" + kind
		tr := termsim.Get(kind)
		var m *termsim.Mission
		for i := range tr.Missions {
			if len(tr.Missions[i].Tips) > 0 && len(tr.Missions[i].Expected) > 0 {
				m = &tr.Missions[i]
				break
			}
		}
		a.obj("POST", base+"/mission", J{"mission_id": m.ID})
		if tip := a.obj("POST", base+"/hint", J{"mission_id": m.ID, "level": 1}); len(fmt.Sprint(tip)) < 10 {
			t.Error(kind, tip)
		}
		var r map[string]any
		for _, cmd := range m.Expected {
			r = a.obj("POST", base+"/exec", J{"cmd": cmd, "mission_id": m.ID})
		}
		if r["solved"] != true || r["xp_gained"].(float64) <= 0 {
			t.Error(kind, m.ID, r)
		}
		a.obj("POST", base+"/reset", J{})
	}
}

func TestLoungeCoursesFlow(t *testing.T) {
	h := setup(t)
	a, g := pilot(t, h, "Student"), anon(t, h)
	list := a.list("GET", "/api/lounge/courses", nil)
	if len(list) < 15 {
		t.Fatal(len(list))
	}
	for _, x := range list {
		id := x.(map[string]any)["id"].(string)
		det := a.obj("GET", "/api/lounge/courses/"+id, nil)
		if raw, _ := json.Marshal(det); bytes.Contains(raw, []byte(`"solution"`)) || bytes.Contains(raw, []byte(`"right"`)) {
			t.Error(id, "ответы уходят клиенту")
		}
	}
	for _, id := range []string{"sql", "mongo", "golang"} {
		var task *courses.Item
		for _, l := range courses.Lessons(id) {
			for _, it := range l.Items {
				if it.Kind == "code" && task == nil {
					task = it
				}
			}
		}
		if task == nil {
			t.Error(id, "нет задач")
			continue
		}
		r := a.obj("POST", "/api/lounge/courses/"+id+"/run", J{"code": task.Solution, "item": task.ID})
		if r["ok"] != true || r["xp_gained"].(float64) <= 0 {
			t.Error(id, task.ID, r)
		}
		a.obj("PUT", "/api/lounge/courses/"+id+"/draft", J{"item": task.ID, "code": "черновик"})
		if d := a.obj("GET", "/api/lounge/courses/"+id, nil)["drafts"].(map[string]any); d[task.ID] != "черновик" {
			t.Error(id, d)
		}
		if r := g.obj("POST", "/api/lounge/courses/"+id+"/run", J{"code": task.Solution, "item": task.ID}); r["ok"] != true || r["saved"] != false {
			t.Error("гость", id, r)
		}
	}
	a.do(422, "POST", "/api/lounge/courses/python/run", J{"code": "print(1)"})
}

func TestDrillsFlow(t *testing.T) {
	h := setup(t)
	a := pilot(t, h, "Reader")
	cat := a.obj("GET", "/api/speedread/drills", nil)
	raw, _ := json.Marshal(cat)
	codes := map[string]bool{}
	for _, c := range regexp.MustCompile(`"code":"(E-[A-Z]+)"`).FindAllSubmatch(raw, -1) {
		codes[string(c[1])] = true
	}
	if len(codes) < 5 {
		t.Fatal(codes)
	}
	n := 0
	for code := range codes {
		if status, _ := a.raw("GET", "/api/speedread/drills/"+code+"?lang=ru&wpm=200", nil); status == 200 {
			n++
		}
	}
	if n < 5 {
		t.Fatal("заданий", n)
	}
}

func TestCommRooms(t *testing.T) {
	h := setup(t)
	a, b, c := pilot(t, h, "ComA"), pilot(t, h, "ComB"), pilot(t, h, "ComC")
	st := a.obj("GET", "/api/comm/state", nil)
	rooms := st["rooms"].([]any)
	if len(rooms) < 2 {
		t.Fatal(st)
	}
	room := "/api/comm/rooms/" + jsonNum(rooms[0].(map[string]any)["id"])
	m := a.obj("POST", room+"/messages", J{"text": "привет"})
	mid := jsonNum(m["id"])
	r := b.obj("POST", "/api/comm/messages/"+mid+"/react", J{"emoji": "👍"})
	if !strings.Contains(fmt.Sprint(r["reactions"]), "👍") {
		t.Fatal(r)
	}
	b.do(403, "PATCH", "/api/comm/messages/"+mid, J{"text": "взлом"})
	a.obj("PATCH", "/api/comm/messages/"+mid, J{"text": "исправлено"})
	b.obj("POST", room+"/messages", J{"text": "ответ", "reply_to": m["id"]})
	if s := b.obj("GET", room+"/search?q=%D0%B8%D1%81%D0%BF%D1%80", nil); !strings.Contains(fmt.Sprint(s), "исправлено") {
		t.Fatal(s)
	}
	f := a.obj("POST", room+"/files", string(pngBytes(300, 200)))
	pic := a.obj("POST", room+"/messages", J{"text": "", "files": []any{f["id"]}})
	fid := jsonNum(f["id"])
	if code, raw := b.raw("GET", "/api/comm/files/"+fid+"/image", nil); code != 200 || len(raw) < 50 {
		t.Fatal(code, pic)
	}
	a.obj("DELETE", "/api/comm/messages/"+mid, nil)

	// личный диалог по запросу: третий его не видит
	dm := a.obj("POST", "/api/comm/dm", J{"callsign": "ComB"})
	did := "/api/comm/rooms/" + jsonNum(dm["id"])
	a.obj("POST", did+"/messages", J{"text": "тайна"})
	if d := b.obj("GET", "/api/comm/state", nil)["dms"].([]any); len(d) != 1 || d[0].(map[string]any)["status"] != "request" {
		t.Fatal(d)
	}
	b.obj("POST", did+"/answer", J{"on": true})
	b.obj("POST", did+"/messages", J{"text": "принято"})
	if code, _ := c.raw("GET", did+"/messages", nil); code != 404 && code != 403 {
		t.Fatal("чужой диалог", code)
	}
	b.obj("POST", "/api/comm/blocks/"+fmt.Sprint(a.id), nil)
	a.do(403, "POST", did+"/messages", J{"text": "ещё"})
	c.do(403, "GET", "/api/comm/moderation", nil)
}

func TestAgentRightsAndCount(t *testing.T) {
	h := setup(t)
	a := pilot(t, h, "Agent")
	r := a.obj("POST", "/api/orion/agents", J{"name": "Бот", "kind": "openai_compat", "access": "commander", "base_url": "https://openrouter.ai/api/v1", "model": "openrouter/free"})
	if r["access"] != "crew" || !strings.Contains(r["manners"].(string), "Бот") {
		t.Fatal(r)
	}
	if a.obj("GET", "/api/orion/config", nil)["developer"] != false {
		t.Fatal("developer")
	}
	if n := anon(t, h).obj("GET", "/api/v1/accounts/count", nil); n["accounts"] == nil || n["online"] == nil {
		t.Fatal(n)
	}
}
