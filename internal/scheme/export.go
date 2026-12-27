package scheme

import (
	"archive/zip"
	"bytes"
	_ "embed"
	"fmt"
	"html"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"
)

func (s *Scheme) palette() map[string]string {
	out := map[string]string{}
	for k, v := range data.Light {
		out[k] = v
	}
	accent := s.Accent
	if accent == "" {
		accent = "blue"
	}
	out["w:accent"] = out["s:"+accent]
	return out
}

// escape — как html.escape в Python: апостроф записывается &#x27;.
func escape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#x27;").Replace(s)
}

func trim(f float64) string { return strconv.FormatFloat(f, 'g', 6, 64) }

// SVG собирается из проверенных данных: надписи экранированы, ссылок и скриптов нет.
func (s *Scheme) SVG() string { return s.svg(s.overview()) }

func (s *Scheme) svg(sh *sheet) string {
	pal := s.palette()
	out := []string{fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d" font-family="'Roboto Mono',Consolas,monospace">`, sh.w, sh.h, sh.w, sh.h),
		`<rect width="100%" height="100%" fill="` + pal["paper"] + `"/>`}
	paint := func(it *shape) string {
		fill := pal[it.fill]
		if fill == "" {
			fill = "none"
		}
		p := ` fill="` + fill + `"`
		if it.stroke != "" {
			p += fmt.Sprintf(` stroke="%s" stroke-width="%d" stroke-linejoin="round"`, pal[it.stroke], it.sw)
		}
		if it.dash {
			p += ` stroke-dasharray="8 6"`
		}
		return p
	}
	text := func(x, y int, t string, size int, color string, a byte, bold bool) string {
		ta, w := "start", ""
		if a == 'm' {
			ta = "middle"
		}
		if bold {
			w = ` font-weight="700"`
		}
		return fmt.Sprintf(`<text x="%d" y="%d" font-size="%d" fill="%s" text-anchor="%s"%s xml:space="preserve">%s</text>`,
			x, rnd(float64(y)+float64(size)*0.35), size, color, ta, w, escape(t))
	}
	for _, p := range sh.parts {
		out = append(out, fmt.Sprintf(`<g transform="translate(%d %d)">`, p.x-p.sc.x, p.y-p.sc.y))
		for _, it := range p.sc.items {
			switch it.k {
			case "text":
				out = append(out, text(it.x, it.y, it.s, it.size, pal[it.fill], it.anchor, it.bold))
			case "rect":
				out = append(out, fmt.Sprintf(`<rect x="%d" y="%d" width="%d" height="%d" rx="%d"%s/>`, it.x, it.y, it.w, it.h, it.r, paint(it)))
			case "ellipse":
				rx, ry := float64(it.w)/2, float64(it.h)/2
				out = append(out, fmt.Sprintf(`<ellipse cx="%s" cy="%s" rx="%s" ry="%s"%s/>`, trim(float64(it.x)+rx), trim(float64(it.y)+ry), trim(rx), trim(ry), paint(it)))
			default:
				pts := make([]string, len(it.pts))
				for i, q := range it.pts {
					pts[i] = fmt.Sprintf("%d,%d", q[0], q[1])
				}
				tag := "polyline"
				if it.k == "poly" {
					tag = "polygon"
				}
				out = append(out, fmt.Sprintf(`<%s points="%s"%s/>`, tag, strings.Join(pts, " "), paint(it)))
			}
		}
		out = append(out, "</g>")
	}
	for _, t := range sh.titles {
		out = append(out, text(t.x, t.y, t.s, 24, pal["ink"], 'l', true))
	}
	return strings.Join(append(out, "</svg>"), "\n")
}

// ─── PNG ───

//go:embed font.ttf
var fontRaw []byte

var (
	fontOnce sync.Once
	fontFace *opentype.Font
	fontMu   sync.Mutex
	faces    = map[int]font.Face{}
)

