package textproc

import (
	"bytes"
	"compress/flate"
	"compress/zlib"
	"errors"
	"io"
	"strconv"
)

// Разбор структуры PDF без внешних зависимостей.

type (
	pdfName   string
	pdfStr    []byte
	pdfArr    []any
	pdfDict   map[pdfName]any
	pdfRef    struct{ n, g int }
	pdfOp     string
	pdfStream struct {
		d   pdfDict
		raw []byte
		ref pdfRef
	}
)

var (
	errPDF      = errors.New("invalid PDF")
	errPDFLimit = errors.New("PDF: decompressed size limit exceeded")
)

const (
	pdfMaxStream  = 32 << 20
	pdfMaxBudget  = 256 << 20
	pdfMaxObjects = 500_000
	pdfMaxPages   = 20_000
)

type pdfLexer struct {
	b     []byte
	i     int
	depth int
}

func pdfWS(c byte) bool {
	return c == 0 || c == 9 || c == 10 || c == 12 || c == 13 || c == 32
}

func pdfDelim(c byte) bool {
	switch c {
	case '(', ')', '<', '>', '[', ']', '{', '}', '/', '%':
		return true
	}
	return false
}

func (l *pdfLexer) skip() {
	for l.i < len(l.b) {
		c := l.b[l.i]
		if pdfWS(c) {
			l.i++
		} else if c == '%' {
			for l.i < len(l.b) && l.b[l.i] != '\n' && l.b[l.i] != '\r' {
				l.i++
			}
		} else {
			return
		}
	}
}

func (l *pdfLexer) word() string {
	s := l.i
	for l.i < len(l.b) && !pdfWS(l.b[l.i]) && !pdfDelim(l.b[l.i]) {
		l.i++
	}
	return string(l.b[s:l.i])
}

func pdfHex(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10
	}
	return -1
}

// obj читает объект; refs разрешает ссылки «n g R».
func (l *pdfLexer) obj(refs bool) (any, bool) {
	l.skip()
	if l.i >= len(l.b) {
		return nil, false
	}
	if l.depth > 64 {
		l.i = len(l.b)
		return nil, false
	}
	c := l.b[l.i]
	switch c {
	case '/':
		l.i++
		var out []byte
		for l.i < len(l.b) && !pdfWS(l.b[l.i]) && !pdfDelim(l.b[l.i]) {
			ch := l.b[l.i]
			if ch == '#' && l.i+2 < len(l.b) && pdfHex(l.b[l.i+1]) >= 0 && pdfHex(l.b[l.i+2]) >= 0 {
				ch = byte(pdfHex(l.b[l.i+1])<<4 | pdfHex(l.b[l.i+2]))
				l.i += 2
			}
			out = append(out, ch)
			l.i++
		}
		return pdfName(out), true
	case '(':
		return l.literal(), true
	case '<':
		if l.i+1 < len(l.b) && l.b[l.i+1] == '<' {
			l.i += 2
			l.depth++
			defer func() { l.depth-- }()
			d := pdfDict{}
			for {
				l.skip()
				if l.i >= len(l.b) {
					return d, true
				}
				if l.b[l.i] == '>' {
					l.i++
					if l.i < len(l.b) && l.b[l.i] == '>' {
						l.i++
					}
					return d, true
				}
				k, ok := l.obj(refs)
				if !ok {
					return d, true
				}
				name, isName := k.(pdfName)
				if !isName {
					if op, _ := k.(pdfOp); op == "endobj" || op == "stream" {
						return d, true
					}
					continue
				}
				v, ok := l.obj(refs)
				if !ok {
					return d, true
				}
				d[name] = v
			}
		}
		l.i++
		var out pdfStr
		hi := -1
		for l.i < len(l.b) && l.b[l.i] != '>' {
			if h := pdfHex(l.b[l.i]); h >= 0 {
				if hi < 0 {
					hi = h
				} else {
					out = append(out, byte(hi<<4|h))
					hi = -1
				}
			}
			l.i++
		}
		if hi >= 0 {
			out = append(out, byte(hi<<4))
		}
		l.i++
		return out, true
	case '[':
		l.i++
		l.depth++
		defer func() { l.depth-- }()
		a := pdfArr{}
		for {
			l.skip()
			if l.i >= len(l.b) {
				return a, true
			}
			if l.b[l.i] == ']' {
				l.i++
				return a, true
			}
			v, ok := l.obj(refs)
			if !ok {
				return a, true
			}
			a = append(a, v)
		}
	case ']', ')', '>', '{', '}':
		l.i++
		return pdfOp(string(c)), true
	}
	w := l.word()
	switch w {
	case "true":
		return true, true
	case "false":
		return false, true
	case "null":
		return nil, true
	}
	if c == '+' || c == '-' || c == '.' || c >= '0' && c <= '9' {
		f, err := strconv.ParseFloat(w, 64)
		if err != nil {
			return 0.0, true
		}
		if refs && c >= '0' && c <= '9' {
			save := l.i
			l.skip()
			if l.i < len(l.b) && l.b[l.i] >= '0' && l.b[l.i] <= '9' {
				g, err := strconv.Atoi(l.word())
				l.skip()
				if err == nil && l.i < len(l.b) && l.b[l.i] == 'R' && (l.i+1 == len(l.b) || pdfWS(l.b[l.i+1]) || pdfDelim(l.b[l.i+1])) {
					l.i++
					return pdfRef{int(f), g}, true
				}
			}
			l.i = save
		}
		return f, true
	}
	return pdfOp(w), true
}

