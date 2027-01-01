package planet

import (
	"math"
	"math/rand/v2"
	"slices"
	"strings"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/speech"
)

// Секторы планеты: пилот отдаёт терраформеру приказы на изучаемом языке, затем докладывает о построенном.
// Приказ складывается из кусочков: «поезжай к…», «посади…», «и вернись». Образец — stamina/planet_phrases.py и planet_capsule.py.

// Thing — вещь планеты: слова на изучаемых языках и обороты с ней на всех семи.
type Thing struct {
	Words [5][]string `json:"words"`
	Name  Seven       `json:"name"`
	Do    Seven       `json:"do"`   // «plant a tree»
	Gap   Five        `json:"gap"`  // «plant a ____»
	Go    Seven       `json:"go"`   // «go to the tree»
	What  Seven       `json:"what"` // «a tree»
	The   Seven       `json:"the"`  // «the tree»
	Near  Seven       `json:"near"` // «is near the tree»
}

type Land struct {
	Things map[string]Thing `json:"things"`
	Sky    []string         `json:"sky"`
	Themes []struct {
		ID     string   `json:"id"`
		Name   Seven    `json:"name"`
		Things []string `json:"things"`
	} `json:"themes"`
	And      Seven          `json:"and"`
	Back     Seven          `json:"back"`
	See      Seven          `json:"see"`
	Green    Seven          `json:"green"`
	Same     [5][][2]string `json:"same"`   // равноправные обороты
	Spoken   [5][]string    `json:"spoken"` // все слова приказов языка
	Lessons  [5][3]string   `json:"lessons"`
	Ground   [][2]int       `json:"ground"` // клетки под вещи
	SkySpots int            `json:"sky_spots"`
	Home     [2]int         `json:"home"`
	Lake     [2]int         `json:"lake"`
}

const (
	Field        = 24 // клеток по стороне площадки
	pond         = "water"
	reports      = 3 // предложений в докладе
	reportPoints = 2
	recall       = 2 // столько раз назвал сам — подсказки больше нет
)

// Контрольная усложняется постепенно; goals — баллов на 1, 2 и 3 звезды.
var (
	plan       = []int{1, 1, 1, 2, 2, 2, 3, 3}
	goals      = []int{10, 16, 19}
	sectorFull = 15 + reports*reportPoints
)

func (l *Land) InSky(t string) bool { return slices.Contains(l.Sky, t) }

// SectorAt — номер сектора по id; -1 — такого нет.
func (l *Land) SectorAt(id string) int {
	for i, t := range l.Themes {
		if t.ID == id {
			return i
		}
	}
	return -1
}

func upper(s string) string { return Show(s) + "." }

// Sentence — приказ ступени level; anchor — вещь, что уже стоит на планете. at — номер языка среди семи.
func (l *Land) Sentence(thing string, at, level int, anchor string) string {
	return l.order(l.Things[thing].Do[at], at, level, anchor)
}

func (l *Land) order(do string, at, level int, anchor string) string {
	switch {
	case level >= 3:
		do = l.Things[anchor].Go[at] + ", " + do + " " + l.And[at] + " " + l.Back[at]
	case level == 2:
		do = l.Things[anchor].Go[at] + " " + l.And[at] + " " + do
	}
	return upper(do)
}

// Item — предложение доклада: see — что видно, near — что рядом с чем, green — какой стала планета.
type Item struct {
	Kind   string   `json:"kind"`
	Things []string `json:"things"`
}

func (l *Land) report(it Item, at int) string {
	switch it.Kind {
	case "see":
		what := make([]string, len(it.Things))
		for i, t := range it.Things {
			what[i] = l.Things[t].What[at]
		}
		n := len(what) - 1
		return l.See[at] + " " + strings.Join(what[:n], ", ") + " " + l.And[at] + " " + what[n] + "."
	case "near":
		return upper(l.Things[it.Things[0]].The[at] + " " + l.Things[it.Things[1]].Near[at])
	}
	return l.Green[at]
}

func (l *Land) norm(text string, at int) string {
	out := " " + strings.Join(PlainWords(text), " ") + " "
	for _, p := range l.Same[at] { // замены — только целыми словами
		out = strings.ReplaceAll(out, " "+p[0], " "+p[1])
	}
	return strings.ReplaceAll(out, " ", "")
}

