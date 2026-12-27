// Package docfmt — файлы документов: Markdown, HTML, Word, текст и .stdoc с картинками и схемами.
//
// Порт backend/app/docs_shared и docs_io.py из Wed_Star_Typing_Version: документ из программы
// и с сайта выгружается одинаково.
package docfmt

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

type style uint8

const (
	stCode style = 1 << iota
	stB
	stU
	stHL
	stI
	stLink
)

type run struct {
	text string
	st   style
	url  string
}

type block struct {
	kind string // p, h1, h2, li, task, quote, row, table
	runs []run
	rows [][]string
}

var (
	rxH2     = regexp.MustCompile(`^##\s+`)
	rxH1     = regexp.MustCompile(`^#\s+`)
	rxTask   = regexp.MustCompile(`^\s*[-*+]\s+\[([ xXхХ])\]\s+`)
	rxLi     = regexp.MustCompile(`^\s*(?:[-*+•]|\d+[.)])\s+`)
	rxQuote  = regexp.MustCompile(`^>\s?`)
	rxRow    = regexp.MustCompile(`^\s*\|.*\|\s*$`)
	rxSep    = regexp.MustCompile(`^\s*\|(\s*:?-{2,}:?\s*\|)+\s*$`)
	rxNumLi  = regexp.MustCompile(`^\s*\d`)
	rxScheme = regexp.MustCompile(`(?i)^([a-z][a-z0-9+.-]*):`)
	rxSlug   = regexp.MustCompile(`[^\p{L}\p{N}_]+`)
	rxCode   = regexp.MustCompile("`([^`\n]+)`")
	rxU      = regexp.MustCompile(`<u>(.+?)</u>`)
	rxLink   = regexp.MustCompile(`\[([^\]\n]+)\]\(([^)\s]+)\)`)
)

func cells(line string) []string {
	out := strings.Split(strings.Trim(strings.TrimSpace(line), "|"), "|")
	for i := range out {
		out[i] = strings.TrimSpace(out[i])
	}
	return out
}

func blockOf(line string) (kind string, marker int) {
	if rxRow.MatchString(line) {
		return "row", 0
	}
	for _, b := range []struct {
		k  string
		rx *regexp.Regexp
	}{{"h2", rxH2}, {"h1", rxH1}, {"task", rxTask}, {"li", rxLi}, {"quote", rxQuote}} {
		if m := b.rx.FindString(line); m != "" {
			return b.k, len(m)
		}
	}
	return "p", 0
}

func taskDone(line string) bool {
	m := rxTask.FindStringSubmatch(line)
	return m != nil && m[1] != " "
}

func word(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r) }

type span struct {
	st           style
	a, ia, ib, b int
	url          string
}

// delimited ищет «mark…mark»: внутри с краёв нет пробелов. tight — одиночный знак, рядом с которым нет букв.
func delimited(r []rune, mark string, st style, tight bool) []span {
	m := []rune(mark)
	n := len(m)
	at := func(i int) bool { return i >= 0 && i+n <= len(r) && string(r[i:i+n]) == mark }
	edge := func(i int) bool { // за краем одиночного знака
		return i < 0 || i >= len(r) || !(word(r[i]) || r[i] == '*' && mark == "*")
	}
	solid := func(x rune) bool { return !unicode.IsSpace(x) && !(tight && mark == "*" && x == '*') }
	var out []span
	for i := 0; i < len(r); i++ {
		if !at(i) || i+n >= len(r) || !solid(r[i+n]) || tight && !edge(i-1) {
			continue
		}
		for j := i + n + 1; j+n <= len(r); j++ {
			if at(j) && solid(r[j-1]) && (!tight || edge(j+n)) {
				out = append(out, span{st, i, i + n, j, j + n, ""})
				i = j + n - 1
				break
			}
		}
	}
	return out
}