func (l *pdfLexer) literal() pdfStr {
	l.i++
	var out pdfStr
	nest := 1
	for l.i < len(l.b) {
		c := l.b[l.i]
		l.i++
		switch c {
		case '(':
			nest++
		case ')':
			nest--
			if nest == 0 {
				return out
			}
		case '\\':
			if l.i >= len(l.b) {
				return out
			}
			e := l.b[l.i]
			l.i++
			switch e {
			case 'n':
				c = '\n'
			case 'r':
				c = '\r'
			case 't':
				c = '\t'
			case 'b':
				c = '\b'
			case 'f':
				c = '\f'
			case '\r':
				if l.i < len(l.b) && l.b[l.i] == '\n' {
					l.i++
				}
				continue
			case '\n':
				continue
			default:
				if e >= '0' && e <= '7' {
					v := int(e - '0')
					for k := 0; k < 2 && l.i < len(l.b) && l.b[l.i] >= '0' && l.b[l.i] <= '7'; k++ {
						v = v*8 + int(l.b[l.i]-'0')
						l.i++
					}
					c = byte(v)
				} else {
					c = e
				}
			}
		case '\r':
			if l.i < len(l.b) && l.b[l.i] == '\n' {
				l.i++
			}
			c = '\n'
		}
		out = append(out, c)
	}
	return out
}

type pdfEntry struct {
	off   int
	stm   int // объектный поток
	idx   int
	gen   int
	inStm bool
}

type pdfDoc struct {
	b       []byte
	xref    map[int]pdfEntry
	cache   map[int]any
	loading map[int]bool
	trailer pdfDict
	budget  int
	crypt   *pdfCrypt
	fonts   map[pdfRef]*pdfFont
	stms    map[int]*pdfObjStm
	ops     int
	over    bool
}

type pdfObjStm struct {
	data  []byte
	first int
	offs  []int
	nums  []int
}

func pdfOpen(b []byte) (*pdfDoc, error) {
	head := bytes.Index(b[:min(len(b), 1024)], []byte("%PDF-"))
	if head < 0 {
		return nil, errors.New("invalid pdf header")
	}
	d := &pdfDoc{b: b[head:], xref: map[int]pdfEntry{}, cache: map[int]any{}, loading: map[int]bool{},
		budget: pdfMaxBudget, fonts: map[pdfRef]*pdfFont{}, stms: map[int]*pdfObjStm{}, ops: 50_000_000}
	if !d.readXref() {
		d.rebuild()
	}
	if d.trailer == nil {
		return nil, errors.New("Cannot find Root object in pdf")
	}
	if enc := d.trailer["Encrypt"]; enc != nil {
		c, err := d.newCrypt(enc)
		if err != nil {
			return nil, err
		}
		d.crypt = c
		d.cache = map[int]any{}
		d.stms = map[int]*pdfObjStm{}
	}
	if d.dict(d.trailer["Root"]) == nil {
		if d.crypt != nil {
			return nil, errors.New("Cannot find Root object in pdf")
		}
		d.rebuild()
		if d.trailer == nil || d.dict(d.trailer["Root"]) == nil {
			return nil, errors.New("Cannot find Root object in pdf")
		}
	}
	return d, nil
}

