package scheme

import (
	"math"
	"strings"
)

type pt [2]int

// shape — простая фигура сцены: rect, ellipse, poly, line, text. Цвета в ней — роли.
type shape struct {
	k            string
	x, y, w, h   int
	r, sw        int
	fill, stroke string
	dash         bool
	pts          []pt
	s            string
	size         int
	anchor       byte // m, l
	bold         bool
}

type scene struct {
	x, y, w, h int
	items      []*shape
}

func wrap(src string, width, size int) []string {
	per := max(1, int(math.Floor(float64(width)/(charWidth*float64(size))+1e-6)))
	var out []string
	for _, para := range strings.Split(src, "\n") {
		line := ""
		for _, word := range strings.Split(para, " ") {
			for rlen(word) > per {
				if line != "" {
					out = append(out, line)
					line = ""
				}
				r := []rune(word)
				out = append(out, string(r[:per]))
				word = string(r[per:])
			}
			if line == "" {
				line = word
			} else if rlen(line)+1+rlen(word) <= per {
				line += " " + word
			} else {
				out = append(out, line)
				line = word
			}
		}
		out = append(out, line)
	}
	return out
}

func sText(x, y int, s string, size int, color string, anchor byte, bold bool) *shape {
	return &shape{k: "text", x: x, y: y, s: s, size: size, fill: color, anchor: anchor, bold: bold}
}
func sRect(x, y, w, h int, fill, stroke string, r, sw int, dash bool) *shape {
	return &shape{k: "rect", x: x, y: y, w: w, h: h, fill: fill, stroke: stroke, r: r, sw: sw, dash: dash}
}
func sEllipse(x, y, w, h int, fill, stroke string) *shape {
	return &shape{k: "ellipse", x: x, y: y, w: w, h: h, fill: fill, stroke: stroke, sw: 2}
}
func sPoly(fill, stroke string, pts ...pt) *shape {
	return &shape{k: "poly", pts: pts, fill: fill, stroke: stroke, sw: 2}
}
func sLine(stroke string, sw int, dash bool, pts ...pt) *shape {
	return &shape{k: "line", pts: pts, stroke: stroke, sw: sw, dash: dash}
}

func (n Node) box() (x, y, w, h int) {
	switch n.Shape {
	case "if":
		return n.X + n.W/4, n.Y + n.H/4, n.W - 2*(n.W/4), n.H - 2*(n.H/4)
	case "db":
		return n.X + 8, n.Y + 20, n.W - 16, n.H - 30
	case "user":
		return n.X, n.Y + 48, n.W, n.H - 48
	case "frame":
		return n.X + 10, n.Y + 6, n.W - 20, 24
	}
	pad, ok := map[string]int{"start": 14, "io": 24, "service": 18, "note": 10}[n.Shape]
	if !ok {
		pad = 8
	}
	return n.X + pad, n.Y + 4, n.W - 2*pad, n.H - 8
}

func (n Node) fitHeight() int {
	_, _, w, h := n.box()
	need := len(wrap(n.Text, w, fontSize)) * lineHeight
	if n.Shape == "frame" || need <= h {
		return n.H
	}
	extra := need - h
	if n.Shape == "if" {
		extra *= 2
	}
	return min(3000, (n.H+extra+19)/20*20)
}