func spans(line string) []span {
	r := []rune(line)
	pos := make([]int, 0, len(line)+1) // байт → руна
	for i, c := range r {
		for range len(string(c)) {
			pos = append(pos, i)
		}
	}
	pos = append(pos, len(r))
	rx := func(re *regexp.Regexp, st style) []span {
		var out []span
		for _, m := range re.FindAllStringSubmatchIndex(line, -1) {
			s := span{st, pos[m[0]], pos[m[2]], pos[m[3]], pos[m[1]], ""}
			if st == stLink {
				s.url = line[m[4]:m[5]]
			}
			out = append(out, s)
		}
		return out
	}
	var out, code []span
	italic := append(delimited(r, "*", stI, true), delimited(r, "_", stI, true)...)
	sort.SliceStable(italic, func(i, j int) bool { return italic[i].a < italic[j].a })
	for _, group := range [][]span{rx(rxCode, stCode), delimited(r, "**", stB, false), rx(rxU, stU), delimited(r, "==", stHL, false), italic, rx(rxLink, stLink)} {
		end := 0
	next:
		for _, s := range group {
			for _, c := range code {
				if s.b > c.a && s.a < c.b {
					continue next
				}
			}
			if s.st == stI && s.a < end {
				continue
			}
			end = s.b
			out = append(out, s)
		}
		if len(group) > 0 && group[0].st == stCode {
			code = group
		}
	}
	return out
}

func runs(line string) []run {
	r := []rune(line)
	hidden, st, url := make([]bool, len(r)), make([]style, len(r)), make([]string, len(r))
	for _, s := range spans(line) {
		for k := s.a; k < s.b; k++ {
			hidden[k] = hidden[k] || k < s.ia || k >= s.ib
			st[k] |= s.st
			if s.st == stLink {
				url[k] = s.url
			}
		}
	}
	var out []run
	for k, c := range r {
		if hidden[k] {
			continue
		}
		if n := len(out); n > 0 && out[n-1].st == st[k] && out[n-1].url == url[k] {
			out[n-1].text += string(c)
		} else {
			out = append(out, run{string(c), st[k], url[k]})
		}
	}
	return out
}

func textOf(rs []run) string {
	s := ""
	for _, r := range rs {
		s += r.text
	}
	return s
}

func paragraph(line string) block {
	kind, n := blockOf(line)
	body := line[n:]
	switch kind {
	case "li":
		body = "• " + body
	case "task":
		if taskDone(line) {
			body = "☑ " + body
		} else {
			body = "☐ " + body
		}
	}
	return block{kind: kind, runs: runs(body)}
}

// Plain — текст без разметки.
func Plain(text string) string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		if kind, _ := blockOf(line); kind == "row" {
			if rxSep.MatchString(line) {
				continue
			}
			cs := cells(line)
			for i, c := range cs {
				cs[i] = textOf(runs(c))
			}
			out = append(out, strings.Join(cs, " │ "))
			continue
		}
		out = append(out, textOf(paragraph(line).runs))
	}
	return strings.Join(out, "\n")
}

// blocks — абзацы, где таблица идёт одним блоком.
func blocks(text string) []block {
	var out []block
	in := false
	for _, line := range strings.Split(text, "\n") {
		if kind, _ := blockOf(line); kind != "row" {
			in = false
			out = append(out, paragraph(line))
			continue
		}
		if !in {
			in = true
			out = append(out, block{kind: "table"})
		}
		if !rxSep.MatchString(line) {
			t := &out[len(out)-1]
			t.rows = append(t.rows, cells(line))
		}
	}
	keep := out[:0]
	for _, b := range out {
		if b.kind != "table" || len(b.rows) > 0 {
			keep = append(keep, b)
		}
	}
	return keep
}