func (d *pdfDoc) readXref() bool {
	k := bytes.LastIndex(d.b, []byte("startxref"))
	if k < 0 {
		return false
	}
	l := &pdfLexer{b: d.b, i: k + 9}
	v, _ := l.obj(false)
	off, ok := v.(float64)
	if !ok {
		return false
	}
	seen := map[int]bool{}
	queue := []int{int(off)}
	for len(queue) > 0 {
		at := queue[0]
		queue = queue[1:]
		if at <= 0 || at >= len(d.b) || seen[at] {
			continue
		}
		seen[at] = true
		t := d.xrefAt(at)
		if t == nil {
			if d.trailer == nil {
				return false
			}
			continue
		}
		if d.trailer == nil {
			d.trailer = t
		}
		if x, ok := t["XRefStm"].(float64); ok {
			queue = append(queue, int(x))
		}
		if p, ok := t["Prev"].(float64); ok {
			queue = append(queue, int(p))
		}
	}
	return d.trailer != nil && d.trailer["Root"] != nil && len(d.xref) > 0
}

func (d *pdfDoc) addEntry(n int, e pdfEntry) {
	if n < 0 || n > pdfMaxObjects {
		return
	}
	if _, ok := d.xref[n]; !ok {
		d.xref[n] = e
	}
}

func (d *pdfDoc) xrefAt(at int) pdfDict {
	l := &pdfLexer{b: d.b, i: at}
	l.skip()
	if bytes.HasPrefix(d.b[l.i:], []byte("xref")) {
		l.i += 4
		for {
			l.skip()
			if bytes.HasPrefix(d.b[l.i:], []byte("trailer")) {
				l.i += 7
				v, _ := l.obj(true)
				t, _ := v.(pdfDict)
				return t
			}
			s, e1 := strconv.Atoi(l.word())
			l.skip()
			n, e2 := strconv.Atoi(l.word())
			if e1 != nil || e2 != nil || n < 0 || n > pdfMaxObjects {
				return nil
			}
			for i := 0; i < n; i++ {
				l.skip()
				off, e1 := strconv.Atoi(l.word())
				l.skip()
				gen, _ := strconv.Atoi(l.word())
				l.skip()
				kind := l.word()
				if e1 != nil || kind == "" {
					return nil
				}
				if kind == "n" && off > 0 {
					d.addEntry(s+i, pdfEntry{off: off, gen: gen})
				}
			}
		}
	}
	_, v, _ := d.indirect(at)
	st, ok := v.(*pdfStream)
	if !ok || st.d["Type"] != pdfName("XRef") {
		return nil
	}
	data, err := d.decode(st)
	if err != nil {
		return nil
	}
	w := d.arr(st.d["W"])
	if len(w) < 3 {
		return nil
	}
	ws := [3]int{d.int(w[0]), d.int(w[1]), d.int(w[2])}
	size := 0
	for _, x := range ws {
		if x < 0 || x > 8 {
			return nil
		}
		size += x
	}
	if size == 0 {
		return nil
	}
	index := d.arr(st.d["Index"])
	if index == nil {
		index = pdfArr{0.0, st.d["Size"]}
	}
	pos := 0
	field := func(n int) int {
		v := 0
		for k := 0; k < n; k++ {
			v = v<<8 | int(data[pos])
			pos++
		}
		return v
	}
	for i := 0; i+1 < len(index); i += 2 {
		s, n := d.int(index[i]), d.int(index[i+1])
		for j := 0; j < n && pos+size <= len(data); j++ {
			t := 1
			if ws[0] > 0 {
				t = field(ws[0])
			}
			a, b := field(ws[1]), field(ws[2])
			switch t {
			case 1:
				d.addEntry(s+j, pdfEntry{off: a, gen: b})
			case 2:
				d.addEntry(s+j, pdfEntry{stm: a, idx: b, inStm: true})
			}
		}
	}
	return st.d
}