// same: артикли и окончания важны, регистр и знаки — нет.
func (l *Land) same(want, typed string, at int) bool {
	got := l.norm(typed, at)
	return got != "" && (got == l.norm(want, at) || got == l.norm(umlaut.Replace(want), at))
}

func letters(text string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' {
			return r
		}
		return -1
	}, strings.Join(PlainWords(text), ""))
}

func (l *Land) matches(thing string, at int, typed string) bool {
	got := letters(typed)
	return got != "" && slices.ContainsFunc(l.Things[thing].Words[at], func(a string) bool { return got == letters(a) || got == letters(umlaut.Replace(a)) })
}

// named — прозвучало ли слово: точно, с окончанием («Bären») или чуть искажённо, если это не другое слово приказов.
func (l *Land) named(word, said string, at int) bool {
	want := strings.Join(PlainWords(word), "")
	return slices.ContainsFunc(PlainWords(said), func(w string) bool {
		return want == w || len(want) >= 3 && strings.HasPrefix(w, want) && len(w) <= len(want)+2 ||
			len(want) > 3 && !slices.Contains(l.Spoken[at], w) && ratio(want, w) >= .75
	})
}

// withoutName — приказ без обращения. Распознаватель слышит имя неточно, поэтому хватает сходства.
func withoutName(text, name string) string {
	first, rest, _ := strings.Cut(strings.ReplaceAll(strings.TrimSpace(text), ",", " "), " ")
	a, b := strings.Join(PlainWords(first), ""), strings.Join(PlainWords(name), "")
	if rest != "" && a != "" && (a == b || ratio(a, b) >= .6) {
		return strings.TrimSpace(rest)
	}
	return text
}

// Job — выполненный приказ: что построено, где и куда машина встала. По списку браузер рисует поле и каналы.
type Job struct {
	Thing string `json:"thing"`
	Level int    `json:"level"`
	Place int    `json:"place"`
	From  [2]int `json:"from"`
	Stop  [2]int `json:"stop"`
	Back  bool   `json:"back"` // вернулась домой
}

// Sector — контрольная сектора: восемь приказов и доклад из трёх предложений.
type Sector struct {
	ID       string    `json:"id"`
	Lang     string    `json:"lang"`
	UI       string    `json:"ui"`
	Queue    []string  `json:"queue"`
	Jobs     []Job     `json:"jobs"`
	Report   []Item    `json:"report"`
	Recalled []string  `json:"recalled"` // вещи, чьё слово пилот уже помнит
	Told     int       `json:"told"`
	Points   int       `json:"points"`
	Misses   int       `json:"misses"`
	Tries    int       `json:"tries"`
	Raised   int       `json:"raised"`
	Helped   int       `json:"helped"`
	Weak     []int     `json:"weak"`
	Rejected *Rejected `json:"rejected,omitempty"`
}

// NewSector набирает восемь слов темы. Гости — потускневшие слова прежних секторов; они занимают места тех, что названы
// чаще всех: новую тему сначала проходят целиком.
func NewSector(id, lang, ui string, seed int, guests, recalled []string, said func(thing string) int) *Sector {
	l := &A1().Land
	n := l.SectorAt(id)
	if n < 0 || !slices.Contains(A1().Target, lang) {
		return nil
	}
	own := sample(rand.New(rand.NewPCG(uint64(n+1), uint64(seed)*5+uint64(A1().targetAt(lang)))), l.Themes[n].Things, 99)
	spare := slices.DeleteFunc(slices.Clone(own), func(t string) bool { return said(t) < recall })
	slices.SortStableFunc(spare, func(a, b string) int { return said(b) - said(a) })
	for i, g := range guests {
		if i < len(spare) && !slices.Contains(own, g) {
			own[slices.Index(own, spare[i])] = g
		}
	}
	return &Sector{ID: id, Lang: lang, UI: ui, Queue: own, Recalled: recalled}
}

func (s *Sector) land() *Land { return &A1().Land }
func (s *Sector) at() int     { return A1().targetAt(s.Lang) }

// Thing — вещь текущего приказа; пусто — идёт доклад.
func (s *Sector) Thing() string {
	if len(s.Queue) == 0 {
		return ""
	}
	return s.Queue[0]
}

func (s *Sector) Built() bool { return len(s.Queue) == 0 }
func (s *Sector) Over() bool  { return s.Built() && s.Told >= reports }

