// Package scheme — блок-схемы и макеты сайтов: формат, раскладка, SVG, PNG и заготовка HTML.
//
// Порт backend/app/docs_shared/scheme_core.py из Wed_Star_Typing_Version; раскладка та же, что
// у программы и страницы, и сверяется с ними по testdata.
package scheme

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"
	"unicode/utf8"
)

//go:embed data.json
var rawData []byte

var data = func() (d struct {
	Templates []struct {
		ID    string          `json:"id"`
		Kind  string          `json:"kind"`
		Title string          `json:"title"`
		Data  json.RawMessage `json:"data"`
	} `json:"templates"`
	Example string            `json:"example"`
	CSS     string            `json:"css"`
	Light   map[string]string `json:"light"`
}) {
	if err := json.Unmarshal(rawData, &d); err != nil {
		panic(err)
	}
	return d
}()

type (
	// Node — фигура блок-схемы.
	Node struct {
		ID    string `json:"id"`
		Shape string `json:"shape"`
		X     int    `json:"x"`
		Y     int    `json:"y"`
		W     int    `json:"w"`
		H     int    `json:"h"`
		Text  string `json:"text"`
		Color string `json:"color"`
	}
	// Edge — стрелка.
	Edge struct {
		ID    string `json:"id"`
		From  string `json:"from"`
		To    string `json:"to"`
		Text  string `json:"text"`
		FS    string `json:"fs,omitempty"`
		TS    string `json:"ts,omitempty"`
		Dash  bool   `json:"dash,omitempty"`
		Arrow string `json:"arrow,omitempty"`
	}
	// Item — пункт блока макета.
	Item struct {
		Text string `json:"text"`
		Note string `json:"note"`
		To   string `json:"to"`
	}
	// Block — блок страницы.
	Block struct {
		ID    string `json:"id"`
		Type  string `json:"type"`
		Title string `json:"title"`
		Text  string `json:"text"`
		Items []Item `json:"items"`
	}
	// Page — страница макета.
	Page struct {
		ID     string  `json:"id"`
		Name   string  `json:"name"`
		Blocks []Block `json:"blocks"`
	}
	// Scheme — проверенная схема или макет.
	Scheme struct {
		Kind   string
		Nodes  []Node
		Edges  []Edge
		Accent string
		Pages  []Page
	}
)

// MarshalJSON пишет только поля своего вида.
func (s *Scheme) MarshalJSON() ([]byte, error) {
	if s.Kind == "flow" {
		return json.Marshal(struct {
			V     int    `json:"v"`
			Kind  string `json:"kind"`
			Nodes []Node `json:"nodes"`
			Edges []Edge `json:"edges"`
		}{1, "flow", s.Nodes, s.Edges})
	}
	return json.Marshal(struct {
		V      int    `json:"v"`
		Kind   string `json:"kind"`
		Accent string `json:"accent"`
		Pages  []Page `json:"pages"`
	}{1, "site", s.Accent, s.Pages})
}

// JSON — схема одной строкой для хранения.
func (s *Scheme) JSON() string {
	var b strings.Builder
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	_ = e.Encode(s)
	return strings.TrimSpace(b.String())
}

var (
	shapeSize = map[string][2]int{"start": {160, 40}, "step": {160, 60}, "if": {180, 120}, "io": {180, 60}, "db": {140, 80},
		"service": {180, 60}, "user": {120, 80}, "note": {160, 80}, "frame": {420, 260}}
	shapeColor = map[string]string{"start": "green", "step": "blue", "if": "amber", "io": "violet", "db": "gray",
		"service": "blue", "user": "green", "note": "amber", "frame": "gray"}
	colors = map[string]bool{"blue": true, "green": true, "amber": true, "red": true, "violet": true, "gray": true}
	sides  = map[string]bool{"t": true, "r": true, "b": true, "l": true}
	blocks = map[string]bool{"header": true, "menu": true, "hero": true, "text": true, "image": true, "cards": true, "form": true, "buttons": true, "footer": true}
	rxID   = regexp.MustCompile(`^[A-Za-z0-9_-]{1,24}$`)
	rxCtrl = regexp.MustCompile("[\x00-\x08\x0b-\x1f\x7f\u2028\u2029\uFFFE\uFFFF]")
)