// rebuild восстанавливает таблицу объектов по заголовкам «n g obj».
func (d *pdfDoc) rebuild() {
	d.xref = map[int]pdfEntry{}
	d.cache = map[int]any{}
	d.stms = map[int]*pdfObjStm{}
	d.trailer = nil
	b := d.b
	for i := 0; ; {
		k := bytes.Index(b[i:], []byte("obj"))
		if k < 0 {
			break
		}
		at := i + k
		i = at + 3
		j := at
		back := func() (int, bool) {
			for j > 0 && pdfWS(b[j-1]) {
				j--
			}
			e := j
			for j > 0 && b[j-1] >= '0' && b[j-1] <= '9' {
				j--
			}
			if e == j || e-j > 9 {
				return 0, false
			}
			n, _ := strconv.Atoi(string(b[j:e]))
			return n, true
		}
		if j == 0 || !pdfWS(b[j-1]) {
			continue
		}
		g, ok1 := back()
		n, ok2 := back()
		if ok1 && ok2 && n <= pdfMaxObjects {
			d.xref[n] = pdfEntry{off: j, gen: g}
		}
	}
	if k := bytes.LastIndex(b, []byte("trailer")); k >= 0 {
		l := &pdfLexer{b: b, i: k + 7}
		if v, _ := l.obj(true); v != nil {
			if t, ok := v.(pdfDict); ok && t["Root"] != nil {
				d.trailer = t
			}
		}
	}
	nums := make([]int, 0, len(d.xref))
	for n := range d.xref {
		nums = append(nums, n)
	}
	var root any
	for _, n := range nums {
		e := d.xref[n]
		switch v := d.get(pdfRef{n, e.gen}).(type) {
		case *pdfStream:
			switch v.d["Type"] {
			case pdfName("XRef"):
				if d.trailer == nil && v.d["Root"] != nil {
					d.trailer = v.d
				}
			case pdfName("ObjStm"):
				if s := d.objStm(n); s != nil {
					for i, m := range s.nums {
						d.addEntry(m, pdfEntry{stm: n, idx: i, inStm: true})
					}
				}
			}
		case pdfDict:
			if v["Type"] == pdfName("Catalog") {
				root = pdfRef{n, e.gen}
			}
		}
	}
	if d.trailer == nil && root != nil {
		d.trailer = pdfDict{"Root": root}
	}
}

func (d *pdfDoc) indirect(at int) (pdfRef, any, bool) {
	l := &pdfLexer{b: d.b, i: at}
	l.skip()
	n, e1 := strconv.Atoi(l.word())
	l.skip()
	g, e2 := strconv.Atoi(l.word())
	l.skip()
	if e1 != nil || e2 != nil || l.word() != "obj" {
		return pdfRef{}, nil, false
	}
	ref := pdfRef{n, g}
	v, _ := l.obj(true)
	dict, ok := v.(pdfDict)
	if !ok {
		return ref, v, true
	}
	l.skip()
	if !bytes.HasPrefix(d.b[l.i:], []byte("stream")) {
		return ref, v, true
	}
	s := l.i + 6
	if s < len(d.b) && d.b[s] == '\r' {
		s++
	}
	if s < len(d.b) && d.b[s] == '\n' {
		s++
	}
	length := -1
	switch x := dict["Length"].(type) {
	case float64:
		length = int(x)
	case pdfRef:
		if f, ok := d.get(x).(float64); ok {
			length = int(f)
		}
	}
	end := s + length
	if length < 0 || end > len(d.b) || end < s || !bytes.HasPrefix(bytes.TrimLeft(d.b[end:min(len(d.b), end+16)], "\r\n \t"), []byte("endstream")) {
		k := bytes.Index(d.b[s:], []byte("endstream"))
		if k < 0 {
			end = len(d.b)
		} else {
			end = s + k
			if end > s && d.b[end-1] == '\n' {
				end--
			}
			if end > s && d.b[end-1] == '\r' {
				end--
			}
		}
	}
	return ref, &pdfStream{dict, d.b[s:end], ref}, true
}

