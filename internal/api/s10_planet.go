package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/planet"
)

// «Оживи планету»: комикс-экзамен уровня. Ответы сверяет сервер; верный ответ уходит в браузер только после решения.

func init() {
	on("GET", "/api/planet", planetHome)
	on("PUT", "/api/planet/place", planetPlace)
	on("POST", "/api/planet/start", planetStart)
	on("POST", "/api/planet/answer", planetAnswer)
	on("POST", "/api/planet/hint", planetHint)
	on("POST", "/api/planet/tell", planetTell)
	on("POST", "/api/planet/appeal", planetAppeal)
	on("POST", "/api/planet/stop", planetStop)
}

const (
	planetEnergy    = 2 // чтобы попробовать игру до первого занятия
	planetEnergyCap = 5
	planetLong      = 1200 // знаков в рассказе или письме
)

var (
	planetStudy = map[string]string{"en": "английский", "de": "немецкий", "fr": "французский", "es": "испанский", "it": "итальянский"}
	planetUI    = map[string]string{"ru": "русский", "uk": "українська", "en": "English", "de": "Deutsch", "es": "Español", "fr": "Français", "it": "Italiano"}
)

// planetState — прогресс пилота: у каждого языка свой, ключ темы «en:family», как на десктопе.
type planetState struct {
	Lang   string                 `json:"lang"`
	Frame  int                    `json:"frame"` // -1 — страница героев
	Energy int                    `json:"energy"`
	Exam   map[string]*planet.Row `json:"exam"`
	Flight *planet.Flight         `json:"flight,omitempty"`

	Name    string                   `json:"name"`    // как звать терраформер
	Sectors map[string]*planetValley `json:"sectors"` // «en:a1-1»
	Named   map[string]int           `json:"named"`   // «en:tree» — сколько раз назвал сам
	Sorties int                      `json:"sorties"` // удачных вылетов: меняет порядок слов
	Sector  *planet.Sector           `json:"sector,omitempty"`
	Day     string                   `json:"day"`     // за какой день считается Counted
	Counted int                      `json:"counted"` // энергии за этот день уже начислено
	XPSeen  *int                     `json:"xp_seen"` // баллы пилота, уже обменянные на энергию
}

func (s *planetState) row(lang, theme string) *planet.Row {
	r := s.Exam[lang+":"+theme]
	if r == nil {
		r = &planet.Row{}
		s.Exam[lang+":"+theme] = r
	}
	if r.Best == nil {
		r.Best = map[string]int{}
	}
	return r
}

func planetRead(raw string) *planetState {
	s := &planetState{Frame: -1, Energy: planetEnergy}
	_ = json.Unmarshal([]byte(raw), s)
	if s.Exam == nil {
		s.Exam = map[string]*planet.Row{}
	}
	if s.Name == "" {
		s.Name = "Max"
	}
	if s.Sectors == nil {
		s.Sectors = map[string]*planetValley{}
	}
	if s.Named == nil {
		s.Named = map[string]int{}
	}
	if x := s.Sector; x != nil && planet.A1().Land.SectorAt(x.ID) < 0 {
		s.Sector = nil
	}
	if f := s.Flight; f != nil && f.Tasks() == nil { // тему убрали из материала
		s.Flight = nil
	}
	return s
}

func (c *ctx) planetLoad() (*planetState, error) {
	if c.opt() == nil {
		return planetRead(""), nil
	}
	row, err := c.row(`SELECT state FROM planet_state WHERE pilot_id=?`, c.pid())
	if err != nil {
		return nil, err
	}
	s := planetRead(str(row["state"]))
	xp, err := c.planetXP()
	if err != nil {
		return nil, err
	}
	s.settle(xp, time.Now())
	return s, nil
}

// planetChange меняет прогресс одной транзакцией: ответ ИИ ждут долго, и за это время лист мог уйти вперёд.
func (c *ctx) planetChange(fn func(s *planetState) (any, error)) (out any, err error) {
	p, err := c.me()
	if err != nil {
		return nil, err
	}
	xp, err := c.planetXP()
	if err != nil {
		return nil, err
	}
	err = s2Tx(c, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(c, `INSERT INTO planet_state(pilot_id, state) VALUES(?, '{}') ON CONFLICT(pilot_id) DO NOTHING`, p.ID); err != nil {
			return err
		}
		var raw string
		if err := tx.QueryRowContext(c, `SELECT state FROM planet_state WHERE pilot_id=?`, p.ID).Scan(&raw); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		s := planetRead(raw)
		s.settle(xp, time.Now())
		var err error
		if out, err = fn(s); err != nil {
			return err
		}
		b, err := json.Marshal(s)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(c, `UPDATE planet_state SET state=? WHERE pilot_id=?`, string(b), p.ID)
		return err
	})
	return out, err
}