func face(px int) font.Face {
	fontOnce.Do(func() {
		f, err := opentype.Parse(fontRaw)
		if err != nil {
			panic(err)
		}
		fontFace = f
	})
	if f := faces[px]; f != nil {
		return f
	}
	if len(faces) > 40 {
		clear(faces)
	}
	f, err := opentype.NewFace(fontFace, &opentype.FaceOptions{Size: float64(px), DPI: 72, Hinting: font.HintingNone})
	if err != nil {
		panic(err)
	}
	faces[px] = f
	return f
}

type fpt [2]float64

type canvas struct {
	img *image.RGBA
	k   float64
}

func hex(s string) color.RGBA {
	n, _ := strconv.ParseUint(strings.TrimPrefix(s, "#"), 16, 32)
	return color.RGBA{uint8(n >> 16), uint8(n >> 8), uint8(n), 255}
}

// fill закрашивает многоугольники со сглаживанием; растеризатор берёт только нужный участок.
func (c *canvas) fill(col color.RGBA, shapes ...[]fpt) {
	x1, y1, x2, y2 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, s := range shapes {
		for _, p := range s {
			x1, y1, x2, y2 = math.Min(x1, p[0]), math.Min(y1, p[1]), math.Max(x2, p[0]), math.Max(y2, p[1])
		}
	}
	r := image.Rect(int(math.Floor(x1)), int(math.Floor(y1)), int(math.Ceil(x2))+1, int(math.Ceil(y2))+1)
	if r.Empty() || r.Intersect(c.img.Rect).Empty() {
		return
	}
	z := vector.NewRasterizer(r.Dx(), r.Dy())
	z.DrawOp = draw.Over
	for _, s := range shapes {
		for i, p := range s {
			x, y := float32(p[0]-float64(r.Min.X)), float32(p[1]-float64(r.Min.Y))
			if i == 0 {
				z.MoveTo(x, y)
			} else {
				z.LineTo(x, y)
			}
		}
		z.ClosePath()
	}
	z.Draw(c.img, r, image.NewUniform(col), image.Point{})
}

func circle(c fpt, rx, ry float64) []fpt {
	n := 12 + int(math.Max(rx, ry)/2)
	out := make([]fpt, n)
	for i := range out {
		s, co := math.Sincos(2 * math.Pi * float64(i) / float64(n))
		out[i] = fpt{c[0] + rx*co, c[1] + ry*s}
	}
	return out
}

func (c *canvas) stroke(col color.RGBA, w float64, pts []fpt, round bool) {
	for i := 0; i+1 < len(pts); i++ {
		a, b := pts[i], pts[i+1]
		dx, dy := b[0]-a[0], b[1]-a[1]
		d := math.Hypot(dx, dy)
		if d == 0 {
			continue
		}
		nx, ny := -dy/d*w/2, dx/d*w/2
		c.fill(col, []fpt{{a[0] + nx, a[1] + ny}, {b[0] + nx, b[1] + ny}, {b[0] - nx, b[1] - ny}, {a[0] - nx, a[1] - ny}})
		if round && i > 0 {
			c.fill(col, circle(a, w/2, w/2))
		}
	}
}

func (c *canvas) dashed(col color.RGBA, w float64, pts []fpt) {
	on, off := 8*c.k, 6*c.k
	for i := 0; i+1 < len(pts); i++ {
		a, b := pts[i], pts[i+1]
		d := math.Hypot(b[0]-a[0], b[1]-a[1])
		at := func(t float64) fpt { return fpt{a[0] + (b[0]-a[0])*t/d, a[1] + (b[1]-a[1])*t/d} }
		for t := 0.0; t < d; t += on + off {
			c.stroke(col, w, []fpt{at(t), at(math.Min(d, t+on))}, false)
		}
	}
}

func roundRect(x1, y1, x2, y2, r float64) []fpt {
	r = math.Min(r, math.Min(x2-x1, y2-y1)/2)
	if r <= 0.5 {
		return []fpt{{x1, y1}, {x2, y1}, {x2, y2}, {x1, y2}}
	}
	var out []fpt
	for q, c := range []fpt{{x2 - r, y2 - r}, {x1 + r, y2 - r}, {x1 + r, y1 + r}, {x2 - r, y1 + r}} {
		n := 4 + int(r/2)
		for i := 0; i <= n; i++ {
			s, co := math.Sincos(math.Pi / 2 * (float64(q) + float64(i)/float64(n)))
			out = append(out, fpt{c[0] + r*co, c[1] + r*s})
		}
	}
	return out
}