func (d *pdfDoc) get(v any) any {
	for i := 0; i < 16; i++ {
		r, ok := v.(pdfRef)
		if !ok {
			return v
		}
		if c, ok := d.cache[r.n]; ok {
			v = c
			continue
		}
		if d.loading[r.n] {
			return nil
		}
		e, ok := d.xref[r.n]
		if !ok {
			return nil
		}
		d.loading[r.n] = true
		var out any
		if e.inStm {
			if s := d.objStm(e.stm); s != nil && e.idx >= 0 && e.idx < len(s.offs) {
				at := s.first + s.offs[e.idx]
				if at >= 0 && at < len(s.data) {
					l := &pdfLexer{b: s.data, i: at}
					out, _ = l.obj(true)
				}
			}
		} else if e.off > 0 && e.off < len(d.b) {
			ref, o, ok := d.indirect(e.off)
			if ok {
				out = o
				if d.crypt != nil {
					out = d.crypt.walk(out, ref)
				}
			}
		}
		delete(d.loading, r.n)
		d.cache[r.n] = out
		v = out
	}
	return nil
}

func (d *pdfDoc) objStm(n int) *pdfObjStm {
	if s, ok := d.stms[n]; ok {
		return s
	}
	d.stms[n] = nil
	e, ok := d.xref[n]
	if !ok || e.inStm {
		return nil
	}
	st, ok := d.get(pdfRef{n, e.gen}).(*pdfStream)
	if !ok {
		return nil
	}
	data, err := d.decode(st)
	if err != nil {
		return nil
	}
	cnt := d.int(st.d["N"])
	s := &pdfObjStm{data: data, first: d.int(st.d["First"])}
	l := &pdfLexer{b: data}
	for i := 0; i < cnt && i < pdfMaxObjects; i++ {
		a, ok1 := l.obj(false)
		b, ok2 := l.obj(false)
		fa, _ := a.(float64)
		fb, _ := b.(float64)
		if !ok1 || !ok2 {
			break
		}
		s.nums = append(s.nums, int(fa))
		s.offs = append(s.offs, int(fb))
	}
	d.stms[n] = s
	return s
}

func (d *pdfDoc) dict(v any) pdfDict {
	switch x := d.get(v).(type) {
	case pdfDict:
		return x
	case *pdfStream:
		return x.d
	}
	return nil
}

func (d *pdfDoc) arr(v any) pdfArr {
	a, _ := d.get(v).(pdfArr)
	return a
}

func (d *pdfDoc) num(v any) float64 {
	f, _ := d.get(v).(float64)
	return f
}

func (d *pdfDoc) int(v any) int {
	f := d.num(v)
	if f > 1<<40 || f < -(1<<40) {
		return 0
	}
	return int(f)
}

func (d *pdfDoc) name(v any) pdfName {
	n, _ := d.get(v).(pdfName)
	return n
}

func (d *pdfDoc) stream(v any) *pdfStream {
	s, _ := d.get(v).(*pdfStream)
	return s
}

func (d *pdfDoc) charge(n int) error {
	d.budget -= n
	if d.budget < 0 || n > pdfMaxStream {
		d.over = true
		return errPDFLimit
	}
	return nil
}

