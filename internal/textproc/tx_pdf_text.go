package textproc

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"sync"
	"unicode/utf16"
	"unicode/utf8"
)

//go:embed tx_pdf_fonts.json.gz
var pdfFontsGz []byte

type pdfTables struct {
	Glyphs                   map[string]string
	Std, Win, Mac, Sym, Zapf string
	Core                     map[string]map[string]int
	std, win, mac, sym, zapf []rune
}

var (
	pdfTabOnce sync.Once
	pdfTab     pdfTables
)

func pdfFontTables() *pdfTables {
	pdfTabOnce.Do(func() {
		z, err := gzip.NewReader(bytes.NewReader(pdfFontsGz))
		if err != nil {
			panic(err)
		}
		defer z.Close()
		if err := json.NewDecoder(z).Decode(&pdfTab); err != nil {
			panic(err)
		}
		pdfTab.std, pdfTab.win, pdfTab.mac = []rune(pdfTab.Std), []rune(pdfTab.Win), []rune(pdfTab.Mac)
		pdfTab.sym, pdfTab.zapf = []rune(pdfTab.Sym), []rune(pdfTab.Zapf)
	})
	return &pdfTab
}

type pdfFont struct {
	two    bool
	uni    map[int]string
	enc    [256]string
	widths map[int]float64
	dw     float64
	scale  float64
	type3  bool
}

func pdfGlyph(name string) string {
	t := pdfFontTables()
	if s, ok := t.Glyphs[name]; ok {
		return s
	}
	if i := strings.IndexByte(name, '.'); i > 0 {
		return pdfGlyph(name[:i])
	}
	if strings.Contains(name, "_") {
		var b strings.Builder
		for _, p := range strings.Split(name, "_") {
			g := pdfGlyph(p)
			if g == "" {
				return ""
			}
			b.WriteString(g)
		}
		return b.String()
	}
	if strings.HasPrefix(name, "uni") && len(name) >= 7 && (len(name)-3)%4 == 0 {
		var u []uint16
		for i := 3; i < len(name); i += 4 {
			v, err := strconv.ParseUint(name[i:i+4], 16, 16)
			if err != nil {
				return ""
			}
			u = append(u, uint16(v))
		}
		return string(utf16.Decode(u))
	}
	if len(name) >= 5 && len(name) <= 7 && name[0] == 'u' {
		if v, err := strconv.ParseUint(name[1:], 16, 32); err == nil && utf8.ValidRune(rune(v)) {
			return string(rune(v))
		}
	}
	return ""
}

func (d *pdfDoc) font(v any) *pdfFont {
	ref, isRef := v.(pdfRef)
	if isRef {
		if f := d.fonts[ref]; f != nil {
			return f
		}
	}
	fd := d.dict(v)
	f := &pdfFont{widths: map[int]float64{}, dw: 500, scale: 0.001}
	if isRef {
		d.fonts[ref] = f
	}
	if fd == nil {
		for i := range f.enc {
			f.enc[i] = string(rune(i))
		}
		return f
	}
	sub := d.name(fd["Subtype"])
	base := string(d.name(fd["BaseFont"]))
	if i := strings.IndexByte(base, '+'); i == 6 {
		base = base[7:]
	}
	t := pdfFontTables()
	if st := d.stream(fd["ToUnicode"]); st != nil {
		if data, err := d.decode(st); err == nil {
			f.uni = pdfCMap(data)
		}
	}
	if sub == "Type0" {
		f.two = true
		f.dw = 1000
		if desc := d.arr(fd["DescendantFonts"]); len(desc) > 0 {
			cid := d.dict(desc[0])
			if cid["DW"] != nil {
				f.dw = d.num(cid["DW"])
			}
			w := d.arr(cid["W"])
			for i := 0; i+1 < len(w); {
				start := d.int(w[i])
				if list := d.arr(w[i+1]); list != nil {
					for j, x := range list {
						if len(f.widths) > 70000 {
							break
						}
						f.widths[start+j] = d.num(x)
					}
					i += 2
					continue
				}
				if i+2 >= len(w) {
					break
				}
				end, val := d.int(w[i+1]), d.num(w[i+2])
				for c := start; c <= end && c-start < 65536 && len(f.widths) <= 70000; c++ {
					f.widths[c] = val
				}
				i += 3
			}
		}
	} else {
		f.type3 = sub == "Type3"
		table := t.std
		switch {
		case base == "Symbol":
			table = t.sym
		case base == "ZapfDingbats":
			table = t.zapf
		case sub == "TrueType" || f.type3:
			table = t.win
		}
		named := func(n pdfName) {
			switch n {
			case "WinAnsiEncoding":
				table = t.win
			case "MacRomanEncoding", "MacExpertEncoding":
				table = t.mac
			case "StandardEncoding":
				table = t.std
			}
		}
		var diffs pdfArr
		switch e := d.get(fd["Encoding"]).(type) {
		case pdfName:
			named(e)
		case pdfDict:
			named(d.name(e["BaseEncoding"]))
			diffs = d.arr(e["Differences"])
		}
		for i := range f.enc {
			f.enc[i] = string(table[i])
		}
		code := 0
		for _, x := range diffs {
			switch y := d.get(x).(type) {
			case float64:
				code = int(y)
			case pdfName:
				if code >= 0 && code < 256 {
					if g := pdfGlyph(string(y)); g != "" {
						f.enc[code] = g
					}
				}
				code++
			}
		}
		if f.type3 {
			if m := d.arr(fd["FontMatrix"]); len(m) == 6 && d.num(m[0]) != 0 {
				f.scale = math.Abs(d.num(m[0]))
			}
			f.dw = 0.5 / f.scale
		}
		first := d.int(fd["FirstChar"])
		ws := d.arr(fd["Widths"])
		for i, x := range ws {
			f.widths[first+i] = d.num(x)
		}
		if desc := d.dict(fd["FontDescriptor"]); desc != nil && desc["MissingWidth"] != nil {
			f.dw = d.num(desc["MissingWidth"])
		}
		if len(ws) == 0 {
			core := t.Core[base]
			if core == nil {
				core = t.Core[pdfCoreAlias(base)]
			}
			if core != nil {
				for i := range f.enc {
					if w, ok := core[f.enc[i]]; ok {
						f.widths[i] = float64(w)
					}
				}
			}
		}
	}
	return f
}