func (n Node) scene() []*shape {
	x, y, w, h := n.X, n.Y, n.W, n.H
	f, s := "f:"+n.Color, "s:"+n.Color
	var out []*shape
	switch n.Shape {
	case "start":
		out = append(out, sRect(x, y, w, h, f, s, min(w, h)/2, 2, false))
	case "if":
		out = append(out, sPoly(f, s, pt{x + w/2, y}, pt{x + w, y + h/2}, pt{x + w/2, y + h}, pt{x, y + h/2}))
	case "io":
		out = append(out, sPoly(f, s, pt{x + 16, y}, pt{x + w, y}, pt{x + w - 16, y + h}, pt{x, y + h}))
	case "db":
		out = append(out, sEllipse(x, y+h-20, w, 20, f, s), sRect(x, y+10, w, h-20, f, "", 0, 2, false),
			sLine(s, 2, false, pt{x, y + 10}, pt{x, y + h - 10}), sLine(s, 2, false, pt{x + w, y + 10}, pt{x + w, y + h - 10}),
			sEllipse(x, y, w, 20, f, s))
	case "service":
		out = append(out, sRect(x, y, w, h, f, s, 4, 2, false), sLine(s, 2, false, pt{x + 10, y}, pt{x + 10, y + h}),
			sLine(s, 2, false, pt{x + w - 10, y}, pt{x + w - 10, y + h}))
	case "user":
		c := x + w/2
		out = append(out, sEllipse(c-10, y, 20, 20, f, s), sPoly(f, s, pt{c - 20, y + 46}, pt{c - 14, y + 26}, pt{c + 14, y + 26}, pt{c + 20, y + 46}))
	case "note":
		out = append(out, sPoly(f, s, pt{x, y}, pt{x + w - 14, y}, pt{x + w, y + 14}, pt{x + w, y + h}, pt{x, y + h}),
			sLine(s, 2, false, pt{x + w - 14, y}, pt{x + w - 14, y + 14}, pt{x + w, y + 14}))
	case "frame":
		out = append(out, sRect(x, y, w, h, "", s, 8, 2, true))
	default:
		out = append(out, sRect(x, y, w, h, f, s, 4, 2, false))
	}
	bx, by, bw, bh := n.box()
	var ls []string
	if n.Text != "" {
		ls = wrap(n.Text, bw, fontSize)
	}
	if room := max(1, bh/lineHeight); bh < 0 || len(ls) > room {
		if len(ls) > room {
			ls = append([]string{}, ls[:room]...)
			r := []rune(ls[room-1])
			ls[room-1] = string(r[:max(0, len(r)-1)]) + "…"
		}
	}
	if n.Shape == "frame" {
		if len(ls) > 0 {
			out = append(out, sText(bx, by+12, ls[0], fontSize, s, 'l', true))
		}
		return out
	}
	top := by
	if n.Shape != "user" {
		top += rnd(float64(bh-len(ls)*lineHeight) / 2)
	}
	for i, l := range ls {
		out = append(out, sText(bx+floorDiv(bw, 2), top+i*lineHeight+lineHeight/2, l, fontSize, "ink", 'm', false))
	}
	return out
}

var dirs = map[string]pt{"t": {0, -1}, "b": {0, 1}, "l": {-1, 0}, "r": {1, 0}}

const stubLen, around = 18, 26

func (n Node) anchor(side string) pt {
	if n.Shape == "user" && (side == "l" || side == "r") { // у человечка — от плеч
		return pt{n.X + n.W/2 + 24*dirs[side][0], n.Y + 30}
	}
	switch side {
	case "t":
		return pt{n.X + n.W/2, n.Y}
	case "b":
		return pt{n.X + n.W/2, n.Y + n.H}
	case "l":
		return pt{n.X, n.Y + n.H/2}
	}
	return pt{n.X + n.W, n.Y + n.H/2}
}

func autoSides(a, b Node) (string, string) {
	apart := b.X >= a.X+a.W || b.X+b.W <= a.X
	right := b.X+b.W/2 >= a.X+a.W/2
	if b.Y >= a.Y+a.H {
		if a.Shape == "if" && apart {
			if right {
				return "r", "t"
			}
			return "l", "t"
		}
		return "b", "t"
	}
	if b.Y+b.H <= a.Y && !apart {
		return "r", "r"
	}
	if right {
		return "r", "l"
	}
	return "l", "r"
}

func hits(p, q pt, n *Node) bool {
	return min(p[0], q[0]) < n.X+n.W-1 && max(p[0], q[0]) > n.X+1 && min(p[1], q[1]) < n.Y+n.H-1 && max(p[1], q[1]) > n.Y+1
}

func tidy(pts []pt) []pt {
	var out []pt
	for _, p := range pts {
		if len(out) > 0 && out[len(out)-1] == p {
			continue
		}
		if len(out) >= 2 {
			a, b := out[len(out)-2], out[len(out)-1]
			if a[0] == b[0] && b[0] == p[0] && (b[1]-a[1])*(p[1]-b[1]) > 0 || a[1] == b[1] && b[1] == p[1] && (b[0]-a[0])*(p[0]-b[0]) > 0 {
				out[len(out)-1] = p
				continue
			}
		}
		out = append(out, p)
	}
	return out
}

func abs(x int) int { return max(x, -x) }

