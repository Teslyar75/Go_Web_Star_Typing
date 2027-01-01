package api

import (
	"encoding/json"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/planet"
)

// Секторы планеты: вылет стоит энергию, а её даёт только учёба.

func init() {
	on("POST", "/api/planet/sector", planetSectorStart)
	on("POST", "/api/planet/sector/answer", planetSectorAnswer)
	on("POST", "/api/planet/sector/do", planetSectorDo)
	on("POST", "/api/planet/sector/appeal", planetSectorAppeal)
}

const (
	planetXPRun   = 50 // баллов учёбы за единицу энергии
	planetRunsDay = 3  // столько энергии можно набрать за день
)

var planetNameOK = regexp.MustCompile(`^[A-Za-z]{2,12}$`)

// planetValley — лучший результат сектора на одном языке.
type planetValley struct {
	Stars  int  `json:"stars"`
	Points int  `json:"points"`
	Paid   bool `json:"paid"` // вылет оплачен: до первой звезды повтор бесплатный
}

func (s *planetState) valley(lang, id string) *planetValley {
	v := s.Sectors[lang+":"+id]
	if v == nil {
		v = &planetValley{}
		s.Sectors[lang+":"+id] = v
	}
	return v
}

func (c *ctx) planetXP() (int, error) {
	if c.opt() == nil {
		return 0, nil
	}
	return c.count(`SELECT COALESCE(xp,0) FROM pilots WHERE id=?`, c.pid())
}

// settle меняет баллы учёбы на энергию: 50 баллов — одна, не больше трёх за день и пяти в запасе. За перерыв не отнимается.
// На сайте баллы не разложены по дням, поэтому считаем прирост общей суммы с прошлого раза.
func (s *planetState) settle(xp int, now time.Time) {
	if s.XPSeen == nil || *s.XPSeen > xp {
		s.XPSeen = &xp
	}
	if today := now.Format("2006-01-02"); s.Day != today {
		s.Day, s.Counted = today, 0
	}
	got := min(planetRunsDay-s.Counted, (xp-*s.XPSeen)/planetXPRun)
	if got > 0 {
		seen := *s.XPSeen + got*planetXPRun
		s.XPSeen = &seen
		s.Counted += got
		s.Energy = max(s.Energy, min(planetEnergyCap, s.Energy+got))
	}
	if s.Counted >= planetRunsDay { // сверх дневной нормы назавтра не копится
		s.XPSeen = &xp
	}
}

// toNext — сколько баллов до следующей единицы; 0 — на сегодня всё.
func (s *planetState) toNext(xp int) int {
	if s.Counted >= planetRunsDay || s.XPSeen == nil {
		return 0
	}
	return planetXPRun - (xp - *s.XPSeen)
}

// planetKnown — вещи, чьё слово пилот уже знает: отметил в отсеке языка.
func (c *ctx) planetKnown(lang string) map[string]bool {
	known := map[string]bool{}
	if lang == "en" {
		known, _ = c.epKnownSlugs()
	} else if slugs, err := c.knownSlugs(lang); err == nil {
		for s := range slugs { // «baum-noun»: слово и часть речи
			if i := strings.LastIndex(s, "-"); i > 0 {
				s = s[:i]
			}
			known[strings.ToLower(s)] = true
		}
	}
	out, at := map[string]bool{}, slices.Index(planet.A1().Target, lang)
	for t, th := range planet.A1().Land.Things {
		for _, w := range th.Words[at] {
			w = strings.ToLower(w)
			if known[w] || known[strings.ReplaceAll(w, "ß", "ss")] {
				out[t] = true
			}
		}
	}
	return out
}

var planetWorlds = []struct {
	id    string
	marks []string
}{
	{"desert", []string{"дюн", "dune", "пустын", "desert", "марс", "mars", "sahara", "сахар"}},
	{"towers", []string{"поттер", "potter", "магия", "магии", "магическ", "magic", "волшеб", "wizard", "замок", "castle", "hogwarts"}},
	{"ocean", []string{"океан", "ocean", "море", "моря", "морск", "sea", "остров", "island", "под водой", "nautilus", "наутилус"}},
	{"jungle", []string{"джунгл", "jungle", "лес", "forest", "маугли", "mowgli", "тарзан", "tarzan"}},
}