func pdfCoreAlias(base string) string {
	b := strings.ToLower(base)
	bold := strings.Contains(b, "bold")
	switch {
	case strings.Contains(b, "courier") || strings.Contains(b, "mono"):
		return "Courier"
	case strings.Contains(b, "times") || strings.Contains(b, "serif") && !strings.Contains(b, "sans"):
		if bold {
			return "Times-Bold"
		}
		return "Times-Roman"
	case strings.Contains(b, "helvetica") || strings.Contains(b, "arial"):
		if bold {
			return "Helvetica-Bold"
		}
		return "Helvetica"
	}
	return ""
}

func pdfCode(s pdfStr) int {
	v := 0
	for _, c := range s[:min(len(s), 4)] {
		v = v<<8 | int(c)
	}
	return v
}

func pdfUTF16(s []byte) string {
	if len(s) == 1 {
		return string(rune(s[0]))
	}
	u := make([]uint16, len(s)/2)
	for i := range u {
		u[i] = uint16(s[2*i])<<8 | uint16(s[2*i+1])
	}
	return string(utf16.Decode(u))
}

func pdfCMap(data []byte) map[int]string {
	out := map[int]string{}
	l := &pdfLexer{b: data}
	mode := ""
	var args []any
	put := func(k int, v string) {
		if len(out) < 70000 && len(v) <= 64 {
			out[k] = v
		}
	}
	for {
		v, ok := l.obj(false)
		if !ok {
			break
		}
		if op, isOp := v.(pdfOp); isOp {
			switch op {
			case "beginbfchar", "beginbfrange":
				mode = string(op)
			case "endbfchar", "endbfrange":
				mode = ""
			}
			args = args[:0]
			continue
		}
		if mode == "" {
			continue
		}
		args = append(args, v)
		if mode == "beginbfchar" && len(args) == 2 {
			src, ok1 := args[0].(pdfStr)
			switch dst := args[1].(type) {
			case pdfStr:
				if ok1 {
					put(pdfCode(src), pdfUTF16(dst))
				}
			case pdfName:
				if g := pdfGlyph(string(dst)); ok1 && g != "" {
					put(pdfCode(src), g)
				}
			}
			args = args[:0]
		}
		if mode == "beginbfrange" && len(args) == 3 {
			lo, ok1 := args[0].(pdfStr)
			hi, ok2 := args[1].(pdfStr)
			if ok1 && ok2 {
				a, b := pdfCode(lo), pdfCode(hi)
				b = min(b, a+65535)
				switch dst := args[2].(type) {
				case pdfStr:
					buf := append([]byte(nil), dst...)
					for c := a; c <= b && len(buf) > 0; c++ {
						put(c, pdfUTF16(buf))
						for k := len(buf) - 1; k >= 0; k-- {
							buf[k]++
							if buf[k] != 0 {
								break
							}
						}
						if len(out) >= 70000 {
							break
						}
					}
				case pdfArr:
					for i, x := range dst {
						if s, ok := x.(pdfStr); ok && a+i <= b {
							put(a+i, pdfUTF16(s))
						}
					}
				}
			}
			args = args[:0]
		}
	}
	return out
}

type pdfMat [6]float64

var pdfIdent = pdfMat{1, 0, 0, 1, 0, 0}