func route(a, b Node, fs, ts string, others []*Node) []pt {
	af, at := autoSides(a, b)
	if fs == "" {
		fs = af
	}
	if ts == "" {
		ts = at
	}
	s, e, df, dt := a.anchor(fs), b.anchor(ts), dirs[fs], dirs[ts]
	stub := stubLen
	if df[0] == -dt[0] && df[1] == -dt[1] { // смотрят друг на друга вплотную — без лишних изломов
		if gap := (e[0]-s[0])*df[0] + (e[1]-s[1])*df[1]; gap >= 0 {
			stub = max(1, min(stubLen, gap/2))
		}
	}
	p, q := pt{s[0] + df[0]*stub, s[1] + df[1]*stub}, pt{e[0] + dt[0]*stub, e[1] + dt[1]*stub}
	mx, my := floorDiv(p[0]+q[0], 2), floorDiv(p[1]+q[1], 2)
	left, right := min(a.X, b.X)-around, max(a.X+a.W, b.X+b.W)+around
	top, low := min(a.Y, b.Y)-around, max(a.Y+a.H, b.Y+b.H)+around
	var near []*Node
	for _, n := range others {
		if n.X < right+around && n.X+n.W > left-around && n.Y < low+around && n.Y+n.H > top-around {
			near = append(near, n)
		}
	}
	var best []pt
	cost := -1
	for _, way := range [][]pt{{{q[0], p[1]}}, {{p[0], q[1]}}, {{mx, p[1]}, {mx, q[1]}}, {{p[0], my}, {q[0], my}},
		{{right, p[1]}, {right, q[1]}}, {{left, p[1]}, {left, q[1]}}, {{p[0], low}, {q[0], low}}, {{p[0], top}, {q[0], top}}} {
		pts := tidy(append(append([]pt{s, p}, way...), q, e))
		c := 40 * len(pts)
		for i := 0; i+1 < len(pts); i++ {
			u, v := pts[i], pts[i+1]
			c += abs(v[0]-u[0]) + abs(v[1]-u[1])
			if i > 0 && (u[0] == v[0] && v[0] == pts[i-1][0] || u[1] == v[1] && v[1] == pts[i-1][1]) {
				c += 5000 // стрелка возвращается по самой себе
			}
			if hits(u, v, &a) {
				c += 3000
			}
			if hits(u, v, &b) {
				c += 3000
			}
			for _, n := range near {
				if hits(u, v, n) {
					c += 600
				}
			}
		}
		if cost < 0 || c < cost {
			best, cost = pts, c
		}
	}
	return best
}

func sgn(a, b int) int {
	switch {
	case a > b:
		return 1
	case a < b:
		return -1
	}
	return 0
}

func arrow(tip, before pt) *shape {
	dx, dy := sgn(tip[0], before[0]), sgn(tip[1], before[1])
	x, y := tip[0], tip[1]
	return sPoly("line", "", pt{x, y}, pt{x - 10*dx - 5*dy, y - 10*dy - 5*dx}, pt{x - 10*dx + 5*dy, y - 10*dy + 5*dx})
}

func flowScene(s *Scheme) *scene {
	by := map[string]Node{}
	var solid []*Node
	for i := range s.Nodes {
		by[s.Nodes[i].ID] = s.Nodes[i]
		if s.Nodes[i].Shape != "frame" {
			solid = append(solid, &s.Nodes[i])
		}
	}
	var items []*shape
	for _, n := range s.Nodes {
		if n.Shape == "frame" {
			items = append(items, n.scene()...)
		}
	}
	avoid := len(s.Nodes)*len(s.Edges) <= 200_000 // иначе большая схема тормозит
	for _, e := range s.Edges {
		var others []*Node
		if avoid {
			for _, n := range solid {
				if n.ID != e.From && n.ID != e.To {
					others = append(others, n)
				}
			}
		}
		pts := route(by[e.From], by[e.To], e.FS, e.TS, others)
		items = append(items, sLine("line", 2, e.Dash, pts...))
		if e.Arrow != "none" {
			items = append(items, arrow(pts[len(pts)-1], pts[len(pts)-2]))
		}
		if e.Arrow == "both" {
			items = append(items, arrow(pts[0], pts[1]))
		}
		if e.Text != "" {
			size, at := -1, pt{}
			for i := 0; i+1 < len(pts); i++ {
				if d := abs(pts[i+1][0]-pts[i][0]) + abs(pts[i+1][1]-pts[i][1]); d > size {
					size, at = d, pt{floorDiv(pts[i][0]+pts[i+1][0], 2), floorDiv(pts[i][1]+pts[i+1][1], 2)}
				}
			}
			w := ceil(float64(rlen(e.Text))*12*charWidth) + 8
			items = append(items, sRect(at[0]-w/2, at[1]-9, w, 18, "paper", "", 0, 2, false), sText(at[0], at[1], e.Text, 12, "ink", 'm', false))
		}
	}
	for _, n := range solid {
		items = append(items, n.scene()...)
	}
	x1, y1, x2, y2, any := 0, 0, 400, 200, false
	grow := func(ax, ay, bx, by int) {
		if !any {
			x1, y1, x2, y2, any = ax, ay, bx, by, true
			return
		}
		x1, y1, x2, y2 = min(x1, ax), min(y1, ay), max(x2, bx), max(y2, by)
	}
	for _, it := range items {
		if it.k == "rect" || it.k == "ellipse" {
			grow(it.x, it.y, it.x+it.w, it.y+it.h)
		}
		for _, p := range it.pts {
			grow(p[0], p[1], p[0], p[1])
		}
	}
	for _, n := range s.Nodes {
		grow(n.X, n.Y, n.X+n.W, n.Y+n.H)
	}
	return &scene{x1 - 24, y1 - 24, x2 - x1 + 48, y2 - y1 + 48, items}
}