func closed(p []fpt) []fpt { return append(append([]fpt{}, p...), p[0], p[1]) }

func (c *canvas) text(x, y float64, s string, size int, col color.RGBA, a byte, bold bool) {
	px := rnd(float64(size) * c.k)
	if px < 3 {
		return
	}
	f := face(px)
	m := f.Metrics()
	d := &font.Drawer{Dst: c.img, Src: image.NewUniform(col), Face: f}
	x, y = x*c.k, y*c.k+float64(m.Ascent-m.Descent)/128
	if a == 'm' {
		x -= float64(d.MeasureString(s)) / 128
	}
	for i := 0.0; ; i += math.Max(0.4, float64(px)/40) { // жирное начертание — повтор со сдвигом
		d.Dot = fixed.Point26_6{X: fixed.Int26_6((x + i) * 64), Y: fixed.Int26_6(y * 64)}
		d.DrawString(s)
		if !bold || i > float64(px)/24 {
			return
		}
	}
}

const maxPixels = 6_000_000

// PNG рисует схему на белом и возвращает файл с логическим размером.
func (s *Scheme) PNG() (raw []byte, w, h int, err error) {
	sh := s.overview()
	pal := s.palette()
	k := math.Min(2, math.Sqrt(maxPixels/math.Max(1, float64(sh.w)*float64(sh.h))))
	c := &canvas{image.NewRGBA(image.Rect(0, 0, max(1, rnd(float64(sh.w)*k)), max(1, rnd(float64(sh.h)*k)))), k}
	draw.Draw(c.img, c.img.Rect, image.NewUniform(hex(pal["paper"])), image.Point{}, draw.Src)
	fontMu.Lock()
	defer fontMu.Unlock()
	for _, p := range sh.parts {
		ox, oy := float64(p.x-p.sc.x), float64(p.y-p.sc.y)
		for _, it := range p.sc.items {
			sw := math.Max(1, float64(it.sw)*k)
			fill, line := pal[it.fill], pal[it.stroke]
			switch it.k {
			case "text":
				c.text(float64(it.x)+ox, float64(it.y)+oy, it.s, it.size, hex(fill), it.anchor, it.bold)
				continue
			case "rect", "ellipse":
				x1, y1, x2, y2 := (float64(it.x)+ox)*k, (float64(it.y)+oy)*k, (float64(it.x+it.w)+ox)*k, (float64(it.y+it.h)+oy)*k
				if x2 <= x1 || y2 <= y1 {
					continue
				}
				outer := roundRect(x1, y1, x2, y2, float64(it.r)*k)
				if it.k == "ellipse" {
					outer = circle(fpt{(x1 + x2) / 2, (y1 + y2) / 2}, (x2-x1)/2, (y2-y1)/2)
				}
				if fill != "" {
					c.fill(hex(fill), outer)
				}
				if line != "" && it.dash {
					c.dashed(hex(line), sw, append(outer, outer[0]))
				} else if line != "" {
					c.stroke(hex(line), sw, closed(outer), true)
				}
				continue
			}
			pts := make([]fpt, len(it.pts))
			for i, q := range it.pts {
				pts[i] = fpt{(float64(q[0]) + ox) * k, (float64(q[1]) + oy) * k}
			}
			switch {
			case it.k == "poly":
				c.fill(hex(fill), pts)
				if line != "" {
					c.stroke(hex(line), sw, closed(pts), true)
				}
			case it.dash:
				c.dashed(hex(line), sw, pts)
			default:
				c.stroke(hex(line), sw, pts, true)
			}
		}
	}
	for _, t := range sh.titles {
		c.text(float64(t.x), float64(t.y), t.s, 24, hex(pal["ink"]), 'l', true)
	}
	var out bytes.Buffer
	err = png.Encode(&out, c.img)
	return out.Bytes(), sh.w, sh.h, err
}