const (
	maxNodes, maxEdges          = 1000, 2000
	maxPages, maxBlocks, maxIts = 30, 60, 24
	maxText, maxLabel           = 2000, 200
	maxXY                       = 50_000
	// MaxJSON — предел размера схемы.
	MaxJSON    = 2_000_000
	fontSize   = 14
	lineHeight = 18
	charWidth  = 0.6
)

// ErrBad — файл схемы не похож на схему или больше допустимого.
var ErrBad = errors.New("bad scheme")

func bad(why string) error { return fmt.Errorf("%w: %s", ErrBad, why) }

func rnd(v float64) int { return int(math.Floor(v + 0.5)) }

func ceil(v float64) int { return int(math.Ceil(v)) }

func rlen(s string) int { return utf8.RuneCountInString(s) }

func cut(s string, n int) string {
	if rlen(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

func text(v any, limit int, multi bool) string {
	s, _ := v.(string)
	s = rxCtrl.ReplaceAllString(strings.ReplaceAll(s, "\r\n", "\n"), "")
	if !multi {
		s = strings.Join(strings.Fields(s), " ")
	}
	return cut(s, limit)
}

func number(v any, low, high, def int) int {
	f, ok := v.(float64)
	if !ok || math.IsInf(f, 0) || math.IsNaN(f) {
		return def
	}
	return int(math.Max(float64(low), math.Min(float64(high), math.Floor(f+0.5))))
}

func list(v any, limit int, what string) ([]map[string]any, error) {
	if v == nil {
		return nil, nil
	}
	l, ok := v.([]any)
	if !ok {
		return nil, bad(what + ": list expected")
	}
	if len(l) > limit {
		return nil, bad(what + ": too many")
	}
	out := make([]map[string]any, len(l))
	for i, x := range l {
		if out[i], ok = x.(map[string]any); !ok {
			return nil, bad(what + ": object expected")
		}
	}
	return out, nil
}

func ident(v any, used map[string]bool) (string, error) {
	s, ok := v.(string)
	if !ok || !rxID.MatchString(s) || used[s] {
		return "", bad("bad id")
	}
	used[s] = true
	return s, nil
}

// Clean проверяет чужие данные: остаются только известные поля в допустимых пределах.
func Clean(raw []byte) (*Scheme, error) {
	if len(raw) > MaxJSON {
		return nil, bad("too big")
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, bad("not json")
	}
	return CleanValue(v)
}

// CleanValue — то же для уже разобранного JSON.
func CleanValue(v any) (*Scheme, error) {
	d, ok := v.(map[string]any)
	if !ok {
		return nil, bad("object expected")
	}
	if ver, ok := d["v"]; ok && ver != 1.0 {
		return nil, bad("unknown version")
	}
	switch d["kind"] {
	case "flow":
		return cleanFlow(d)
	case "site":
		return cleanSite(d)
	}
	return nil, bad("unknown kind")
}

func cleanFlow(d map[string]any) (*Scheme, error) {
	s := &Scheme{Kind: "flow", Nodes: []Node{}, Edges: []Edge{}}
	ids := map[string]bool{}
	ns, err := list(d["nodes"], maxNodes, "nodes")
	if err != nil {
		return nil, err
	}
	for _, n := range ns {
		shape, _ := n["shape"].(string)
		size, ok := shapeSize[shape]
		if !ok {
			return nil, bad("unknown shape")
		}
		id, err := ident(n["id"], ids)
		if err != nil {
			return nil, err
		}
		color, _ := n["color"].(string)
		if !colors[color] {
			color = shapeColor[shape]
		}
		s.Nodes = append(s.Nodes, Node{id, shape, number(n["x"], -maxXY, maxXY, 0), number(n["y"], -maxXY, maxXY, 0),
			number(n["w"], 40, 3000, size[0]), number(n["h"], 30, 3000, size[1]), text(n["text"], maxText, true), color})
	}
	known := map[string]bool{}
	for k := range ids {
		known[k] = true
	}
	es, err := list(d["edges"], maxEdges, "edges")
	if err != nil {
		return nil, err
	}
	for _, e := range es {
		a, ok1 := e["from"].(string)
		b, ok2 := e["to"].(string)
		if !ok1 || !ok2 || !known[a] || !known[b] || a == b {
			return nil, bad("edge without a shape")
		}
		id, err := ident(e["id"], ids)
		if err != nil {
			return nil, err
		}
		out := Edge{ID: id, From: a, To: b, Text: text(e["text"], maxLabel, false), Dash: e["dash"] == true}
		if v, _ := e["fs"].(string); sides[v] {
			out.FS = v
		}
		if v, _ := e["ts"].(string); sides[v] {
			out.TS = v
		}
		if v, _ := e["arrow"].(string); v == "both" || v == "none" {
			out.Arrow = v
		}
		s.Edges = append(s.Edges, out)
	}
	return s, nil
}

func cleanSite(d map[string]any) (*Scheme, error) {
	raw, err := list(d["pages"], maxPages, "pages")
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return nil, bad("no pages")
	}
	s := &Scheme{Kind: "site", Accent: "blue"}
	if a, _ := d["accent"].(string); colors[a] {
		s.Accent = a
	}
	ids := map[string]bool{}
	for _, p := range raw {
		id, err := ident(p["id"], ids)
		if err != nil {
			return nil, err
		}
		s.Pages = append(s.Pages, Page{id, text(p["name"], maxLabel, false), []Block{}})
	}
	for i, p := range raw {
		bids := map[string]bool{}
		bs, err := list(p["blocks"], maxBlocks, "blocks")
		if err != nil {
			return nil, err
		}
		for _, b := range bs {
			typ, _ := b["type"].(string)
			if !blocks[typ] {
				return nil, bad("unknown block")
			}
			items := []Item{}
			its, err := list(b["items"], maxIts, "items")
			if err != nil {
				return nil, err
			}
			for _, it := range its {
				to, _ := it["to"].(string)
				if !ids[to] {
					to = ""
				}
				items = append(items, Item{text(it["text"], maxLabel, false), text(it["note"], maxText, true), to})
			}
			id, err := ident(b["id"], bids)
			if err != nil {
				return nil, err
			}
			s.Pages[i].Blocks = append(s.Pages[i].Blocks, Block{id, typ, text(b["title"], maxLabel, false), text(b["text"], maxText, true), items})
		}
	}
	return s, nil
}

// Words — все надписи одной строкой для поиска по списку документов.
func (s *Scheme) Words() string {
	var out []string
	add := func(xs ...string) {
		for _, x := range xs {
			if f := strings.Fields(x); len(f) > 0 {
				out = append(out, strings.Join(f, " "))
			}
		}
	}
	for _, n := range s.Nodes {
		add(n.Text)
	}
	for _, e := range s.Edges {
		add(e.Text)
	}
	for _, p := range s.Pages {
		add(p.Name)
		for _, b := range p.Blocks {
			add(b.Title, b.Text)
			for _, it := range b.Items {
				add(it.Text, it.Note)
			}
		}
	}
	return strings.Join(out, " ")
}

// Template — готовая заготовка.
type Template struct {
	ID    string  `json:"id"`
	Kind  string  `json:"kind"`
	Title string  `json:"title"`
	Data  *Scheme `json:"data"`
}

// Templates — заготовки схем и макетов.
func Templates() []Template {
	out := make([]Template, len(data.Templates))
	for i, t := range data.Templates {
		s, err := Clean(t.Data)
		if err != nil {
			panic(err)
		}
		out[i] = Template{t.ID, t.Kind, t.Title, s}
	}
	return out
}

// Example — пример для «Схемы из списка».
func Example() string { return data.Example }

// Empty — чистая схема или макет.
func Empty(kind, page string) *Scheme {
	if kind == "flow" {
		return &Scheme{Kind: "flow", Nodes: []Node{}, Edges: []Edge{}}
	}
	return &Scheme{Kind: "site", Accent: "blue", Pages: []Page{{"p1", page, []Block{}}}}
}

// ─── схема из списка шагов ───

var ends = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields("начало конец старт финиш стоп start end stop begin finish початок кінець anfang ende inicio fin début debut inizio fine") {
		m[w] = true
	}
	return m
}()