func (d *pdfDoc) decode(s *pdfStream) ([]byte, error) {
	data := s.raw
	if d.crypt != nil && s.d["Type"] != pdfName("XRef") {
		data = d.crypt.decrypt(data, s.ref, false)
	}
	var filters []pdfName
	switch f := d.get(s.d["Filter"]).(type) {
	case pdfName:
		filters = []pdfName{f}
	case pdfArr:
		for _, x := range f {
			filters = append(filters, d.name(x))
		}
	}
	if len(filters) > 8 {
		return nil, errPDF
	}
	parms := d.get(s.d["DecodeParms"])
	if parms == nil {
		parms = d.get(s.d["DP"])
	}
	if len(filters) == 0 {
		return data, d.charge(len(data))
	}
	for i, f := range filters {
		var p pdfDict
		switch x := parms.(type) {
		case pdfDict:
			p = x
		case pdfArr:
			if i < len(x) {
				p = d.dict(x[i])
			}
		}
		var err error
		switch f {
		case "FlateDecode", "Fl":
			data, err = d.inflate(data)
			if err == nil {
				data = d.predict(data, p)
			}
		case "LZWDecode", "LZW":
			early := 1
			if p != nil && p["EarlyChange"] != nil {
				early = d.int(p["EarlyChange"])
			}
			data, err = d.lzw(data, early)
			if err == nil {
				data = d.predict(data, p)
			}
		case "ASCIIHexDecode", "AHx":
			data = pdfAHx(data)
			err = d.charge(len(data))
		case "ASCII85Decode", "A85":
			data = pdfA85(data)
			err = d.charge(len(data))
		case "RunLengthDecode", "RL":
			data, err = d.rle(data)
		case "Crypt":
		default:
			return nil, errPDF
		}
		if err != nil {
			return nil, err
		}
	}
	return data, nil
}

func (d *pdfDoc) inflate(b []byte) ([]byte, error) {
	var r io.ReadCloser
	z, err := zlib.NewReader(bytes.NewReader(b))
	if err != nil {
		if len(b) < 2 {
			return nil, errPDF
		}
		r = flate.NewReader(bytes.NewReader(b[2:]))
	} else {
		r = z
	}
	defer r.Close()
	lim := min(pdfMaxStream, max(d.budget, 0))
	out, _ := io.ReadAll(io.LimitReader(r, int64(lim)+1))
	if len(out) > lim {
		d.over = true
		return nil, errPDFLimit
	}
	return out, d.charge(len(out))
}

func (d *pdfDoc) predict(b []byte, p pdfDict) []byte {
	if p == nil {
		return b
	}
	pred := d.int(p["Predictor"])
	if pred < 2 {
		return b
	}
	colors, bpc, cols := 1, 8, 1
	if v := d.int(p["Colors"]); v > 0 {
		colors = v
	}
	if v := d.int(p["BitsPerComponent"]); v > 0 {
		bpc = v
	}
	if v := d.int(p["Columns"]); v > 0 {
		cols = v
	}
	if colors > 32 || bpc > 16 || cols > 1<<20 {
		return b
	}
	bpp := max(1, colors*bpc/8)
	row := (colors*bpc*cols + 7) / 8
	if pred == 2 {
		if bpc != 8 {
			return b
		}
		out := append([]byte(nil), b...)
		for i := 0; i < len(out); i += row {
			for j := i + bpp; j < min(len(out), i+row); j++ {
				out[j] += out[j-bpp]
			}
		}
		return out
	}
	out := make([]byte, 0, len(b))
	prev := make([]byte, row)
	for i := 0; i+1 <= len(b); i += row + 1 {
		t := b[i]
		cur := make([]byte, row)
		n := copy(cur, b[i+1:])
		for j := 0; j < n; j++ {
			var a, c byte
			up := prev[j]
			if j >= bpp {
				a, c = cur[j-bpp], prev[j-bpp]
			}
			switch t {
			case 1:
				cur[j] += a
			case 2:
				cur[j] += up
			case 3:
				cur[j] += byte((int(a) + int(up)) / 2)
			case 4:
				pa, pb, pc := int(a), int(up), int(c)
				pp := pa + pb - pc
				da, db, dc := pdfAbs(pp-pa), pdfAbs(pp-pb), pdfAbs(pp-pc)
				switch {
				case da <= db && da <= dc:
					cur[j] += a
				case db <= dc:
					cur[j] += up
				default:
					cur[j] += c
				}
			}
		}
		out = append(out, cur[:n]...)
		prev = cur
	}
	return out
}

func pdfAbs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func pdfAHx(b []byte) []byte {
	out := make([]byte, 0, len(b)/2+1)
	hi := -1
	for _, c := range b {
		if c == '>' {
			break
		}
		h := pdfHex(c)
		if h < 0 {
			continue
		}
		if hi < 0 {
			hi = h
		} else {
			out = append(out, byte(hi<<4|h))
			hi = -1
		}
	}
	if hi >= 0 {
		out = append(out, byte(hi<<4))
	}
	return out
}