// ─── HTML-страницы ───

// Site собирает архив с HTML-страницами и общим style.css: с этого можно начать настоящий сайт.
func (s *Scheme) Site() ([]byte, error) {
	names := map[string]string{}
	for i, p := range s.Pages {
		if names[p.ID] = "index.html"; i > 0 {
			names[p.ID] = fmt.Sprintf("page-%d.html", i+1)
		}
	}
	esc := escape
	br := func(t string) string { return strings.ReplaceAll(esc(t), "\n", "<br>") }
	link := func(it Item, cls string) string {
		href := names[it.To]
		if href == "" {
			href = "#"
		}
		return "<a" + cls + ` href="` + href + `">` + esc(it.Text) + "</a>"
	}
	links := func(b Block, cls string) string {
		out := ""
		for _, it := range b.Items {
			out += link(it, cls)
		}
		return out
	}
	block := func(b Block) string {
		head, nav, btns := "", "<nav>"+links(b, "")+"</nav>", `<div class="btns">`+links(b, ` class="btn"`)+"</div>"
		if b.Title != "" {
			head = "<h2>" + esc(b.Title) + "</h2>"
		}
		body := ""
		switch b.Type {
		case "header":
			return `<header><div class="wrap"><strong>` + esc(b.Title) + "</strong>" + nav + "</div></header>"
		case "menu":
			return `<div class="menu"><div class="wrap">` + nav + "</div></div>"
		case "hero":
			if len(b.Items) == 0 {
				btns = ""
			}
			return `<div class="hero"><div class="wrap"><h1>` + esc(b.Title) + "</h1><p>" + br(b.Text) + "</p>" + btns + "</div></div>"
		case "footer":
			return `<footer><div class="wrap"><b>` + esc(b.Title) + "</b>" + nav + "<p>" + br(b.Text) + "</p></div></footer>"
		case "image":
			body = `<div class="photo">` + esc(b.Title) + `</div><p class="center">` + br(b.Text) + "</p>"
		case "cards":
			cards := ""
			for _, it := range b.Items {
				open, shut := `<div class="card">`, "</div>"
				if it.To != "" {
					open, shut = `<a class="card" href="`+names[it.To]+`">`, "</a>"
				}
				cards += open + "<b>" + esc(it.Text) + "</b><p>" + br(it.Note) + "</p>" + shut
			}
			body = `<div class="center">` + head + "<p>" + br(b.Text) + `</p></div><div class="cards">` + cards + "</div>"
		case "form":
			fields := ""
			for _, it := range b.Items {
				fields += "<label>" + esc(it.Text) + `<input placeholder="` + esc(it.Note) + `"></label>`
			}
			if b.Text != "" {
				fields += `<button class="btn" type="button">` + esc(b.Text) + "</button>"
			}
			body = `<div class="center">` + head + "</div><form>" + fields + "</form>"
		case "buttons":
			body = `<div class="center">` + head + "</div>" + btns
		default:
			body = head + "<p>" + br(b.Text) + "</p>"
		}
		return `<section><div class="wrap">` + body + "</div></section>"
	}
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	write := func(name, body string) error {
		w, err := z.Create(name)
		if err == nil {
			_, err = w.Write([]byte(body))
		}
		return err
	}
	if err := write("style.css", strings.Replace(data.CSS, "%s", s.palette()["w:accent"], 1)); err != nil {
		return nil, err
	}
	for _, p := range s.Pages {
		parts := make([]string, len(p.Blocks))
		for i, b := range p.Blocks {
			parts[i] = block(b)
		}
		if err := write(names[p.ID], "<!doctype html>\n<html>\n<head>\n<meta charset=\"utf-8\">\n<meta name=\"viewport\" content=\"width=device-width,initial-scale=1\">\n<title>"+
			html.EscapeString(p.Name)+"</title>\n<link rel=\"stylesheet\" href=\"style.css\">\n</head>\n<body>\n"+strings.Join(parts, "\n")+"\n</body>\n</html>\n"); err != nil {
			return nil, err
		}
	}
	err := z.Close()
	return buf.Bytes(), err
}
