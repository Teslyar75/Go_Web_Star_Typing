package api_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/planet"
)

// answerOf — верный ответ на задание: лист собирается тем же seed, что на сервере.
func answerOf(t planet.Task) string {
	if t.Kind == "spell" {
		return strings.Join(strings.Split(t.Answer(), ""), " ")
	}
	return t.Answer()
}

func TestPlanetPartFromStartToFuel(t *testing.T) {
	p := pilot(t, setup(t), "Planet1")
	home := p.obj("GET", "/api/planet?lang=de", nil)
	if home["paper"] != nil || len(home["themes"].([]any)) != 10 || len(home["frames"].([]any)) != 45 || home["total"] != 10.0 || home["energy"] != 2.0 {
		t.Fatal("первый заход", home["paper"], home["energy"])
	}
	p.do(409, "POST", "/api/planet/start", `{"theme":"food","part":"test","lang":"de"}`)
	p.do(404, "POST", "/api/planet/start", `{"theme":"moon","part":"words","lang":"de"}`)
	p.do(404, "POST", "/api/planet/start", `{"theme":"food","part":"words","lang":"ru"}`)

	out := p.obj("POST", "/api/planet/start", `{"theme":"food","part":"words","lang":"de"}`)
	tasks := planet.A1().Paper("food", "words", "de", "ru", 0)
	paper := out["paper"].(map[string]any)
	if paper["size"] != 10.0 || paper["task"].(map[string]any)["prompt"] != tasks[0].Prompt {
		t.Fatal("лист", paper)
	}
	if raw, _ := json.Marshal(out); strings.Contains(string(raw), tasks[0].Answer()) {
		t.Fatal("верный ответ ушёл в браузер раньше времени")
	}
	// ошибка, подсказка, повтор того же нажатия
	bad := p.obj("POST", "/api/planet/answer", map[string]any{"i": 0, "text": "zzz"})
	if v := bad["verdict"].(map[string]any); v["ok"] != false || v["phrase"] != "" || v["wrong"] != "zzz" || bad["paper"].(map[string]any)["hint"] == "" {
		t.Fatal("ошибка", bad)
	}
	hint := p.obj("POST", "/api/planet/hint", map[string]any{"i": 0})["paper"].(map[string]any)["hint"]
	if hint != planet.Show(tasks[0].Answer()) {
		t.Fatal("вторая подсказка — вся фраза:", hint)
	}
	good := p.obj("POST", "/api/planet/answer", map[string]any{"i": 0, "text": answerOf(tasks[0])})
	if v := good["verdict"].(map[string]any); v["ok"] != true || v["got"] != 0.0 {
		t.Fatal("показанная фраза баллов не даёт", v)
	}
	p.do(409, "POST", "/api/planet/answer", map[string]any{"i": 0, "text": answerOf(tasks[0])})
	p.do(422, "POST", "/api/planet/answer", map[string]any{"i": 1, "text": "  "})

	// лист ждёт на сервере; остальное голосом
	if at := p.obj("GET", "/api/planet", nil); at["lang"] != "de" || at["paper"].(map[string]any)["i"] != 1.0 {
		t.Fatal("начатое потерялось", at["paper"])
	}
	for i := 1; i < 10; i++ {
		out = p.obj("POST", "/api/planet/answer", map[string]any{"i": i, "heard": []string{"шум", answerOf(tasks[i])}})
	}
	r := out["result"].(map[string]any)
	if r["percent"] != 90.0 || r["stars"] != 3.0 || r["fuel"] != true || out["energy"] != 3.0 {
		t.Fatal("итог", r, out["energy"])
	}
	home = p.obj("GET", "/api/planet", nil)
	if home["paper"] != nil || home["themes"].([]any)[1].(map[string]any)["best"].(map[string]any)["words"] != 90.0 {
		t.Fatal("результат не записан")
	}
	// у другого языка свой прогресс
	if en := p.obj("GET", "/api/planet?lang=en", nil); len(en["themes"].([]any)[1].(map[string]any)["best"].(map[string]any)) != 0 {
		t.Fatal("языки смешались")
	}
}