var planetNotWord = regexp.MustCompile(`[^\p{L}\p{N}]+`)

// planetWorld — облик мира по последней книге с узнаваемой темой; иначе пустыня.
func planetWorld(titles []string) (world, book string) {
	for _, title := range titles {
		starts := " " + planetNotWord.ReplaceAllString(strings.ToLower(title), " ")
		for _, w := range planetWorlds {
			for _, m := range w.marks { // начало слова: «лес», но не «полесье»
				if strings.Contains(starts, " "+m) {
					return w.id, title
				}
			}
		}
	}
	return "desert", ""
}

// planetScene — что видно на поле: мир прочитанных книг, туман после перерыва, сущность и машина из ангара.
func (c *ctx) planetScene(s *planetState) (M, *labGraph) {
	out := M{"world": "desert", "book": "", "mist": 0.0, "robot": "a1", "entity": M{"vitality": .08, "growth": 0.0}, "counts": M{}}
	if c.opt() == nil {
		return out, nil
	}
	titles, _ := c.strs(`SELECT t.title FROM pilot_texts p JOIN texts t ON t.id=p.text_id WHERE p.pilot_id=? ORDER BY p.rowid DESC LIMIT 50`, c.pid())
	out["world"], out["book"] = planetWorld(titles)
	if row, _ := c.row(`SELECT cefr FROM terraformer_state WHERE pilot_id=?`, c.pid()); str(row["cefr"]) != "" {
		out["robot"] = str(row["cefr"])
	}
	g, err := c.labCollectForPilot("full")
	if err != nil {
		return out, nil
	}
	others, _ := c.count(`SELECT COUNT(*) FROM language_word_progress WHERE pilot_id=? AND known=1`, c.pid())
	entity := labEntityState(g.ActiveDays, len(g.Nodes)+others, float64(time.Now().Unix()))
	chapters := 0 // законченная глава истории — золотая нить у сущности
	for _, r := range s.Exam {
		if r.Passed() {
			chapters++
		}
	}
	entity["chapters"] = chapters
	counts := g.counts()
	counts["en"] = integer(counts["en"]) + others
	if quiet := integer(entity["quiet_days"]); quiet > 2 {
		out["mist"] = min(.7, .15+.04*float64(quiet-2))
	}
	out["entity"], out["counts"] = entity, counts
	return out, g
}

func (c *ctx) planetLand(s *planetState, lang, ui string) M {
	p := planet.A1()
	scene, _ := c.planetScene(s)
	free := c.opt() != nil && c.isDev()
	known, total, sectors := c.planetKnown(lang), 0, []M{}
	at := slices.Index(p.Target, lang)
	for i, th := range p.Land.Themes {
		v := s.valley(lang, th.ID)
		total += v.Points
		words := []M{}
		for _, t := range th.Things {
			said := s.Named[lang+":"+t]
			words = append(words, M{"thing": t, "word": p.Land.Things[t].Words[at][0], "name": p.At(p.Land.Things[t].Name, ui), "known": known[t] || said >= 2, "said": said})
		}
		open := free || i == 0 || s.valley(lang, p.Land.Themes[i-1].ID).Stars > 0
		sectors = append(sectors, M{"id": th.ID, "name": p.At(th.Name, ui), "stars": v.Stars, "points": v.Points, "open": open, "paid": v.Paid || free, "words": words})
	}
	xp, _ := c.planetXP()
	return M{"name": s.Name, "sectors": sectors, "score": total, "to_next": s.toNext(xp), "scene": scene, "sky": p.Land.Sky, "ground": p.Land.Ground, "home": p.Land.Home, "lake": p.Land.Lake,
		"sector": planetSectorView(s)}
}

