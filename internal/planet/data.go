package planet

import (
	"compress/gzip"
	"embed"
	"encoding/json"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"

	"io/fs"
)

//go:embed a1.json.gz
var files embed.FS

// Seven — текст на языках интерфейса, Five — на изучаемых.
type (
	Seven [7]string
	Five  [5]string
)

// Point — пункт рассказа или письма и то, что должно прозвучать.
type Point struct {
	Label Seven `json:"label"`
	Want  Five  `json:"want"`
}

// Source — задание в материале, сразу на всех языках.
type Source struct {
	Kind    string      `json:"kind"`
	Thing   string      `json:"thing"`
	Lesson  int         `json:"lesson"`
	Prompt  Seven       `json:"prompt"`
	Field   Five        `json:"field"`
	Answers [5][]string `json:"answers"`
	Line    Five        `json:"line"`
	Card    string      `json:"card"`
	Points  []Point     `json:"points"`
	Minimum [5]int      `json:"minimum"`
}

type Dialogue struct {
	Thing    string   `json:"thing"`
	Line     Five     `json:"line"`
	Question Seven    `json:"question"`
	Options  [3]Seven `json:"options"`
}

type Claim struct {
	True  bool   `json:"true"`
	Thing string `json:"thing"`
	Claim Five   `json:"claim"`
}

type Theme struct {
	ID      string           `json:"id"`
	Name    Seven            `json:"name"`
	Heading Seven            `json:"heading"`
	Story   map[string]Texts `json:"story"`
	Cards   map[string]struct {
		Text Seven    `json:"text"`
		Form []string `json:"form"`
	} `json:"cards"`
	Speakers  map[string]string `json:"speakers"`
	Words     []Source          `json:"words"`
	Rule      []Source          `json:"rule"`
	Listen    []Dialogue        `json:"listen"`
	Interview [2][]Source       `json:"interview"`
	Read      [2]struct {
		Text   Five      `json:"text"`
		Claims [][]Claim `json:"claims"` // из каждой группы в лист идёт одно утверждение
	} `json:"read"`
	Asks   [2][]Source `json:"asks"`
	Scenes [2][]Source `json:"scenes"`
	Tell   [2][]Source `json:"tell"`
	Letter [2][]Source `json:"letter"`
}

// Texts — семь языков интерфейса или пять изучаемых.
type Texts []string

type Pack struct {
	UI       []string   `json:"ui"`
	Target   []string   `json:"target"`
	Prologue Seven      `json:"prologue"`
	Intro    []struct { // вступление: рисунок — кадр комикса, стадия планеты или пейзаж
		Art  string `json:"art"`
		N    int    `json:"n"`
		Text Seven  `json:"text"`
	} `json:"intro"`
	Prompts map[string]Seven `json:"prompts"`
	Parts   map[string]Seven `json:"parts"`
	Names   map[string]Seven `json:"names"`
	Cast    map[string]struct {
		Name  Seven `json:"name"`
		About Seven `json:"about"`
	} `json:"cast"`
	Frames []struct {
		Theme string `json:"theme"`
		Text  Seven  `json:"text"`
		Page  int    `json:"page"`
		Box   [4]int `json:"box"`
	} `json:"frames"`
	Themes []Theme `json:"themes"`
	Land   Land    `json:"sectors"`
	Final  struct {
		Story   map[string]Texts `json:"story"`
		Heading Seven            `json:"heading"`
	} `json:"final"`
}

// A1 — материал уровня. Только для чтения.
var A1 = sync.OnceValue(func() *Pack {
	p := &Pack{}
	if err := load("a1.json.gz", files.Open, p); err != nil {
		panic(err)
	}
	p.Themes = append(p.Themes, Theme{ID: Final, Name: p.Names[Final], Heading: p.Final.Heading, Story: p.Final.Story,
		Speakers: map[string]string{"listen": "walter", "read": "ann", "letter": "susan", "interview": "margaret"}})
	return p
})

// Final — пробный экзамен: четыре модуля из материала всех тем. Modules — его части по порядку настоящего экзамена.
const Final = "final"

var Modules = []string{"listen", "read", "letter", "interview"}

// PartsOf — из каких частей состоит тема.
func PartsOf(theme string) []string {
	if theme == Final {
		return Modules
	}
	return Parts
}

func (p *Pack) Theme(id string) *Theme {
	for i := range p.Themes {
		if p.Themes[i].ID == id {
			return &p.Themes[i]
		}
	}
	return nil
}

func (p *Pack) uiAt(ui string) int       { return max(0, slices.Index(p.UI, ui)) }
func (p *Pack) targetAt(lang string) int { return max(0, slices.Index(p.Target, lang)) }

// At — текст на языке интерфейса.
func (p *Pack) At(s Seven, ui string) string { return s[p.uiAt(ui)] }