func (m pdfMat) mul(n pdfMat) pdfMat {
	return pdfMat{
		m[0]*n[0] + m[1]*n[2], m[0]*n[1] + m[1]*n[3],
		m[2]*n[0] + m[3]*n[2], m[2]*n[1] + m[3]*n[3],
		m[4]*n[0] + m[5]*n[2] + n[4], m[4]*n[1] + m[5]*n[3] + n[5],
	}
}

type pdfGS struct {
	ctm                      pdfMat
	font                     *pdfFont
	size, tc, tw, th, tl, ts float64
}

type pdfText struct {
	d       *pdfDoc
	out     []byte
	gs      pdfGS
	stack   []pdfGS
	tm, tlm pdfMat
	// Конец предыдущего фрагмента в координатах страницы.
	have       bool
	px, py, ph float64
	dx, dy     float64
	forms      map[*pdfStream]bool
	depth      int
}

func (d *pdfDoc) pageText(p pdfPage) (text string) {
	defer func() {
		if recover() != nil {
			text = ""
		}
	}()
	var data []byte
	switch c := d.get(p.d["Contents"]).(type) {
	case *pdfStream:
		data, _ = d.decode(c)
	case pdfArr:
		var buf bytes.Buffer
		for _, x := range c {
			if st := d.stream(x); st != nil {
				b, err := d.decode(st)
				if err == errPDFLimit {
					return ""
				}
				buf.Write(b)
				buf.WriteByte('\n')
			}
		}
		data = buf.Bytes()
	}
	t := &pdfText{d: d, gs: pdfGS{ctm: pdfIdent, th: 1, size: 12}, tm: pdfIdent, tlm: pdfIdent, forms: map[*pdfStream]bool{}}
	t.run(data, p.res)
	return string(t.out)
}

func pdfF(a []any, i int) float64 {
	if i < 0 || i >= len(a) {
		return 0
	}
	f, _ := a[i].(float64)
	return f
}

func pdfM(a []any) pdfMat {
	var m pdfMat
	for i := range m {
		m[i] = pdfF(a, i)
	}
	return m
}

func (t *pdfText) move(x, y float64) {
	t.tlm = pdfMat{1, 0, 0, 1, x, y}.mul(t.tlm)
	t.tm = t.tlm
}

func (t *pdfText) run(data []byte, res pdfDict) {
	d := t.d
	fonts := d.dict(res["Font"])
	local := map[pdfName]*pdfFont{}
	l := &pdfLexer{b: data}
	var args []any
	for {
		v, ok := l.obj(false)
		if !ok {
			return
		}
		op, isOp := v.(pdfOp)
		if !isOp {
			if len(args) < 64 {
				args = append(args, v)
			}
			continue
		}
		d.ops--
		if d.ops < 0 || len(t.out) > 4<<20 {
			if d.ops < 0 {
				d.over = true
			}
			return
		}
		g := &t.gs
		switch op {
		case "q":
			if len(t.stack) < 256 {
				t.stack = append(t.stack, *g)
			}
		case "Q":
			if n := len(t.stack); n > 0 {
				t.gs = t.stack[n-1]
				t.stack = t.stack[:n-1]
			}
		case "cm":
			if len(args) == 6 {
				g.ctm = pdfM(args).mul(g.ctm)
			}
		case "BT":
			t.tm, t.tlm = pdfIdent, pdfIdent
		case "Tc":
			g.tc = pdfF(args, 0)
		case "Tw":
			g.tw = pdfF(args, 0)
		case "Tz":
			g.th = pdfF(args, 0) / 100
		case "TL":
			g.tl = pdfF(args, 0)
		case "Ts":
			g.ts = pdfF(args, 0)
		case "Tf":
			if len(args) == 2 {
				n, _ := args[0].(pdfName)
				f := local[n]
				if f == nil {
					f = d.font(fonts[n])
					local[n] = f
				}
				g.font, g.size = f, pdfF(args, 1)
			}
		case "Td":
			t.move(pdfF(args, 0), pdfF(args, 1))
		case "TD":
			g.tl = -pdfF(args, 1)
			t.move(pdfF(args, 0), pdfF(args, 1))
		case "Tm":
			if len(args) == 6 {
				t.tm = pdfM(args)
				t.tlm = t.tm
			}
		case "T*":
			t.move(0, -g.tl)
		case "Tj":
			if len(args) > 0 {
				s, _ := args[len(args)-1].(pdfStr)
				t.show(s)
			}
		case "'":
			t.move(0, -g.tl)
			if len(args) > 0 {
				s, _ := args[len(args)-1].(pdfStr)
				t.show(s)
			}
		case "\"":
			if len(args) == 3 {
				g.tw, g.tc = pdfF(args, 0), pdfF(args, 1)
				t.move(0, -g.tl)
				s, _ := args[2].(pdfStr)
				t.show(s)
			}
		case "TJ":
			if len(args) > 0 {
				a, _ := args[len(args)-1].(pdfArr)
				for _, x := range a {
					switch y := x.(type) {
					case pdfStr:
						t.show(y)
					case float64:
						t.advance(-y / 1000 * g.size * g.th)
					}
				}
			}
		case "Do":
			if len(args) > 0 {
				n, _ := args[0].(pdfName)
				t.form(d.stream(d.dict(res["XObject"])[n]), res)
			}
		case "BI":
			pdfSkipInline(l)
		}
		args = args[:0]
	}
}