// Step — сколько заданий принято; Size — сколько всего.
func (s *Sector) Step() int { return len(s.Jobs) + s.Told }
func (s *Sector) Size() int { return len(s.Jobs) + len(s.Queue) + reports }

func (s *Sector) Plan() int  { return plan[min(len(s.Jobs), len(plan)-1)] }
func (s *Sector) Level() int { return max(s.Raised, s.Plan()) }

// Raise меняет ступень приказа: труднее плана можно, за это больше баллов; легче — нет.
func (s *Sector) Raise(step int) {
	if !s.Built() {
		s.Raised = max(s.Plan(), min(3, s.Level()+step))
	}
}

// Later откладывает приказ в конец очереди.
func (s *Sector) Later() {
	if len(s.Queue) > 1 {
		s.Queue = append(s.Queue[1:len(s.Queue):len(s.Queue)], s.Queue[0])
		s.Tries, s.Helped, s.Raised, s.Rejected = 0, 0, 0, nil
	}
}

func (s *Sector) Help() {
	if !s.Over() {
		s.Helped = min(2, s.Helped+1)
	}
}

// Anchor — к чему ехать: последняя вещь на земле; пока ничего нет — к озеру.
func (s *Sector) Anchor() string {
	for i := len(s.Jobs) - 1; i >= 0; i-- {
		if t := s.Jobs[i].Thing; !s.land().InSky(t) {
			return t
		}
	}
	if s.Thing() != pond {
		return pond
	}
	return "stone"
}

func (s *Sector) pos() [2]int {
	if len(s.Jobs) == 0 {
		return s.land().Home
	}
	if j := s.Jobs[len(s.Jobs)-1]; !j.Back {
		return j.Stop
	}
	return s.land().Home
}

// where — клетка вещи, названной в приказе; её ещё нет — озеро.
func (s *Sector) where(thing string) [2]int {
	for _, j := range s.Jobs {
		if j.Thing == thing && !s.land().InSky(thing) {
			return s.land().Ground[j.Place]
		}
	}
	return s.land().Lake
}

func dist(a, b [2]int) float64 { return math.Hypot(float64(a[0]-b[0]), float64(a[1]-b[1])) }

// Slot — свободное место: у вещи из приказа, а без неё машина выбирает то, до которого есть куда ехать.
func (s *Sector) Slot(thing string, level int, anchor string) int {
	l, sky := s.land(), s.land().InSky(thing)
	taken := map[int]bool{}
	for _, j := range s.Jobs {
		if l.InSky(j.Thing) == sky {
			taken[j.Place] = true
		}
	}
	best, top := 0, math.Inf(1)
	for i := range l.Ground {
		if sky && !taken[i] {
			return i
		}
		d := math.Abs(dist(l.Ground[i], s.pos()) - 9)
		if level > 1 {
			d = dist(l.Ground[i], s.where(anchor))
		}
		if !taken[i] && d < top {
			best, top = i, d
		}
	}
	return best
}

func (s *Sector) order(thing string, level int, anchor string) {
	l := s.land()
	j := Job{Thing: thing, Level: level, Place: s.Slot(thing, level, anchor), From: s.pos()}
	j.Stop = j.From
	if sky := l.InSky(thing); !sky || level > 1 {
		goal := s.where(anchor) // небо — с места, названного в приказе
		if !sky {
			goal = l.Ground[j.Place]
		}
		j.Stop = [2]int{min(Field-2, goal[0]+2), max(1, goal[1]-1)} // встаёт рядом, чтобы не закрыть постройку
	}
	j.Back = level >= 3 && j.Stop != l.Home
	s.Jobs = append(s.Jobs, j)
}

// onScreen — где вещь видна: «рядом» в докладе значит рядом на экране.
func (s *Sector) onScreen(place int) (x, y float64) {
	const hh, hw = 7.0, 7.0 * 3.1
	c := s.land().Ground[place]
	return float64(c[0]-c[1]) * hw, float64(c[0]+c[1]+1) * hh
}