func pdfA85(b []byte) []byte {
	b = bytes.TrimPrefix(bytes.TrimLeft(b, " \r\n\t"), []byte("<~"))
	out := make([]byte, 0, len(b))
	var grp [5]uint32
	n := 0
	for _, c := range b {
		if c == '~' {
			break
		}
		if c == 'z' && n == 0 {
			out = append(out, 0, 0, 0, 0)
			continue
		}
		if c < '!' || c > 'u' {
			continue
		}
		grp[n] = uint32(c - '!')
		n++
		if n == 5 {
			var v uint32
			for _, g := range grp {
				v = v*85 + g
			}
			out = append(out, byte(v>>24), byte(v>>16), byte(v>>8), byte(v))
			n = 0
		}
	}
	if n > 1 {
		for i := n; i < 5; i++ {
			grp[i] = 84
		}
		var v uint32
		for _, g := range grp {
			v = v*85 + g
		}
		out = append(out, []byte{byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)}[:n-1]...)
	}
	return out
}

func (d *pdfDoc) rle(b []byte) ([]byte, error) {
	var out []byte
	for i := 0; i < len(b); {
		n := int(b[i])
		i++
		if n == 128 {
			break
		}
		if n < 128 {
			e := min(len(b), i+n+1)
			out = append(out, b[i:e]...)
			i = e
		} else if i < len(b) {
			out = append(out, bytes.Repeat(b[i:i+1], 257-n)...)
			i++
		}
		if len(out) > pdfMaxStream || len(out) > d.budget {
			d.over = true
			return nil, errPDFLimit
		}
	}
	return out, d.charge(len(out))
}

func (d *pdfDoc) lzw(b []byte, early int) ([]byte, error) {
	var out []byte
	table := make([][]byte, 258, 4096)
	for i := 0; i < 256; i++ {
		table[i] = []byte{byte(i)}
	}
	width, bits, acc := 9, 0, 0
	var prev []byte
	for _, c := range b {
		acc = acc<<8 | int(c)
		bits += 8
		for bits >= width {
			code := acc >> (bits - width) & (1<<width - 1)
			bits -= width
			acc &= 1<<bits - 1
			switch {
			case code == 256:
				table = table[:258]
				width, prev = 9, nil
				continue
			case code == 257:
				return out, d.charge(len(out))
			}
			var e []byte
			switch {
			case code < len(table):
				e = table[code]
			case code == len(table) && prev != nil:
				e = append(append([]byte(nil), prev...), prev[0])
			default:
				return out, d.charge(len(out))
			}
			out = append(out, e...)
			if len(out) > pdfMaxStream || len(out) > d.budget {
				d.over = true
				return nil, errPDFLimit
			}
			if prev != nil && len(table) < 4096 {
				table = append(table, append(append([]byte(nil), prev...), e[0]))
			}
			prev = e
			if len(table)+early >= 1<<width && width < 12 {
				width++
			}
		}
	}
	return out, d.charge(len(out))
}

type pdfPage struct {
	d   pdfDict
	res pdfDict
}

func (d *pdfDoc) pages() []pdfPage {
	root := d.dict(d.trailer["Root"])
	var out []pdfPage
	seen := map[int]bool{}
	var walk func(v any, res pdfDict, depth int)
	walk = func(v any, res pdfDict, depth int) {
		if depth > 64 || len(out) >= pdfMaxPages {
			return
		}
		if r, ok := v.(pdfRef); ok {
			if seen[r.n] {
				return
			}
			seen[r.n] = true
		}
		n := d.dict(v)
		if n == nil {
			return
		}
		if r := d.dict(n["Resources"]); r != nil {
			res = r
		}
		kids := d.arr(n["Kids"])
		if d.name(n["Type"]) == "Pages" || kids != nil && d.name(n["Type"]) != "Page" {
			for _, k := range kids {
				walk(k, res, depth+1)
			}
			return
		}
		out = append(out, pdfPage{n, res})
	}
	walk(root["Pages"], nil, 0)
	return out
}