var rxBranch = regexp.MustCompile(`^([^:]{1,40}):\s*(.*)$`)

type way struct {
	label, to string
	steps     []string
}

type step struct {
	text, to string
	ways     []*way
}

func steps(src string) []*step {
	var out []*step
	split := func(s string) (string, string) {
		a, b, _ := strings.Cut(s, "->")
		return cut(strings.TrimSpace(a), maxText), cut(strings.TrimSpace(b), maxText)
	}
	for _, raw := range strings.Split(strings.ReplaceAll(src, "\t", "    "), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		if raw[0] == ' ' && len(out) > 0 && strings.HasSuffix(out[len(out)-1].text, "?") {
			last := out[len(out)-1]
			m := rxBranch.FindStringSubmatch(line)
			if m != nil || len(last.ways) == 0 {
				w := &way{}
				if m != nil {
					w.label, line = strings.TrimSpace(m[1]), m[2]
				}
				last.ways = append(last.ways, w)
			}
			w := last.ways[len(last.ways)-1]
			name, to := split(line)
			if name != "" {
				w.steps = append(w.steps, name)
			}
			w.to = to
			continue
		}
		if name, to := split(line); name != "" {
			out = append(out, &step{text: name, to: to})
		}
	}
	return out
}

func floorDiv(a, b int) int {
	q := a / b
	if a%b != 0 && (a < 0) != (b < 0) {
		q--
	}
	return q
}