// ─── макет сайта ───

const desktopW, phoneW = 1200, 390

type painter struct {
	w, y, pad int
	phone     bool
	items     []*shape
}

func (p *painter) add(xs ...*shape) { p.items = append(p.items, xs...) }

func (p *painter) pick(phone, big int) int {
	if p.phone {
		return phone
	}
	return big
}

func (p *painter) para(s string, size int, color string, bold, center bool, x, w int) {
	if s == "" {
		return
	}
	st := rnd(float64(size) * 1.4)
	for _, l := range wrap(s, w, size) {
		if center {
			p.add(sText(x+w/2, p.y+st/2, l, size, color, 'm', bold))
		} else {
			p.add(sText(x, p.y+st/2, l, size, color, 'l', bold))
		}
		p.y += st
	}
}

func (p *painter) full(s string, size int, color string, bold, center bool) {
	p.para(s, size, color, bold, center, p.pad, p.w-2*p.pad)
}

type sized struct {
	it Item
	w  int
}

func (p *painter) rows(items []Item, gap int, width func(Item) int, one bool) [][]sized {
	rows := [][]sized{{}}
	used, room := 0, p.w-2*p.pad
	for _, it := range items {
		w := width(it)
		last := &rows[len(rows)-1]
		if len(*last) > 0 && (one || used+gap+w > room) {
			rows = append(rows, nil)
			last = &rows[len(rows)-1]
			used = 0
		}
		*last = append(*last, sized{it, w})
		used += w
		if len(*last) > 1 {
			used += gap
		}
	}
	return rows
}

func sum(r []sized) int {
	n := 0
	for _, x := range r {
		n += x.w
	}
	return n
}

func (p *painter) buttons(items []Item) {
	const h, size, gap = 44, 15, 12
	room := p.w - 2*p.pad
	first := true
	for _, row := range p.rows(items, gap, func(it Item) int {
		if p.phone {
			return room
		}
		return min(room, ceil(float64(rlen(it.Text))*size*charWidth)+48)
	}, false) {
		if len(row) == 0 {
			continue
		}
		x := (p.w - sum(row) - gap*(len(row)-1)) / 2
		for _, b := range row {
			bg, ink := "w:bg", "w:accent"
			if first {
				bg, ink = "w:accent", "w:on"
			}
			p.add(sRect(x, p.y, b.w, h, bg, "w:accent", 8, 2, false),
				sText(x+b.w/2, p.y+h/2, wrap(b.it.Text, b.w-16, size)[0], size, ink, 'm', true))
			x += b.w + gap
			first = false
		}
		p.y += h + gap
	}
	if !first {
		p.y -= gap
	}
}

func (p *painter) title(b Block, center bool) {
	if b.Title != "" {
		p.full(b.Title, p.pick(22, 28), "w:ink", true, center)
		p.y += 10
	}
}

func linked(it Item, yes, no string) string {
	if it.To != "" {
		return yes
	}
	return no
}