// Task — задание листа на одном изучаемом языке и одном языке интерфейса.
type Task struct {
	Kind    string   // say — точный ответ; spell, digits; choice — выбор; open — рассказ или письмо
	Prompt  string   // что сделать, на языке интерфейса
	Answers []string // верные ответы; первый показываем
	Thing   string
	Line    string // реплика собеседника на изучаемом языке
	Hidden  bool   // реплику только слышно
	Text    string // текст для чтения или карточка
	Card    bool   // Text — карточка, а не текст для чтения
	Options []string
	Labels  []string // пункты рассказа
	Wants   []string
	Minimum int
	Lesson  int
}

const (
	Pass    = 60 // % — порог Goethe A1; у остальных экзаменов он не выше
	worth   = 2
	open    = 10 // рассказ или письмо: содержание 6, объём 1, язык 3
	HeardOK = 80
)

// Parts — части листа по порядку; Repeat — дней до следующей проверки темы.
var (
	Parts  = []string{"interview", "words", "rule", "listen", "read", "scene", "story", "letter", "test"}
	Repeat = []int{1, 7, 30}
)

func (t *Task) Worth() int {
	if t.Kind == "open" {
		return open
	}
	return worth
}

func (t *Task) Answer() string {
	if len(t.Answers) == 0 {
		return ""
	}
	return t.Answers[0]
}

// Right — верен ли набранный ответ.
func (t *Task) Right(typed, lang string) bool {
	switch t.Kind {
	case "spell":
		return Spelled(t.Answer(), typed)
	case "digits":
		return Digits(typed, lang) == t.Answer()
	case "choice":
		s := strings.TrimSpace(typed)
		return s == string(rune('1'+slices.Index(t.Options, t.Answer()))) || Same(t.Answers[:1], s, "en")
	}
	return Same(t.Answers, typed, lang)
}

// Heard — верен ли сказанный ответ: лучший вариант распознавания и его оценка.
func (t *Task) Heard(alternatives []string, lang string) (ok bool, best string, quality int) {
	if len(alternatives) == 0 {
		return false, "", 0
	}
	best = alternatives[0]
	if t.Kind != "say" {
		for _, a := range alternatives {
			if t.Right(a, lang) {
				return true, a, 0
			}
		}
		return false, best, 0
	}
	quality = -1
	for _, a := range alternatives {
		if q := Quality(t.Answers, a, lang); q > quality {
			best, quality = a, q
		}
	}
	return quality >= HeardOK, best, quality
}

// Show — фраза с заглавной буквы.
func Show(s string) string {
	for i, r := range s {
		if i == 0 {
			return strings.ToUpper(string(r)) + s[len(string(r)):]
		}
	}
	return s
}

// builder собирает часть листа; набор меняет seed.
type builder struct {
	p    *Pack
	th   *Theme
	l, u int
	rnd  *rand.Rand
}

func (b builder) prompt(k string) string { return b.p.Prompts[k][b.u] }

func (b builder) task(s Source) Task {
	t := Task{Kind: s.Kind, Prompt: s.Prompt[b.u], Answers: s.Answers[b.l], Thing: s.Thing, Line: s.Line[b.l], Lesson: s.Lesson, Minimum: s.Minimum[b.l]}
	if s.Field[b.l] != "" {
		t.Prompt += " «" + s.Field[b.l] + "»"
	}
	if who, form, _ := strings.Cut(s.Card, ":"); who != "" {
		card := b.th.Cards[who]
		if t.Text, t.Card = card.Text[b.u], true; form != "" && len(card.Form) > 0 {
			t.Text = card.Form[b.u]
		}
	}
	for _, pt := range s.Points {
		t.Labels, t.Wants = append(t.Labels, pt.Label[b.u]), append(t.Wants, pt.Want[b.l])
	}
	return t
}

func (b builder) tasks(rows []Source) []Task {
	out := make([]Task, len(rows))
	for i, s := range rows {
		out[i] = b.task(s)
	}
	return out
}

func sample[T any](rnd *rand.Rand, rows []T, n int) []T {
	out := make([]T, 0, n)
	for _, i := range rnd.Perm(len(rows))[:min(n, len(rows))] {
		out = append(out, rows[i])
	}
	return out
}

func (b builder) dialogues(n int) []Task {
	out := []Task{}
	for _, d := range sample(b.rnd, b.th.Listen, n) {
		options := []string{d.Options[0][b.u], d.Options[1][b.u], d.Options[2][b.u]}
		out = append(out, Task{Kind: "choice", Prompt: d.Question[b.u], Answers: options[:1:1], Thing: d.Thing, Line: d.Line[b.l], Hidden: true, Options: sample(b.rnd, options, 3), Lesson: 1})
	}
	return out
}

// listening — услышать фразу и выбрать, что она значит.
func (b builder) listening(n int) []Task {
	out, words := []Task{}, len(b.th.Words)
	for _, i := range b.rnd.Perm(words + len(b.th.Rule))[:n] {
		pool, at := b.th.Words, i
		if i >= words {
			pool, at = b.th.Rule, i-words
		}
		right := pool[at].Prompt[b.u]
		options := []string{right}
		for _, j := range b.rnd.Perm(len(pool)) {
			if s := pool[j].Prompt[b.u]; j != at && !slices.Contains(options, s) && len(options) < 3 {
				options = append(options, s)
			}
		}
		out = append(out, Task{Kind: "choice", Prompt: b.prompt("listen"), Answers: []string{right}, Thing: pool[at].Thing, Line: Show(pool[at].Answers[b.l][0]), Hidden: true, Options: sample(b.rnd, options, 3), Lesson: 1})
	}
	return out
}

