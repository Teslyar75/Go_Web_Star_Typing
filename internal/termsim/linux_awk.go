package termsim

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

// awk — подмножество: 'условие { print $1, $3 }', NR, NF и суммы в END.

var (
	rxAwkBlock = regexp.MustCompile(`([^{}]*)\{([^{}]*)\}`)
	rxAwkNum   = regexp.MustCompile(`^\d+(\.\d+)?$`)
	rxAwkName  = regexp.MustCompile(`^[\p{L}\p{N}_]+$`)
	rxAwkMath  = regexp.MustCompile(`(?s)^(.+?)\s*([*/+-])\s*(.+)$`)
	rxAwkCond  = regexp.MustCompile(`(?s)^(.+?)\s*(==|!=|>=|<=|>|<|~)\s*(.+)$`)
	rxAwkArg   = regexp.MustCompile(`(?:"[^"]*"|[^,"])+`)
	rxAwkBit   = regexp.MustCompile(`"[^"]*"|[^\s"]+(?:\s*[*/+-]\s*[^\s"]+)*`)
	rxAwkSet   = regexp.MustCompile(`(?s)^([\p{L}\p{N}_]+)\s*(\+=|=|\+\+)\s*(.*)$`)
)

type awkRow struct {
	cells []string
	n     int
	line  string
}

type awk struct {
	env map[string]any
	out []string
}

func awkNum(v any) float64 {
	if f, ok := v.(float64); ok {
		return f
	}
	return leadNum(v.(string))
}

func awkShow(v any) string {
	f, ok := v.(float64)
	if !ok {
		return v.(string)
	}
	if f == math.Trunc(f) && math.Abs(f) < 1e18 {
		return strconv.FormatInt(int64(f), 10)
	}
	return strconv.FormatFloat(f, 'g', 6, 64)
}

func (w *awk) atom(tok string, r awkRow, depth int) any {
	if depth > 50 {
		throw(2, "awk: слишком длинное выражение\n")
	}
	tok = strings.TrimSpace(tok)
	switch {
	case strings.HasPrefix(tok, `"`):
		return strings.TrimSuffix(tok[1:], `"`)
	case tok == "$0":
		return r.line
	case tok == "$NF":
		if len(r.cells) == 0 {
			return ""
		}
		return r.cells[len(r.cells)-1]
	case strings.HasPrefix(tok, "$") && isDigits(tok[1:]):
		if k := atoi(tok[1:]); k <= len(r.cells) {
			return r.cells[k-1]
		}
		return ""
	case tok == "NR":
		return float64(r.n)
	case tok == "NF":
		return float64(len(r.cells))
	case rxAwkNum.MatchString(tok):
		return leadNum(tok)
	case rxAwkName.MatchString(tok):
		if v, ok := w.env[tok]; ok {
			return v
		}
		return 0.0
	}
	m := rxAwkMath.FindStringSubmatch(tok)
	if m == nil {
		throw(2, "awk: в тренажёре не поддерживается: ", tok, "\n")
	}
	x, y := awkNum(w.atom(m[1], r, depth+1)), awkNum(w.atom(m[3], r, depth+1))
	switch m[2] {
	case "*":
		return x * y
	case "+":
		return x + y
	case "-":
		return x - y
	}
	if y == 0 {
		throw(2, "awk: division by zero\n")
	}
	return x / y
}

func (w *awk) cond(c string, r awkRow) bool {
	for _, part := range strings.Split(c, "&&") {
		part = strings.TrimSpace(part)
		if strings.HasPrefix(part, "/") {
			if !compileSafe(strings.Trim(part, "/"), "").MatchString(clip(r.line, maxLine)) {
				return false
			}
			continue
		}
		m := rxAwkCond.FindStringSubmatch(part)
		if m == nil {
			throw(2, "awk: непонятное условие: ", part, "\n")
		}
		x := w.atom(m[1], r, 0)
		if m[2] == "~" {
			if !compileSafe(strings.Trim(m[3], `/"`), "").MatchString(clip(awkShow(x), maxLine)) {
				return false
			}
			continue
		}
		y := w.atom(m[3], r, 0)
		c := 0
		if strings.HasPrefix(m[3], `"`) {
			c = strings.Compare(awkShow(x), awkShow(y))
		} else if a, b := awkNum(x), awkNum(y); a < b {
			c = -1
		} else if a > b {
			c = 1
		}
		if !map[string]bool{"==": c == 0, "!=": c != 0, ">": c > 0, "<": c < 0, ">=": c >= 0, "<=": c <= 0}[m[2]] {
			return false
		}
	}
	return true
}

func (w *awk) act(body string, r awkRow) {
	for _, st := range strings.Split(body, ";") {
		if st = strings.TrimSpace(st); st == "" {
			continue
		}
		if strings.HasPrefix(st, "print") {
			args := rxAwkArg.FindAllString(st[5:], -1)
			if len(args) == 0 {
				args = []string{"$0"}
			}
			row := make([]string, len(args))
			for i, a := range args {
				for _, b := range rxAwkBit.FindAllString(a, -1) {
					row[i] += awkShow(w.atom(b, r, 0))
				}
			}
			w.out = append(w.out, strings.Join(row, " "))
			continue
		}
		m := rxAwkSet.FindStringSubmatch(st)
		if m == nil {
			throw(2, "awk: в тренажёре не поддерживается: ", st, "\n")
		}
		old := 0.0
		if v, ok := w.env[m[1]]; ok {
			old = awkNum(v)
		}
		switch m[2] {
		case "++":
			w.env[m[1]] = old + 1
		case "+=":
			w.env[m[1]] = old + awkNum(w.atom(m[3], r, 0))
		default:
			w.env[m[1]] = w.atom(m[3], r, 0)
		}
	}
}

func (s *Linux) awk(a []string, in *string) string {
	o := parseOpts(a, "F")
	if len(o.rest) == 0 {
		throw(2, "usage: awk [-F разделитель] 'условие { print $1 }' файл\n")
	}
	prog := strings.TrimSpace(o.rest[0])
	rows := lines(s.input(o.rest[1:], in, "awk"))
	var blocks [][2]string
	for _, m := range rxAwkBlock.FindAllStringSubmatch(prog, -1) {
		blocks = append(blocks, [2]string{strings.TrimSpace(m[1]), m[2]})
	}
	if len(blocks) == 0 {
		blocks = [][2]string{{prog, "print $0"}}
	}
	w := &awk{env: map[string]any{}}
	edge := func(name string, r awkRow) {
		for _, b := range blocks {
			if b[0] == name {
				w.act(b[1], r)
			}
		}
	}
	edge("BEGIN", awkRow{})
	var r awkRow
	for i, ln := range rows {
		r = awkRow{fields(ln, o, "F"), i + 1, ln}
		for _, b := range blocks {
			if b[0] != "BEGIN" && b[0] != "END" && (b[0] == "" || w.cond(b[0], r)) {
				w.act(b[1], r)
			}
		}
	}
	edge("END", r)
	return joinLines(w.out)
}