func (c *ctx) planetLang(s *planetState) string {
	for _, l := range []string{c.q("lang"), s.Lang} {
		if planetStudy[l] != "" {
			return l
		}
	}
	if p := c.opt(); p != nil {
		if row, _ := c.row(`SELECT learning_language FROM pilots WHERE id=?`, p.ID); planetStudy[str(row["learning_language"])] != "" {
			return str(row["learning_language"])
		}
	}
	return "en"
}

// planetHome — всё для комикса: темы с прогрессом, кадры, герои и начатый лист.
func planetHome(c *ctx) (any, error) {
	s, err := c.planetLoad()
	if err != nil {
		return nil, err
	}
	p, lang, ui := planet.A1(), c.planetLang(s), orEmpty(c.uiLang(), "ru")
	at := 0
	for i, l := range p.Target {
		if l == lang {
			at = i
		}
	}
	u := func(v planet.Seven) string { return p.At(v, ui) }
	ut := func(v planet.Texts) string { return p.At(planet.Seven(v), ui) }
	themes, passed, dev := []M{}, 0, c.opt() != nil && c.isDev() // разработчику открыто всё
	for i := range p.Themes {
		th := &p.Themes[i]
		r := s.row(lang, th.ID)
		part := "start"
		signal := "signal"
		if r.Passed() {
			part, signal = "done", "reply"
			passed++
		}
		m := M{"id": th.ID, "name": u(th.Name), "heading": u(th.Heading), "title": ut(th.Story["title"]), "text": ut(th.Story[part]), "signal": th.Story[signal][at],
			"best": r.Best, "stage": r.Stage, "due": r.Due, "test_open": dev || r.Open("test"), "open": dev || th.ID != planet.Final || s.topicsPassed(lang), "parts": planet.PartsOf(th.ID), "passed": r.Passed(), "closed": r.Closed(), "speakers": th.Speakers, "planet": ""}
		if r.Passed() {
			m["planet"] = ut(th.Story["planet"])
		}
		themes = append(themes, m)
	}
	frames := make([]M, len(p.Frames))
	for i, f := range p.Frames {
		frames[i] = M{"theme": f.Theme, "text": u(f.Text), "page": f.Page, "box": f.Box}
	}
	intro := make([]M, len(p.Intro))
	for i, x := range p.Intro {
		intro[i] = M{"art": x.Art, "n": x.N, "text": u(x.Text)}
	}
	cast := M{}
	for who, v := range p.Cast {
		cast[who] = M{"name": u(v.Name), "about": u(v.About)}
	}
	names, parts := M{}, []M{}
	for id, v := range p.Names {
		names[id] = u(v)
	}
	for _, id := range planet.Parts {
		parts = append(parts, M{"id": id, "name": u(p.Parts[id])})
	}
	return M{"lang": lang, "langs": p.Target, "frame": min(s.Frame, len(frames)-1), "energy": s.Energy, "prologue": u(p.Prologue), "intro": intro, "themes": themes, "passed": passed, "total": len(p.Names),
		"frames": frames, "cast": cast, "names": names, "parts": parts, "pass": planet.Pass, "ai": c.planetAI(), "paper": planetView(s.Flight),
		"land": c.planetLand(s, lang, ui)}, nil
}

// planetView — начатый лист без верных ответов.
func planetView(f *planet.Flight) any {
	if f == nil {
		return nil
	}
	tasks := f.Tasks()
	full := f.Full()
	out := M{"theme": f.Theme, "part": f.Part, "lang": f.Lang, "i": f.I, "size": len(tasks), "points": f.Points, "full": full, "percent": planet.Percent(f.Points, full),
		"appeal": f.Rejected != nil && !f.Rejected.Asked, "task": nil, "hint": ""}
	t := f.Task()
	if t == nil {
		return out
	}
	m := M{"kind": t.Kind, "prompt": t.Prompt, "line": t.Line, "hidden": t.Hidden, "text": t.Text, "card": t.Card, "thing": t.Thing, "lesson": t.Lesson, "worth": t.Worth()}
	if t.Kind == "choice" {
		m["options"] = t.Options
	}
	if t.Kind == "open" {
		m["labels"], m["minimum"] = t.Labels, t.Minimum
	}
	out["task"], out["hint"] = m, f.Hint(t)
	return out
}

// topicsPassed — сданы все темы: можно идти на пробный экзамен.
func (s *planetState) topicsPassed(lang string) bool {
	for _, th := range planet.A1().Themes {
		if th.ID != planet.Final && !s.row(lang, th.ID).Passed() {
			return false
		}
	}
	return true
}