func pdfSkipInline(l *pdfLexer) {
	for {
		v, ok := l.obj(false)
		if !ok {
			return
		}
		if v == pdfOp("ID") {
			break
		}
	}
	for i := l.i + 1; i+2 < len(l.b); i++ {
		if l.b[i] == 'E' && l.b[i+1] == 'I' && pdfWS(l.b[i-1]) && pdfWS(l.b[i+2]) {
			l.i = i + 2
			return
		}
	}
	l.i = len(l.b)
}

func (t *pdfText) form(st *pdfStream, parent pdfDict) {
	d := t.d
	if st == nil || d.name(st.d["Subtype"]) != "Form" || t.forms[st] || t.depth > 12 {
		return
	}
	data, err := d.decode(st)
	if err != nil {
		return
	}
	res := d.dict(st.d["Resources"])
	if res == nil {
		res = parent
	}
	saved, stack, tm, tlm := t.gs, t.stack, t.tm, t.tlm
	t.stack = nil
	if m := d.arr(st.d["Matrix"]); len(m) == 6 {
		var mm pdfMat
		for i := range mm {
			mm[i] = d.num(m[i])
		}
		t.gs.ctm = mm.mul(t.gs.ctm)
	}
	t.forms[st] = true
	t.depth++
	t.run(data, res)
	t.depth--
	delete(t.forms, st)
	t.gs, t.stack, t.tm, t.tlm = saved, stack, tm, tlm
}

func (t *pdfText) advance(x float64) {
	t.tm = pdfMat{1, 0, 0, 1, x, 0}.mul(t.tm)
}

func (t *pdfText) lastByte() byte {
	if len(t.out) == 0 {
		return '\n'
	}
	return t.out[len(t.out)-1]
}

func (t *pdfText) show(s pdfStr) {
	g := &t.gs
	f := g.font
	if f == nil || len(s) == 0 {
		return
	}
	m := pdfMat{1, 0, 0, 1, 0, g.ts}.mul(t.tm).mul(g.ctm)
	h := math.Abs(g.size) * math.Hypot(m[2], m[3])
	if h == 0 || math.IsNaN(h) || math.IsInf(h, 0) {
		h = 1
	}
	dx, dy := m[0], m[1]
	if n := math.Hypot(dx, dy); n > 0 {
		dx, dy = dx/n, dy/n
	} else {
		dx, dy = 1, 0
	}
	if g.size < 0 {
		dx, dy = -dx, -dy
	}
	x, y := m[4], m[5]
	var buf []byte
	step := 1
	if f.two {
		step = 2
	}
	adv := 0.0
	for i := 0; i+step <= len(s); i += step {
		code := int(s[i])
		if step == 2 {
			code = code<<8 | int(s[i+1])
		}
		u, ok := f.uni[code]
		if !ok && !f.two {
			u = f.enc[code]
		}
		buf = append(buf, u...)
		w, ok := f.widths[code]
		if !ok {
			w = f.dw
		}
		tx := w*f.scale*g.size + g.tc
		if step == 1 && code == 32 {
			tx += g.tw
		}
		adv += tx * g.th
	}
	if len(buf) > 0 && t.have {
		rx, ry := x-t.px, y-t.py
		along := rx*t.dx + ry*t.dy
		across := -rx*t.dy + ry*t.dx
		hh := min(h, t.ph)
		switch {
		case math.Abs(across) > hh*0.5 || along < -hh*2 && math.Abs(across) > hh*0.1:
			if t.lastByte() != '\n' {
				t.out = append(t.out, '\n')
			}
		case along > hh*0.12 || along < -hh*1.5:
			if lb := t.lastByte(); lb != ' ' && lb != '\n' && buf[0] != ' ' {
				t.out = append(t.out, ' ')
			}
		}
	}
	if len(buf) > 0 {
		t.out = append(t.out, buf...)
	}
	t.advance(adv)
	if len(buf) > 0 {
		e := pdfMat{1, 0, 0, 1, 0, g.ts}.mul(t.tm).mul(g.ctm)
		t.have, t.px, t.py, t.ph, t.dx, t.dy = true, e[4], e[5], h, dx, dy
	}
}
