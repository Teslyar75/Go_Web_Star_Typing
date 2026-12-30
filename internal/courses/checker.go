package courses

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Result — итог запуска стенда.
type Result struct {
	Output  string `json:"output"`
	Error   string `json:"error"`
	OK      bool   `json:"ok"`
	Message string `json:"message"`
	Image   string `json:"image"`
}

// MaxCode — предел длины решения.
const MaxCode = 20000

var spaces = regexp.MustCompile(`\s+`)

func normAnswer(s string) string {
	s = strings.TrimRight(strings.TrimSpace(s), ";")
	s = strings.NewReplacer("'", `"`, "“", `"`, "”", `"`).Replace(s)
	return strings.ToLower(spaces.ReplaceAllString(s, ""))
}

// CheckChoice проверяет вариант теста.
func (it *Item) CheckChoice(n int) bool { return it.Kind == "quiz" && n == it.Right }

// CheckText проверяет короткий ответ: пробелы и вид кавычек значения не имеют.
func (it *Item) CheckText(s string) bool {
	s = normAnswer(s)
	for _, a := range it.Accept {
		if normAnswer(a) == s {
			return true
		}
	}
	return false
}

var comments = map[string]*regexp.Regexp{
	"python": regexp.MustCompile(`#[^\n]*`), "sql": regexp.MustCompile(`--[^\n]*`),
	"net": regexp.MustCompile(`#[^\n]*`), "html": regexp.MustCompile(`(?s)<!--.*?-->`), "css": regexp.MustCompile(`(?s)/\*.*?\*/`),
	"js": regexp.MustCompile("(?s)/\\*.*?\\*/|(^|[^:\"'`])//[^\\n]*"), "": regexp.MustCompile(`//[^\n]*`),
}

func bareCode(code, lang string) string {
	rx := comments[lang]
	if rx == nil {
		rx = comments[""]
	}
	if lang == "js" {
		return rx.ReplaceAllString(code, "$1")
	}
	return rx.ReplaceAllString(code, "")
}

// Rules проверяет %%require и %%forbid; возвращает замечание или пустую строку.
func (it *Item) Rules(code, lang string) string {
	bare, flags := bareCode(code, lang), "(?s)"
	if lang == "sql" {
		flags = "(?is)"
	}
	check := func(rules []string, want bool, lead string) string {
		for _, rule := range rules {
			rx, why, _ := strings.Cut(rule, " :: ")
			re, err := regexp.Compile(flags + strings.TrimSpace(rx))
			if err != nil {
				continue
			}
			if re.MatchString(bare) != want {
				if why = strings.TrimSpace(why); why != "" {
					return why
				}
				return lead + rx
			}
		}
		return ""
	}
	if why := check(it.Require, true, "В решении нужно: "); why != "" {
		return why
	}
	return check(it.Forbid, false, "Здесь нельзя: ")
}

// Job — задание для браузера: Pyodide или изолированная рамка.
func Job(lang string, it *Item, code string) map[string]any {
	j := map[string]any{"code": code, "mode": "run"}
	if it != nil {
		j["mode"], j["check"], j["solution"] = "check", it.Check, it.Solution
	}
	if lang != "python" {
		j["lang"], j["page"] = lang, ""
		if it != nil {
			j["page"] = it.Page
		}
	}
	return j
}

// Run выполняет SQL, mongosh или Go; it == nil — просто запустить.
func Run(course, code string, it *Item) (res Result, err error) {
	lang := Lang(course)
	if strings.TrimSpace(code) == "" {
		return Result{Message: "Напиши код в редакторе."}, nil
	}
	if utf8.RuneCountInString(code) > MaxCode {
		return Result{Error: "Слишком длинный код (до 20 000 символов)."}, nil
	}
	switch lang {
	case "sql":
		res, err = runSQL(code, it)
	case "mongo":
		res, err = runMongo(code, it)
	case "go":
		res, err = runGo(code, it)
	default:
		return res, fmt.Errorf("код %s выполняет браузер", lang)
	}
	if err == nil && it != nil && res.OK {
		if why := it.Rules(code, lang); why != "" {
			res.OK, res.Message = false, why
		}
	}
	return res, err
}