func (p *painter) block(b Block) {
	switch b.Type {
	case "header":
		const h, size = 72, 15
		y := p.y
		p.add(sRect(0, y, p.w, h, "w:bg", "", 0, 2, false))
		var ws []sized
		for _, it := range b.Items {
			ws = append(ws, sized{it, ceil(float64(rlen(it.Text)) * size * charWidth)})
		}
		room := p.w - 2*p.pad
		title := wrap(b.Title, room-60, 20)[0]
		free := room - ceil(float64(rlen(title))*20*charWidth) - 40
		p.add(sText(p.pad, y+h/2, title, 20, "w:ink", 'l', true))
		total := sum(ws) + 28*(len(ws)-1)
		if len(ws) > 0 && (p.phone || total > free) {
			for i := 0; i < 3; i++ {
				p.add(sLine("w:ink", 3, false, pt{p.w - p.pad - 26, y + 28 + 8*i}, pt{p.w - p.pad, y + 28 + 8*i}))
			}
		} else {
			x := p.w - p.pad - total
			for _, i := range ws {
				p.add(sText(x, y+h/2, i.it.Text, size, linked(i.it, "w:accent", "w:muted"), 'l', false))
				x += i.w + 28
			}
		}
		p.add(sLine("w:line", 1, false, pt{0, y + h}, pt{p.w, y + h}))
		p.y = y + h
	case "menu":
		y, room := p.y, p.w-2*p.pad
		rows := p.rows(b.Items, 28, func(it Item) int { return min(room, ceil(float64(rlen(it.Text))*15*charWidth)) }, p.phone)
		h := 44 * len(rows)
		p.add(sRect(0, y, p.w, h, "w:soft", "", 0, 2, false))
		for r, row := range rows {
			x := p.pad
			if !p.phone {
				x = (p.w - sum(row) - 28*max(0, len(row)-1)) / 2
			}
			for _, i := range row {
				p.add(sText(x, y+44*r+22, wrap(i.it.Text, room, 15)[0], 15, linked(i.it, "w:accent", "w:ink"), 'l', false))
				x += i.w + 28
			}
		}
		p.y = y + h
	case "hero":
		back := sRect(0, p.y, p.w, 0, "w:soft", "", 0, 2, false)
		p.add(back)
		p.y += p.pick(40, 80)
		p.full(b.Title, p.pick(28, 42), "w:ink", true, true)
		p.y += 12
		p.full(b.Text, p.pick(16, 18), "w:muted", false, true)
		if len(b.Items) > 0 {
			p.y += 24
			p.buttons(b.Items)
		}
		p.y += p.pick(40, 80)
		back.h = p.y - back.y
	case "text":
		p.y += 32
		p.title(b, false)
		p.full(b.Text, 16, "w:ink", false, false)
		p.y += 32
	case "image":
		p.y += 24
		x, y, w, h := p.pad, p.y, p.w-2*p.pad, p.pick(200, 360)
		p.add(sRect(x, y, w, h, "w:soft", "w:line", 0, 2, false), sLine("w:line", 1, false, pt{x, y}, pt{x + w, y + h}),
			sLine("w:line", 1, false, pt{x + w, y}, pt{x, y + h}))
		if b.Title != "" {
			s := wrap(b.Title, w-40, 16)[0]
			lw := ceil(float64(rlen(s))*16*charWidth) + 20
			p.add(sRect(x+(w-lw)/2, y+h/2-15, lw, 30, "w:bg", "", 0, 2, false), sText(x+w/2, y+h/2, s, 16, "w:muted", 'm', false))
		}
		p.y = y + h
		if b.Text != "" {
			p.y += 10
			p.full(b.Text, 14, "w:muted", false, true)
		}
		p.y += 24
	case "cards":
		p.y += 32
		p.title(b, true)
		p.full(b.Text, 16, "w:muted", false, true)
		if b.Text != "" {
			p.y += 10
		}
		cols := 1
		if !p.phone {
			cols = max(1, min(3, len(b.Items)))
		}
		const gap = 20
		w := (p.w - 2*p.pad - gap*(cols-1)) / cols
		for at := 0; at < len(b.Items); at += cols {
			top, low := p.y, p.y
			var backs []*shape
			for c, it := range b.Items[at:min(len(b.Items), at+cols)] {
				x := p.pad + c*(w+gap)
				back := sRect(x, top, w, 0, "w:bg", "w:line", 10, 1, false)
				backs = append(backs, back)
				p.add(back)
				p.y = top + 18
				p.para(it.Text, 17, linked(it, "w:accent", "w:ink"), true, false, x+18, w-36)
				if it.Note != "" {
					p.y += 6
					p.para(it.Note, 14, "w:muted", false, false, x+18, w-36)
				}
				low = max(low, p.y+18)
			}
			for _, k := range backs {
				k.h = low - top
			}
			p.y = low + gap
		}
		if len(b.Items) > 0 {
			p.y -= gap
		}
		p.y += 32
	case "form":
		p.y += 32
		p.title(b, true)
		w := min(520, p.w-2*p.pad)
		x := (p.w - w) / 2
		for _, it := range b.Items {
			p.para(it.Text, 14, "w:muted", false, false, x, w)
			p.add(sRect(x, p.y+4, w, 42, "w:bg", "w:line", 6, 1, false))
			if it.Note != "" {
				p.add(sText(x+12, p.y+25, wrap(it.Note, w-24, 14)[0], 14, "w:line", 'l', false))
			}
			p.y += 60
		}
		if b.Text != "" {
			p.add(sRect(x, p.y, w, 44, "w:accent", "w:accent", 8, 2, false), sText(x+w/2, p.y+22, wrap(b.Text, w-16, 15)[0], 15, "w:on", 'm', true))
			p.y += 44
		}
		p.y += 32
	case "buttons":
		p.y += 24
		p.title(b, true)
		p.buttons(b.Items)
		p.y += 24
	case "footer":
		back := sRect(0, p.y, p.w, 0, "w:soft", "", 0, 2, false)
		p.add(back, sLine("w:line", 1, false, pt{0, p.y}, pt{p.w, p.y}))
		p.y += 24
		p.full(b.Title, 16, "w:ink", true, false)
		for _, it := range b.Items {
			p.full(it.Text, 14, linked(it, "w:accent", "w:muted"), false, false)
		}
		if b.Text != "" {
			p.y += 6
			p.full(b.Text, 13, "w:muted", false, false)
		}
		p.y += 24
		back.h = p.y - back.y
	}
}