// safeURL — обычный адрес, почта или место внутри страницы, но не javascript: и не data:.
func safeURL(u string) bool {
	m := rxScheme.FindStringSubmatch(strings.Map(func(r rune) rune {
		if r <= ' ' {
			return -1
		}
		return r
	}, u))
	if m == nil {
		return true
	}
	s := strings.ToLower(m[1])
	return s == "http" || s == "https" || s == "mailto"
}

func esc(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#x27;").Replace(s)
}

func runHTML(rs []run) string {
	out := ""
	for _, r := range rs {
		s := esc(r.text)
		for _, t := range []struct {
			st  style
			tag string
		}{{stCode, "code"}, {stB, "b"}, {stI, "i"}, {stU, "u"}, {stHL, "mark"}} {
			if r.st&t.st != 0 {
				s = "<" + t.tag + ">" + s + "</" + t.tag + ">"
			}
		}
		if r.url != "" && safeURL(r.url) {
			s = `<a href="` + esc(r.url) + `">` + s + "</a>"
		}
		out += s
	}
	return out
}

func toHTML(text string, toc bool) string {
	var out []string
	lines := strings.Split(text, "\n")
	used := map[string]bool{}
	type head struct{ level, slug, html string }
	var heads []head
	list := ""
	closeList := func() {
		if list == "ol" {
			out = append(out, "</ol>")
		} else if list != "" {
			out = append(out, "</ul>")
		}
		list = ""
	}
	for k := 0; k < len(lines); {
		line := lines[k]
		kind, n := blockOf(line)
		if kind == "row" {
			closeList()
			from := k
			for k < len(lines) && rxRow.MatchString(lines[k]) {
				k++
			}
			rows := lines[from:k]
			tag := "td"
			if len(rows) > 1 && rxSep.MatchString(rows[1]) {
				tag = "th"
			}
			s := "<table>"
			for _, r := range rows {
				if rxSep.MatchString(r) {
					continue
				}
				s += "<tr>"
				for _, c := range cells(r) {
					s += "<" + tag + ">" + runHTML(runs(c)) + "</" + tag + ">"
				}
				s += "</tr>"
				tag = "td"
			}
			out = append(out, s+"</table>")
			continue
		}
		k++
		rs := runs(line[n:])
		if kind == "li" || kind == "task" {
			want, open := "ul", "<ul>"
			if kind == "task" {
				want, open = "tasks", `<ul class="tasks">`
			} else if rxNumLi.MatchString(line) {
				want, open = "ol", "<ol>"
			}
			if list != want {
				closeList()
				out = append(out, open)
				list = want
			}
			inner := runHTML(rs)
			if kind == "task" {
				chk := ""
				if taskDone(line) {
					chk = " checked"
				}
				inner = `<input type="checkbox" disabled` + chk + "> " + inner
			}
			out = append(out, "<li>"+inner+"</li>")
			continue
		}
		closeList()
		inner := runHTML(rs)
		if inner == "" {
			inner = "&nbsp;"
		}
		switch kind {
		case "h1", "h2":
			base := strings.Trim(rxSlug.ReplaceAllString(strings.ToLower(textOf(rs)), "-"), "-")
			if base == "" {
				base = "h"
			}
			slug := base
			for i := 2; used[slug]; i++ {
				slug = fmt.Sprintf("%s-%d", base, i)
			}
			used[slug] = true
			heads = append(heads, head{kind[1:], slug, inner})
			out = append(out, "<"+kind+` id="`+slug+`">`+inner+"</"+kind+">")
		case "quote":
			out = append(out, "<blockquote>"+inner+"</blockquote>")
		default:
			out = append(out, "<p>"+inner+"</p>")
		}
	}
	closeList()
	if toc && len(heads) >= 3 {
		s := `<nav class="toc"><ul>`
		for _, h := range heads {
			s += `<li class="l` + h.level + `"><a href="#` + h.slug + `">` + h.html + "</a></li>"
		}
		out = append([]string{s + "</ul></nav>"}, out...)
	}
	return strings.Join(out, "\n")
}