// planetSectorView — начатая контрольная без верного ответа.
func planetSectorView(s *planetState) any {
	x := s.Sector
	if x == nil {
		return nil
	}
	l := &planet.A1().Land
	out := M{"id": x.ID, "lang": x.Lang, "n": x.Step(), "size": x.Size(), "points": x.Points, "percent": x.Percent(), "built": x.Built(), "told": x.Told, "reports": 3, "over": x.Over(),
		"level": x.Level(), "plan": x.Plan(), "jobs": x.Jobs, "task": "", "hint": "", "target": nil, "appeal": x.Rejected != nil && !x.Rejected.Asked}
	if x.Jobs == nil {
		out["jobs"] = []planet.Job{}
	}
	if !x.Over() {
		out["task"], out["hint"] = x.Task(s.Name), x.Hint()
	}
	if t := x.Thing(); t != "" { // здесь появится вещь, если приказ верный
		out["target"] = M{"place": x.Slot(t, x.Level(), x.Anchor()), "sky": l.InSky(t)}
		if h := x.Hint(); h != "" {
			out["hint"] = planet.Call(s.Name, h)
		}
	}
	return out
}

func planetSectorStart(c *ctx) (any, error) {
	var b struct{ ID, Lang string }
	if err := c.bind(&b); err != nil {
		return nil, err
	}
	if _, err := c.me(); err != nil {
		return nil, err
	}
	l := &planet.A1().Land
	n := l.SectorAt(b.ID)
	if n < 0 || planetStudy[b.Lang] == "" {
		return nil, herr(404, "unknown sector")
	}
	ui := orEmpty(c.uiLang(), "ru")
	if ui == b.Lang {
		ui = "ru"
	}
	known, dev, guests := c.planetKnown(b.Lang), c.isDev(), []string{}
	if b.Lang == "en" { // потускневшие в Лаборатории слова прежних секторов; яркость есть только у английских
		if g, err := c.labCollectForPilot("full"); err == nil {
			guests = planetFaded(g, n, known)
		}
	}
	return c.planetChange(func(s *planetState) (any, error) {
		if !dev && n > 0 && s.valley(b.Lang, l.Themes[n-1].ID).Stars == 0 {
			return nil, herr(409, "sector is closed")
		}
		if !dev && !s.valley(b.Lang, b.ID).Paid && s.Energy <= 0 {
			return nil, herr(402, "no energy")
		}
		said := func(t string) int { return s.Named[b.Lang+":"+t] }
		recalled := []string{}
		for t := range l.Things {
			if known[t] || said(t) >= 2 {
				recalled = append(recalled, t)
			}
		}
		slices.Sort(recalled)
		s.Sector, s.Lang = planet.NewSector(b.ID, b.Lang, ui, s.Sorties, guests, recalled, said), b.Lang
		return M{"sector": planetSectorView(s)}, nil
	})
}

// planetFaded — две самые тусклые вещи прежних секторов.
func planetFaded(g *labGraph, sector int, known map[string]bool) []string {
	fresh, now := map[string]float64{}, float64(time.Now().Unix())
	for _, n := range g.Nodes {
		if n.Kind == "word" {
			fresh[strings.ToLower(n.Label)] = labFreshness(n.Last, n.Strength, now)
		}
	}
	type dim struct {
		thing string
		light float64
	}
	dims := []dim{}
	for _, th := range planet.A1().Land.Themes[:sector] {
		for _, t := range th.Things {
			if f, ok := fresh[planet.A1().Land.Things[t].Words[0][0]]; ok && known[t] && f < .6 {
				dims = append(dims, dim{t, f})
			}
		}
	}
	slices.SortStableFunc(dims, func(a, b dim) int { return int(math.Copysign(1, a.light-b.light)) })
	out := []string{}
	for _, d := range dims[:min(2, len(dims))] {
		out = append(out, d.thing)
	}
	return out
}

func (s *planetState) sectorAt(n int) (*planet.Sector, error) {
	if s.Sector == nil || s.Sector.Step() != n || s.Sector.Over() {
		return nil, herr(409, "sector moved on")
	}
	return s.Sector, nil
}