func TestPlanetStoryWithoutAI(t *testing.T) {
	p := pilot(t, setup(t), "Planet2")
	tasks := planet.A1().Paper("home", "story", "en", "ru", 0)
	p.obj("POST", "/api/planet/start", `{"theme":"home","part":"story","lang":"en"}`)
	p.do(409, "POST", "/api/planet/answer", map[string]any{"i": 0, "text": "I live here"})
	p.do(409, "POST", "/api/planet/appeal", map[string]any{"i": 0})
	v := p.obj("POST", "/api/planet/tell", map[string]any{"i": 0, "text": tasks[0].Answer()})["verdict"].(map[string]any)
	if m := v["mark"].(map[string]any); v["got"] != 10.0 || m["language"] != -1.0 {
		t.Fatal("хороший рассказ без ИИ — десять баллов", v)
	}
	if out := p.obj("POST", "/api/planet/tell", map[string]any{"i": 1, "text": "no"}); out["result"].(map[string]any)["passed"] != false {
		t.Fatal("пустой рассказ не сдаёт часть", out)
	}
}

func TestPlanetNeedsLoginToPlay(t *testing.T) {
	h := setup(t)
	a := anon(t, h)
	if a.obj("GET", "/api/planet", nil)["lang"] != "en" {
		t.Fatal("посмотреть комикс можно и без входа")
	}
	a.do(401, "POST", "/api/planet/start", `{"theme":"food","part":"words","lang":"de"}`)
	p := pilot(t, h, "Planet3")
	p.obj("PUT", "/api/planet/place", `{"lang":"it","frame":999}`)
	if s := p.obj("GET", "/api/planet", nil); s["lang"] != "it" || s["frame"] != 44.0 {
		t.Fatal(s["lang"], s["frame"])
	}
	p.obj("POST", "/api/planet/start", `{"theme":"food","part":"words","lang":"it"}`)
	if p.obj("POST", "/api/planet/stop", `{}`)["paper"] != nil || p.obj("GET", "/api/planet", nil)["paper"] != nil {
		t.Fatal("лист закрыт")
	}
}