func pageScene(page Page, phone bool) *scene {
	w, pad, low := desktopW, 80, 600
	if phone {
		w, pad, low = phoneW, 20, 700
	}
	back := sRect(0, 0, w, 0, "w:bg", "", 0, 2, false)
	items := []*shape{back}
	y := 0
	for _, b := range page.Blocks {
		p := &painter{w: w, y: y, pad: pad, phone: phone}
		p.block(b)
		items = append(items, p.items...)
		y += max(24, p.y-y)
	}
	back.h = max(y, low)
	return &scene{0, 0, w, back.h, items}
}

type part struct {
	sc   *scene
	x, y int
}

type caption struct {
	x, y int
	s    string
}

type sheet struct {
	w, h   int
	parts  []part
	titles []caption
}

func (s *Scheme) sheets() []*sheet {
	if s.Kind == "flow" {
		sc := flowScene(s)
		return []*sheet{{sc.w, sc.h, []part{{sc, 0, 0}}, nil}}
	}
	var out []*sheet
	for _, p := range s.Pages {
		big, small := pageScene(p, false), pageScene(p, true)
		sh := &sheet{desktopW + phoneW + 90, max(big.h, small.h) + 90, []part{{big, 30, 60}, {small, desktopW + 60, 60}}, nil}
		if p.Name != "" {
			sh.titles = []caption{{30, 32, p.Name}}
		}
		out = append(out, sh)
	}
	return out
}

// overview — один лист со всеми страницами.
func (s *Scheme) overview() *sheet {
	all := s.sheets()
	if len(all) == 1 {
		return all[0]
	}
	cols := ceil(math.Sqrt(float64(len(all))))
	out := &sheet{w: cols * all[0].w}
	for at := 0; at < len(all); at += cols {
		row, h := all[at:min(len(all), at+cols)], 0
		for c, sh := range row {
			x := c * sh.w
			for _, p := range sh.parts {
				out.parts = append(out.parts, part{p.sc, p.x + x, p.y + out.h})
			}
			name := ""
			if len(sh.titles) > 0 {
				name = sh.titles[0].s
			}
			out.titles = append(out.titles, caption{x + 30, out.h + 32, name})
			h = max(h, sh.h)
		}
		out.h += h
	}
	return out
}

// Width — логическая ширина рисунка.
func (s *Scheme) Width() int { return s.overview().w }