// FromText строит схему: строка — шаг, строка с «?» — условие, под ним с отступом ветки
// «да: …», «нет: … -> Название шага».
func FromText(src string) (*Scheme, error) {
	s := &Scheme{Kind: "flow", Nodes: []Node{}, Edges: []Edge{}}
	type from struct{ id, label string }
	type jump struct {
		from
		to string
	}
	var jumps []jump
	var open []from
	y := 0
	link := func(a, b, label string) {
		if a != b {
			s.Edges = append(s.Edges, Edge{ID: fmt.Sprintf("e%d", len(s.Edges)+1), From: a, To: b, Text: label})
		}
	}
	over := false
	add := func(name string, cx, top int) Node {
		if len(s.Nodes) >= maxNodes {
			over = true
			return Node{}
		}
		shape := "step"
		if strings.HasSuffix(name, "?") {
			shape = "if"
		} else if ends[strings.Trim(strings.ToLower(name), " .!")] {
			shape = "start"
		}
		size := shapeSize[shape]
		n := Node{fmt.Sprintf("n%d", len(s.Nodes)+1), shape, cx - size[0]/2, top, size[0], size[1], name, shapeColor[shape]}
		n.H = n.fitHeight()
		s.Nodes = append(s.Nodes, n)
		return n
	}
	finish := func(at from, to string) {
		if to != "" {
			jumps = append(jumps, jump{at, to})
		} else {
			open = append(open, at)
		}
	}
	for _, st := range steps(src) {
		n := add(st.text, 0, y)
		for _, a := range open {
			link(a.id, n.ID, a.label)
		}
		open = nil
		below := n.Y + n.H + 50
		y = below
		if len(st.ways) == 0 {
			finish(from{n.ID, ""}, st.to)
		}
		for i, w := range st.ways { // первая ветка под условием, вторая справа, третья слева
			cx := (i + 1) / 2 * 240
			if i%2 == 0 {
				cx = -cx
			}
			at, top := from{n.ID, w.label}, below
			for _, name := range w.steps {
				m := add(name, cx, top)
				link(at.id, m.ID, at.label)
				at, top = from{m.ID, ""}, m.Y+m.H+50
			}
			y = max(y, top)
			finish(at, w.to)
		}
	}
	names := map[string]string{}
	for _, n := range s.Nodes {
		if k := strings.ToLower(n.Text); names[k] == "" {
			names[k] = n.ID
		}
	}
	for _, j := range jumps {
		k := strings.ToLower(j.to)
		if names[k] == "" {
			n := add(j.to, 0, y)
			y = n.Y + n.H + 50
			names[k] = n.ID
		}
		link(j.id, names[k], j.label)
	}
	if over {
		return nil, bad("nodes: too many")
	}
	return Clean([]byte(s.JSON()))
}

// NewBlocks — блоки с понятными надписями: пустой прямоугольник ничего не подсказывает.
func NewBlocks() []Block {
	mk := func(kind, title, text string, n int) Block {
		b := Block{ID: "new", Type: kind, Title: title, Text: text, Items: []Item{}}
		for range n {
			b.Items = append(b.Items, Item{Text: "Пункт"})
		}
		return b
	}
	return []Block{
		mk("header", "Название сайта", "", 2), mk("menu", "", "", 3), mk("hero", "Большой заголовок", "Поясняющая строка", 1),
		mk("text", "Заголовок", "Текст раздела.", 0), mk("image", "Картинка", "", 0), mk("cards", "Карточки", "", 3),
		mk("form", "Форма", "Отправить", 2), mk("buttons", "", "", 2), mk("footer", "Название сайта", "Телефон, почта, адрес", 0),
	}
}