func planetPlace(c *ctx) (any, error) {
	var b struct {
		Lang  string `json:"lang"`
		Frame *int   `json:"frame"`
		Name  string `json:"name"`
	}
	if err := c.bind(&b); err != nil {
		return nil, err
	}
	return c.planetChange(func(s *planetState) (any, error) {
		if planetStudy[b.Lang] != "" {
			s.Lang = b.Lang
		}
		if b.Frame != nil {
			s.Frame = max(-1, min(*b.Frame, len(planet.A1().Frames)-1))
		}
		if b.Name != "" {
			if !planetNameOK.MatchString(b.Name) { // латиницей: имя узнают и клавиатура, и микрофон
				return nil, herr(422, "invalid name")
			}
			s.Name = strings.ToUpper(b.Name[:1]) + strings.ToLower(b.Name[1:])
		}
		return M{"lang": s.Lang, "frame": s.Frame, "name": s.Name}, nil
	})
}

func planetStart(c *ctx) (any, error) {
	var b struct{ Theme, Part, Lang string }
	if err := c.bind(&b); err != nil {
		return nil, err
	}
	ui := orEmpty(c.uiLang(), "ru")
	if ui == b.Lang { // задания на языке экзамена подсказали бы ответ
		ui = "ru"
	}
	dev := c.opt() != nil && c.isDev()
	final := func(s *planetState) bool { return dev || s.topicsPassed(b.Lang) }
	return c.planetChange(func(s *planetState) (any, error) {
		f := &planet.Flight{Theme: b.Theme, Part: b.Part, Lang: b.Lang, UI: ui}
		if len(f.Tasks()) == 0 {
			return nil, herr(404, "unknown part")
		}
		row := s.row(b.Lang, b.Theme)
		if !slices.Contains(planet.PartsOf(b.Theme), b.Part) {
			return nil, herr(404, "unknown part")
		}
		if b.Theme == planet.Final && !final(s) {
			return nil, herr(409, "pass the topics first")
		}
		if !dev && !row.Open(b.Part) {
			return nil, herr(409, "test is closed")
		}
		f.Seed = row.Flown
		s.Flight, s.Lang = f, b.Lang
		return M{"paper": planetView(f)}, nil
	})
}

func planetStop(c *ctx) (any, error) {
	return c.planetChange(func(s *planetState) (any, error) {
		s.Flight = nil
		return M{"paper": nil}, nil
	})
}

// planetDone добавляет к решению новый вид листа и, если часть пройдена, итог.
func planetDone(s *planetState, v planet.Verdict) M {
	f := s.Flight
	out := M{"verdict": v}
	if r := f.Finish(s.row(f.Lang, f.Theme), time.Now()); r != nil {
		if r.Fuel && s.Energy < planetEnergyCap {
			s.Energy++
		}
		out["result"] = r
		s.Flight = nil
	}
	out["paper"], out["energy"] = planetView(f), s.Energy
	return out
}

func planetAnswer(c *ctx) (any, error) {
	var b struct {
		I     int      `json:"i"`
		Text  string   `json:"text"`
		Heard []string `json:"heard"`
	}
	if err := c.bind(&b); err != nil {
		return nil, err
	}
	if len(b.Heard) > 10 {
		b.Heard = b.Heard[:10]
	}
	for i := range b.Heard {
		b.Heard[i] = cut(b.Heard[i], 400)
	}
	if b.Text = cut(b.Text, 400); strings.TrimSpace(b.Text) == "" && len(b.Heard) == 0 {
		return nil, herr(422, "empty answer")
	}
	return c.planetChange(func(s *planetState) (any, error) {
		t, err := s.at(b.I)
		if err != nil {
			return nil, err
		}
		if t.Kind == "open" {
			return nil, herr(409, "use tell")
		}
		return planetDone(s, s.Flight.Answer(b.Text, b.Heard)), nil
	})
}

// at — текущее задание, если браузер отвечает именно на него: второе нажатие Enter не должно уйти в следующее.
func (s *planetState) at(i int) (*planet.Task, error) {
	if s.Flight == nil || s.Flight.I != i {
		return nil, herr(409, "paper moved on")
	}
	t := s.Flight.Task()
	if t == nil {
		return nil, herr(409, "paper is over")
	}
	return t, nil
}

func planetHint(c *ctx) (any, error) {
	var b struct{ I int }
	if err := c.bind(&b); err != nil {
		return nil, err
	}
	return c.planetChange(func(s *planetState) (any, error) {
		t, err := s.at(b.I)
		if err != nil {
			return nil, err
		}
		if t.Kind != "open" {
			f := s.Flight
			if f.Helped = min(2, max(f.Helped, min(2, f.Tries))+1); t.Kind == "choice" {
				f.Helped = 2
			}
		}
		return M{"paper": planetView(s.Flight)}, nil
	})
}