func (s *Sector) makeReport() {
	done, ground := []string{}, []Job{}
	for _, j := range s.Jobs {
		if done = append(done, j.Thing); !s.land().InSky(j.Thing) {
			ground = append(ground, j)
		}
	}
	if len(ground) < 5 { // в небе рядом ничего не стоит
		s.Report = []Item{{"see", done[:3]}, {"see", done[3:6]}, {"green", []string{}}}
		return
	}
	pair, top := []string{}, math.Inf(1)
	for i, a := range ground {
		for _, b := range ground[:i] {
			ax, ay := s.onScreen(a.Place)
			bx, by := s.onScreen(b.Place)
			if d := math.Hypot(ax-bx, ay-by); d < top {
				pair, top = []string{a.Thing, b.Thing}, d
			}
		}
	}
	rest := []string{}
	for _, j := range ground {
		if !slices.Contains(pair, j.Thing) && len(rest) < 3 {
			rest = append(rest, j.Thing)
		}
	}
	s.Report = []Item{{"see", rest}, {"near", pair}, {"green", []string{}}}
}

func (s *Sector) item() Item { return s.Report[min(s.Told, reports-1)] }

// Phrase — верный ответ на текущее задание.
func (s *Sector) Phrase(level int) string {
	if s.Built() {
		return s.land().report(s.item(), s.at())
	}
	return s.land().Sentence(s.Thing(), s.at(), level, s.Anchor())
}

// Call — приказ по имени: «Max, plant a tree.»
func Call(name, order string) string {
	for i, r := range order {
		if i == 0 {
			return name + ", " + strings.ToLower(string(r)) + order[len(string(r)):]
		}
	}
	return name
}

// Task — задание на языке интерфейса.
func (s *Sector) Task(name string) string {
	ui := A1().uiAt(s.UI)
	if s.Built() {
		return s.land().report(s.item(), ui)
	}
	return Call(name, s.land().Sentence(s.Thing(), ui, s.Level(), s.Anchor()))
}

// Hint — перевод строит пилот. По просьбе или после ошибок — образец с пропуском, потом целиком.
func (s *Sector) Hint() string {
	shown := max(s.Helped, min(2, s.Tries))
	if shown == 0 || s.Over() {
		return ""
	}
	full := s.Phrase(s.Level())
	if s.Built() {
		if shown >= 2 {
			return full
		}
		return strings.Join(strings.Fields(full)[:2], " ") + " …"
	}
	// в образце незнакомого слова пропуск ничего не подскажет
	if shown >= 2 || !slices.Contains(s.Recalled, s.Thing()) {
		return full
	}
	return s.land().order(s.land().Things[s.Thing()].Gap[s.at()], s.at(), s.Level(), s.Anchor())
}

// judgeTyped — ступень принятого приказа (у доклада — его баллы); 0 — ошибка, -1 — слово верное, но это ещё не приказ.
func (s *Sector) judgeTyped(text, name string) int {
	l, at := s.land(), s.at()
	if s.Built() {
		if l.same(s.Phrase(0), text, at) {
			return reportPoints
		}
		return 0
	}
	text = withoutName(text, name)
	for n := 3; n >= s.Level(); n-- {
		if l.same(s.Phrase(n), text, at) {
			return n
		}
	}
	if l.matches(s.Thing(), at, text) {
		return -1
	}
	return 0
}

// judgeHeard: распознаватель глотает артикли, поэтому хватает 80 % слов и опорных слов приказа.
func (s *Sector) judgeHeard(alternatives []string, name string) (level, quality int) {
	l, at := s.land(), s.at()
	word := func(t string) string { return l.Things[t].Words[at][0] }
	nouns, levels := []string{}, []int{reportPoints}
	if s.Built() {
		for _, t := range s.item().Things {
			nouns = append(nouns, word(t))
		}
	} else {
		nouns, levels = []string{word(s.Thing())}, []int{}
		for n := s.Level(); n <= 3; n++ {
			levels = append(levels, n)
		}
	}
	target := ""
	if len(nouns) > 0 {
		target = nouns[0]
	}
	for _, n := range levels {
		full, must := s.Phrase(n), slices.Clone(nouns)
		if !s.Built() && n >= 2 {
			must = append(must, word(s.Anchor()))
		}
		if !s.Built() && n >= 3 {
			f := strings.Fields(full)
			must = append(must, f[len(f)-1])
		}
		for _, alt := range alternatives {
			if !s.Built() {
				alt = withoutName(alt, name)
			}
			if slices.ContainsFunc(must, func(w string) bool { return !l.named(w, alt, at) }) {
				continue
			}
			score := 100
			if !l.same(full, alt, at) {
				score = speech.ScoreHeard(full, alt, target)
			}
			// короткая фраза не должна сойти за длинную, и наоборот
			d := len(PlainWords(alt)) - len(PlainWords(full))
			if max(d, -d) <= 1+n/3 && score >= HeardOK {
				if level != n {
					quality = 0
				}
				level, quality = n, max(score, quality)
			}
		}
	}
	return level, quality
}

