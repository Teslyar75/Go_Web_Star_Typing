// Package termsim — учебные терминалы Linux, PowerShell и Docker с живым состоянием.
//
// Порт backend/app/lounge_sim из Wed_Star_Typing_Version. Команды меняют только стенд
// ученика: настоящих файлов, процессов и сети пакет не трогает.
package termsim

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
)

const (
	maxLine  = 500
	maxFile  = 100_000
	maxSteps = 3000
	maxNodes = 400
)

// shellError — ошибка команды: текст, код возврата и уже напечатанная часть.
type shellError struct {
	text    string
	code    int
	partial string
}

func (e *shellError) Error() string { return e.text }

func throw(code int, parts ...string) { panic(&shellError{text: strings.Join(parts, ""), code: code}) }

// catch выполняет f и возвращает ошибку команды; прочие паники идут дальше.
func catch(f func()) (err *shellError) {
	defer func() {
		if r := recover(); r != nil {
			e, ok := r.(*shellError)
			if !ok {
				panic(r)
			}
			err = e
		}
	}()
	f()
	return nil
}

var (
	rxAtom   = regexp.MustCompile(`\\.|\[(?:\\.|[^\]])*\]`)
	rxGroup  = regexp.MustCompile(`\)\s*[*+{]`)
	rxRepeat = regexp.MustCompile(`[*+]|\{\d*,\d*\}`)
)

var errRegex = errors.New("шаблон слишком сложный для тренажёра: не больше трёх повторов и без повтора групп")

func compileSafe(pattern, flags string) *regexp.Regexp {
	bare := rxAtom.ReplaceAllString(pattern, "x")
	if len([]rune(pattern)) > 200 || rxGroup.MatchString(bare) || len(rxRepeat.FindAllString(bare, -1)) > 3 {
		throw(2, errRegex.Error(), "\n")
	}
	if flags != "" {
		pattern = "(?" + flags + ")" + pattern
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		throw(2, "неверный шаблон: ", err.Error(), "\n")
	}
	return re
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

// lines делит текст как str.splitlines: без пустого хвоста.
func lines(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(strings.ReplaceAll(s, "\r\n", "\n"), "\n"), "\n")
}

func joinLines(ls []string) string {
	if len(ls) == 0 {
		return ""
	}
	return strings.Join(ls, "\n") + "\n"
}

func atoi(s string) int { n, _ := strconv.Atoi(s); return n }

func isDigits(s string) bool {
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return s != ""
}

func has(xs []string, x string) bool {
	for _, y := range xs {
		if x == y {
			return true
		}
	}
	return false
}

func hasAny(xs []string, want ...string) bool {
	for _, w := range want {
		if has(xs, w) {
			return true
		}
	}
	return false
}

func iif(c bool, a, b string) string {
	if c {
		return a
	}
	return b
}

func padL(s string, w int) string {
	if n := w - len([]rune(s)); n > 0 {
		return strings.Repeat(" ", n) + s
	}
	return s
}

func padR(s string, w int) string {
	if n := w - len([]rune(s)); n > 0 {
		return s + strings.Repeat(" ", n)
	}
	return s
}

// fnmatch — маска * ? [ ] без особого смысла «/».
func fnmatch(name, pattern string, fold bool) bool {
	var b strings.Builder
	b.WriteString("(?s")
	if fold {
		b.WriteString("i")
	}
	b.WriteString(")^")
	p := []rune(pattern)
	for i := 0; i < len(p); i++ {
		switch p[i] {
		case '*':
			b.WriteString(".*")
		case '?':
			b.WriteString(".")
		case '[':
			j := i + 1
			if j < len(p) && (p[j] == '!' || p[j] == '^') {
				j++
			}
			if j < len(p) && p[j] == ']' {
				j++
			}
			for j < len(p) && p[j] != ']' {
				j++
			}
			if j >= len(p) {
				b.WriteString(`\[`)
				continue
			}
			set := strings.ReplaceAll(string(p[i+1:j]), `\`, `\\`)
			if set[0] == '!' {
				set = "^" + set[1:]
			}
			b.WriteString("[" + strings.ReplaceAll(set, "[", `\[`) + "]")
			i = j
		default:
			b.WriteString(regexp.QuoteMeta(string(p[i])))
		}
	}
	re, err := regexp.Compile(b.String() + "$")
	return err == nil && re.MatchString(name)
}

// expand подставляет в замену группы \1 и целое совпадение \g<0>.
var rxTemplate = regexp.MustCompile(`\\(\d)|\\g<(\d+)>|\\n|\\t|\\(.)`)

func expand(tpl, src string, loc []int) string {
	return rxTemplate.ReplaceAllStringFunc(tpl, func(m string) string {
		g := rxTemplate.FindStringSubmatch(m)
		n := g[1] + g[2]
		switch {
		case n != "":
			k := atoi(n)
			if 2*k+1 >= len(loc) {
				throw(1, "sed: invalid group reference ", n, "\n")
			}
			if loc[2*k] < 0 {
				return ""
			}
			return src[loc[2*k]:loc[2*k+1]]
		case m == `\n`:
			return "\n"
		case m == `\t`:
			return "\t"
		}
		return g[3]
	})
}

func substitute(re *regexp.Regexp, src, tpl string, all bool) string {
	n := 1
	if all {
		n = -1
	}
	var b strings.Builder
	at := 0
	for _, loc := range re.FindAllStringSubmatchIndex(src, n) {
		b.WriteString(src[at:loc[0]])
		b.WriteString(expand(tpl, src, loc))
		at = loc[1]
	}
	return b.String() + src[at:]
}