// planetSectorDone записывает приказ: энергия, выученное слово, а в конце — звёзды сектора.
func planetSectorDone(s *planetState, v planet.SectorVerdict, dev bool) M {
	x, l := s.Sector, &planet.A1().Land
	val := s.valley(x.Lang, x.ID)
	if v.OK && !val.Paid && !dev { // энергия уходит с первым выполненным приказом
		val.Paid = true
		s.Energy = max(0, s.Energy-1)
	}
	if v.Clean != "" {
		s.Named[x.Lang+":"+v.Clean]++
	}
	out := M{"verdict": v}
	if x.Over() {
		stars := x.Stars()
		val.Stars, val.Points = max(val.Stars, stars), max(val.Points, x.Points)
		if stars > 0 {
			s.Sorties++
			val.Paid = false
		}
		next := ""
		if n := l.SectorAt(x.ID) + 1; stars > 0 && n < len(l.Themes) {
			next = l.Themes[n].ID
		}
		out["result"] = M{"percent": x.Percent(), "stars": stars, "points": x.Points, "lesson": x.Repeat(), "next": next}
	}
	out["sector"], out["energy"] = planetSectorView(s), s.Energy
	if x.Over() {
		s.Sector = nil
	}
	return out
}

func planetSectorAnswer(c *ctx) (any, error) {
	var b struct {
		N     int      `json:"n"`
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
	dev := c.opt() != nil && c.isDev()
	return c.planetChange(func(s *planetState) (any, error) {
		x, err := s.sectorAt(b.N)
		if err != nil {
			return nil, err
		}
		return planetSectorDone(s, x.Answer(b.Text, b.Heard, s.Name), dev), nil
	})
}

// planetSectorDo — подсказка, ступень приказа, другой приказ или конец вылета.
func planetSectorDo(c *ctx) (any, error) {
	var b struct {
		N  int    `json:"n"`
		Do string `json:"do"`
	}
	if err := c.bind(&b); err != nil {
		return nil, err
	}
	return c.planetChange(func(s *planetState) (any, error) {
		if b.Do == "stop" {
			s.Sector = nil
			return M{"sector": nil}, nil
		}
		x, err := s.sectorAt(b.N)
		if err != nil {
			return nil, err
		}
		switch b.Do {
		case "hint":
			x.Help()
		case "harder":
			x.Raise(1)
		case "easier":
			x.Raise(-1)
		case "later":
			x.Later()
		default:
			return nil, herr(422, "invalid do")
		}
		return M{"sector": planetSectorView(s)}, nil
	})
}

func planetSectorAppeal(c *ctx) (any, error) {
	var b struct{ N int }
	if err := c.bind(&b); err != nil {
		return nil, err
	}
	s, err := c.planetLoad()
	if err != nil {
		return nil, err
	}
	x, err := s.sectorAt(b.N)
	if err != nil {
		return nil, err
	}
	if x.Rejected == nil || x.Rejected.Asked {
		return nil, herr(409, "nothing to appeal")
	}
	said, tries, dev := x.Rejected.Said, x.Tries, c.isDev()
	accept, comment, ok := c.planetRule(x.AppealPrompt(said, planetStudy[x.Lang], planetUI[orEmpty(c.uiLang(), "ru")], s.Name))
	if !ok {
		return M{"answered": false, "sector": planetSectorView(s)}, nil
	}
	return c.planetChange(func(s *planetState) (any, error) {
		x, err := s.sectorAt(b.N)
		if err != nil {
			return nil, err
		}
		if x.Rejected == nil || x.Rejected.Said != said || x.Tries != tries {
			return nil, herr(409, "sector moved on")
		}
		out := M{}
		if accept {
			out = planetSectorDone(s, x.Won(), dev)
		} else {
			x.Rejected.Asked = true
			out["sector"] = planetSectorView(s)
		}
		out["answered"], out["accept"], out["comment"] = true, accept, comment
		return out, nil
	})
}

// planetRule — решение ИИ о свободной фразе; ok=false — он не ответил.
func (c *ctx) planetRule(prompt string) (accept bool, comment string, ok bool) {
	var d struct {
		Accept  *bool  `json:"accept"`
		Comment string `json:"comment"`
	}
	if json.Unmarshal([]byte(planetJSON.FindString(c.planetAsk(prompt))), &d) != nil || d.Accept == nil {
		return false, "", false
	}
	return *d.Accept, cut(d.Comment, 300), true
}