// SectorVerdict — что сказать пилоту о приказе или предложении доклада.
type SectorVerdict struct {
	Verdict
	Level  int    `json:"level"`  // ступень принятого приказа
	Word   bool   `json:"word"`   // слово верное, но нужен приказ целиком
	Lesson string `json:"lesson"` // урок, который советует Орион
	Clean  string `json:"-"`      // вещь, названная без ошибок и подсказок
}

func (s *Sector) lesson(level int) string { return s.land().Lessons[s.at()][max(1, level)-1] }

// Answer судит набранный или сказанный приказ.
func (s *Sector) Answer(typed string, heard []string, name string) SectorVerdict {
	if s.Over() {
		return SectorVerdict{}
	}
	v := SectorVerdict{}
	v.Said = strings.TrimSpace(typed)
	level := 0
	if len(heard) > 0 {
		v.Said = heard[0]
		level, v.Quality = s.judgeHeard(heard, name)
	} else if level = s.judgeTyped(typed, name); level < 0 {
		v.Word = true
		return v
	}
	if level > 0 {
		return s.accept(level, v)
	}
	if len(heard) == 0 {
		v.Wrong = wrongWord(s.Phrase(s.Level()), withoutName(typed, name))
	}
	s.Rejected = &Rejected{Said: v.Said, Tries: s.Tries}
	s.Misses++
	s.Tries++
	weak := s.Level()
	if s.Built() {
		weak = 0
	}
	s.Weak = append(s.Weak, weak)
	if s.Tries == 2 { // вторая ошибка подряд
		v.Lesson = s.lesson(weak)
	}
	return v
}

func (s *Sector) accept(level int, v SectorVerdict) SectorVerdict {
	shown := s.Helped
	if s.Hint() == s.Phrase(s.Level()) { // верный ответ уже на экране
		shown = 2
	}
	v.OK, v.Level, v.Phrase = true, level, s.Phrase(level)
	v.Got = max(0, level-max(shown, min(2, s.Tries)))
	s.Points += v.Got
	if s.Built() {
		s.Told++
	} else {
		thing, anchor := s.Thing(), s.Anchor()
		if s.Tries == 0 && s.Helped == 0 {
			v.Clean = thing
		}
		s.Queue = s.Queue[1:]
		s.order(thing, level, anchor)
		if s.Built() {
			s.makeReport()
		}
	}
	s.Tries, s.Helped, s.Raised, s.Rejected = 0, 0, 0, nil
	return v
}

// Won — Орион принял свободную фразу: ошибки не было.
func (s *Sector) Won() SectorVerdict {
	r := s.Rejected
	if r == nil || s.Over() {
		return SectorVerdict{}
	}
	s.Misses, s.Tries = max(0, s.Misses-1), r.Tries
	if n := len(s.Weak); n > 0 {
		s.Weak = s.Weak[:n-1]
	}
	level := s.Level()
	if s.Built() {
		level = reportPoints
	}
	v := SectorVerdict{}
	v.Said = r.Said
	v = s.accept(level, v)
	v.Phrase = r.Said
	return v
}

// Percent — доля баллов безошибочной контрольной; приказы труднее плана могут дать и больше ста.
func (s *Sector) Percent() int { return min(100, Percent(s.Points, sectorFull)) }

func (s *Sector) Stars() (n int) {
	for _, g := range goals {
		if s.Over() && s.Points >= g {
			n++
		}
	}
	return n
}

// Repeat — урок, который стоит повторить: ступень, где ошибок было больше всего.
func (s *Sector) Repeat() string {
	count := [4]int{}
	for _, n := range s.Weak {
		count[n]++
	}
	best := 0
	for n := 1; n <= 3; n++ {
		if count[n] > 0 && (best == 0 || count[n] > count[best]) {
			best = n
		}
	}
	if best == 0 {
		return ""
	}
	return s.lesson(best)
}

// AppealPrompt — то же решение ИИ, что и на экзамене, для приказа или доклада.
func (s *Sector) AppealPrompt(said, study, ui, name string) string {
	return AppealPrompt(&Task{Prompt: s.Task(name), Answers: []string{s.Phrase(s.Level())}}, said, study, ui)
}