func TestPlanetSectorFromOrderToStars(t *testing.T) {
	p := pilot(t, setup(t), "Planet4")
	land := func() map[string]any { return p.obj("GET", "/api/planet?lang=en", nil)["land"].(map[string]any) }
	first := land()
	if s := first["sectors"].([]any); len(s) != 6 || s[0].(map[string]any)["open"] != true || s[1].(map[string]any)["open"] != false || first["name"] != "Max" {
		t.Fatal("карта", first)
	}
	p.do(409, "POST", "/api/planet/sector", `{"id":"a1-2","lang":"en"}`)
	p.do(404, "POST", "/api/planet/sector", `{"id":"a1-9","lang":"en"}`)
	p.do(422, "PUT", "/api/planet/place", `{"name":"Робот"}`)
	if p.obj("PUT", "/api/planet/place", `{"name":"rex"}`)["name"] != "Rex" {
		t.Fatal("имя")
	}
	view := p.obj("POST", "/api/planet/sector", `{"id":"a1-1","lang":"en"}`)["sector"].(map[string]any)
	// сервер знает сектор по тому же seed: соберём верные ответы рядом
	mirror := planet.NewSector("a1-1", "en", "ru", 0, nil, nil, func(string) int { return 0 })
	if view["task"] != mirror.Task("Rex") || view["size"] != 11.0 {
		t.Fatal("задание", view["task"], mirror.Task("Rex"))
	}
	if raw, _ := json.Marshal(view); strings.Contains(string(raw), mirror.Phrase(1)) {
		t.Fatal("верный приказ ушёл в браузер раньше времени")
	}
	bad := p.obj("POST", "/api/planet/sector/answer", map[string]any{"n": 0, "text": "zzz"})
	if bad["verdict"].(map[string]any)["ok"] != false || bad["energy"] != 2.0 {
		t.Fatal("ошибка энергию не тратит", bad)
	}
	mirror.Answer("zzz", nil, "Rex")
	p.obj("POST", "/api/planet/sector/do", map[string]any{"n": 0, "do": "harder"})
	mirror.Raise(1)
	var out map[string]any
	for n := 0; !mirror.Over(); n++ {
		say := mirror.Phrase(mirror.Level())
		if !mirror.Built() {
			say = "Rex, " + say
		}
		out = p.obj("POST", "/api/planet/sector/answer", map[string]any{"n": n, "heard": []string{say}})
		mirror.Answer("", []string{say}, "Rex")
		if out["verdict"].(map[string]any)["ok"] != true {
			t.Fatal(n, say, out)
		}
	}
	p.do(409, "POST", "/api/planet/sector/answer", map[string]any{"n": 11, "text": "x"})
	if r := out["result"].(map[string]any); r["stars"] != 3.0 || r["next"] != "a1-2" || out["energy"] != 1.0 {
		t.Fatal("итог", r, out["energy"])
	}
	s := land()["sectors"].([]any)
	if s[0].(map[string]any)["stars"] != 3.0 || s[0].(map[string]any)["paid"] != false || s[1].(map[string]any)["open"] != true {
		t.Fatal("карта после победы", s[0])
	}
	// повтор пройденного сектора снова стоит энергию; без энергии не лететь
	p.obj("POST", "/api/planet/sector", `{"id":"a1-1","lang":"en"}`)
	if p.obj("POST", "/api/planet/sector/do", `{"do":"stop"}`)["sector"] != nil {
		t.Fatal("вылет закрыт")
	}
	de := p.obj("GET", "/api/planet?lang=de", nil)["land"].(map[string]any)["sectors"].([]any)
	if de[0].(map[string]any)["stars"] != 0.0 {
		t.Fatal("языки смешались")
	}
}

func TestPlanetMockExamWaitsForTheTopics(t *testing.T) {
	p := pilot(t, setup(t), "Planet5")
	themes := p.obj("GET", "/api/planet?lang=en", nil)["themes"].([]any)
	last := themes[len(themes)-1].(map[string]any)
	if last["id"] != "final" || last["open"] != false || len(last["parts"].([]any)) != 4 {
		t.Fatal(last)
	}
	p.do(409, "POST", "/api/planet/start", `{"theme":"final","part":"read","lang":"en"}`)
	p.do(409, "POST", "/api/planet/start", `{"theme":"food","part":"test","lang":"en"}`)
	t.Setenv("DEV_PILOTS", "Planet5")
	home := p.obj("GET", "/api/planet?lang=en", nil)
	for _, v := range home["themes"].([]any) { // разработчику открыты все темы и проверки
		if x := v.(map[string]any); x["open"] != true || x["test_open"] != true {
			t.Fatal(x["id"], x["open"], x["test_open"])
		}
	}
	for _, v := range home["land"].(map[string]any)["sectors"].([]any) {
		if v.(map[string]any)["open"] != true {
			t.Fatal(v)
		}
	}
	p.obj("POST", "/api/planet/start", `{"theme":"food","part":"test","lang":"en"}`)
	p.do(404, "POST", "/api/planet/start", `{"theme":"final","part":"words","lang":"en"}`)
	out := p.obj("POST", "/api/planet/start", `{"theme":"final","part":"read","lang":"en"}`)
	if out["paper"].(map[string]any)["size"] != 10.0 {
		t.Fatal(out)
	}
	for i, k := range planet.A1().Paper("final", "read", "en", "ru", 0) {
		out = p.obj("POST", "/api/planet/answer", map[string]any{"i": i, "text": answerOf(k)})
	}
	if r := out["result"].(map[string]any); r["percent"] != 100.0 || r["level"] != false {
		t.Fatal("один модуль — ещё не уровень", r)
	}
}