func (b builder) reading(v, n int) []Task {
	out, r := []Task{}, b.th.Read[v]
	yes, no := b.prompt("true"), b.prompt("false")
	for _, group := range sample(b.rnd, r.Claims, n) {
		c := group[b.rnd.IntN(len(group))]
		right := no
		if c.True {
			right = yes
		}
		out = append(out, Task{Kind: "choice", Prompt: "«" + c.Claim[b.l] + ".»", Answers: []string{right}, Thing: c.Thing, Text: r.Text[b.l], Options: []string{yes, no}, Lesson: 1})
	}
	return out
}

// Paper — задания части листа. Один и тот же seed даёт один и тот же набор: сервер собирает лист заново, а не хранит его.
func (p *Pack) Paper(theme, part, lang, ui string, seed int) []Task {
	th := p.Theme(theme)
	if th == nil || !slices.Contains(Parts, part) || !slices.Contains(p.Target, lang) {
		return nil
	}
	h := uint64(14695981039346656037)
	for _, c := range []byte(theme + ":" + part + ":" + lang) {
		h = (h ^ uint64(c)) * 1099511628211
	}
	if theme == Final {
		return p.exam(part, p.targetAt(lang), p.uiAt(ui), rand.New(rand.NewPCG(h, uint64(seed))))
	}
	v := seed % 2
	b := builder{p, th, p.targetAt(lang), p.uiAt(ui), rand.New(rand.NewPCG(h, uint64(seed)))}
	switch part {
	case "interview":
		return b.tasks(th.Interview[v])
	case "words":
		return b.tasks(sample(b.rnd, th.Words, 10))
	case "rule":
		return b.tasks(sample(b.rnd, th.Rule, 10))
	case "listen":
		out := b.dialogues(5)
		return append(out, b.listening(8-len(out))...)
	case "read":
		return b.reading(v, 6)
	case "scene":
		return append(b.tasks(sample(b.rnd, th.Asks[v], 4)), b.tasks(th.Scenes[v])...)
	case "story":
		return b.tasks(th.Tell[v])
	case "letter":
		return b.tasks(th.Letter[v])
	}
	said := slices.DeleteFunc(slices.Clone(th.Interview[v]), func(s Source) bool { return s.Kind != "say" })
	out := b.tasks(sample(b.rnd, said, 2))
	out = append(out, b.tasks(sample(b.rnd, th.Words, 2))...)
	out = append(out, b.tasks(sample(b.rnd, th.Rule, 2))...)
	if one := b.dialogues(1); len(one) > 0 {
		out = append(out, one...)
	} else {
		out = append(out, b.listening(1)...)
	}
	out = append(out, b.reading(v, 2)...)
	out = append(out, b.tasks(th.Scenes[1-v][:2])...)
	return append(out, b.task(th.Tell[v][0]))
}

// exam — модуль пробного экзамена: темы вперемешку, ни одна не повторяется, пока не прошли остальные.
func (p *Pack) exam(part string, l, u int, rnd *rand.Rand) []Task {
	order := rnd.Perm(len(p.Themes) - 1)
	at := func(i int) builder { return builder{p, &p.Themes[order[i%len(order)]], l, u, rnd} }
	out := []Task{}
	switch part {
	case "listen": // пять диалогов и пять коротких фраз
		for i := 0; len(out) < 5; i++ {
			out = append(out, at(i).dialogues(1)...)
		}
		for i := range 5 {
			out = append(out, at(i+5).listening(1)...)
		}
	case "read": // письмо и объявление из двух разных тем
		out = append(at(0).reading(0, 5), at(1).reading(1, 5)...)
	case "letter": // анкета одной темы, письмо другой
		form := at(0).th.Letter[rnd.IntN(2)]
		mail := at(1).th.Letter[0]
		out = append(at(0).tasks(form[:len(form)-1]), at(1).task(mail[len(mail)-1]))
	case "interview": // рассказ по карточке, вопросы на темы и ответы собеседнику
		v := rnd.IntN(2)
		out = append(out, at(0).task(at(0).th.Tell[v][0]))
		for i := range 4 {
			b := at(i + 1)
			out = append(out, b.tasks(sample(rnd, b.th.Asks[v], 1))...)
		}
		for i := range 4 { // первые реплики сценок: продолжение без начала непонятно
			b := at(i + 5)
			out = append(out, b.task(b.th.Scenes[rnd.IntN(2)][0]))
		}
	}
	return out
}

func load(name string, from opener, dst any) error {
	f, err := from(name)
	if err != nil {
		return err
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer z.Close()
	return json.NewDecoder(z).Decode(dst)
}

type opener = func(string) (fs.File, error)