// planetTell принимает рассказ или письмо: содержание и объём считает код, язык — ИИ-агент пилота, если он подключён.
func planetTell(c *ctx) (any, error) {
	var b struct {
		I    int    `json:"i"`
		Text string `json:"text"`
	}
	if err := c.bind(&b); err != nil {
		return nil, err
	}
	if b.Text = cut(b.Text, planetLong); strings.TrimSpace(b.Text) == "" {
		return nil, herr(422, "empty answer")
	}
	s, err := c.planetLoad()
	if err != nil {
		return nil, err
	}
	t, err := s.at(b.I)
	if err != nil {
		return nil, err
	}
	if t.Kind != "open" {
		return nil, herr(409, "use answer")
	}
	seed, mark := *s.Flight, planet.Judge(t, b.Text)
	reply := c.planetAsk(planet.GradePrompt(t, b.Text, planetStudy[seed.Lang], planetUI[orEmpty(c.uiLang(), "ru")]))
	if n, comment, ok := planet.ReadGrade(reply); ok {
		mark.Language, mark.Comment = n, comment
	}
	return c.planetChange(func(s *planetState) (any, error) {
		if err := s.still(seed); err != nil {
			return nil, err
		}
		return planetDone(s, s.Flight.Told(mark)), nil
	})
}

// still — лист тот же, что был до запроса к ИИ.
func (s *planetState) still(was planet.Flight) error {
	if f := s.Flight; f == nil || f.I != was.I || f.Seed != was.Seed || f.Theme != was.Theme || f.Part != was.Part || f.Lang != was.Lang || f.Tries != was.Tries {
		return herr(409, "paper moved on")
	}
	return nil
}

var planetJSON = regexp.MustCompile(`(?s)\{.*\}`)

// planetAppeal — пилот сказал по-своему: решает ИИ.
func planetAppeal(c *ctx) (any, error) {
	var b struct{ I int }
	if err := c.bind(&b); err != nil {
		return nil, err
	}
	s, err := c.planetLoad()
	if err != nil {
		return nil, err
	}
	t, err := s.at(b.I)
	if err != nil {
		return nil, err
	}
	was := *s.Flight
	if was.Rejected == nil || was.Rejected.Asked {
		return nil, herr(409, "nothing to appeal")
	}
	accept, comment, ok := c.planetRule(planet.AppealPrompt(t, was.Rejected.Said, planetStudy[was.Lang], planetUI[orEmpty(c.uiLang(), "ru")]))
	if !ok {
		return M{"answered": false, "paper": planetView(s.Flight)}, nil // нет связи: можно спросить ещё раз
	}
	return c.planetChange(func(s *planetState) (any, error) {
		if err := s.still(was); err != nil {
			return nil, err
		}
		out := M{"paper": nil}
		if accept {
			out = planetDone(s, s.Flight.Won())
		} else {
			s.Flight.Rejected.Asked = true
			out["paper"] = planetView(s.Flight)
		}
		out["answered"], out["accept"], out["comment"] = true, accept, comment
		return out, nil
	})
}

// planetAgent — агент, которого пилот выбрал для Ориона и которому есть чем ответить.
func (c *ctx) planetAgent() M {
	if c.opt() == nil || c.orionEnsureAgent() != nil {
		return nil
	}
	pref, err := c.orionPref()
	if err != nil {
		return nil
	}
	a, _ := c.row(`SELECT * FROM orion_agents WHERE pilot_id=? AND agent_id=?`, c.pid(), str(pref["active_agent"]))
	if a == nil || !truthy(a["enabled"]) {
		return nil
	}
	if str(a["kind"]) == "opencode" {
		if !c.orionOpencodeAllowed() {
			return nil
		}
	} else if str(a["base_url"]) == "" || str(a["model"]) == "" || c.r.Header.Get("X-Orion-Key") == "" {
		return nil
	}
	return a
}

// planetAI — ответит ли Орион на самом деле: у местного агента ещё должен работать мост.
func (c *ctx) planetAI() bool {
	a := c.planetAgent()
	return a != nil && (str(a["kind"]) != "opencode" || truthy(orionOpencodeStatus()["available"]))
}

// planetAsk спрашивает ИИ один раз, без истории чата; пустая строка — ИИ нет или он не ответил.
func (c *ctx) planetAsk(prompt string) string {
	a := c.planetAgent()
	if a == nil || !orionRateOK("planet:p"+itoa64(c.pid()), 20, time.Minute) {
		return ""
	}
	reply, err := c.orionAskAgent(a, prompt, c.r.Header.Get("X-Orion-Key"), nil, nil)
	if err != nil {
		return ""
	}
	return reply
}
