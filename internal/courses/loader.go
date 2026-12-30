// Package courses — курсы отсека «Отдых»: разбор текстов, проверка решений и прогресс.
//
// Порт backend/app/lounge_courses из Wed_Star_Typing_Version. Python, HTML, CSS, JavaScript и учебную сеть
// выполняет браузер ученика, SQL, mongosh и Go — учебные стенды этого пакета с лимитами.
package courses

import (
	"embed"
	"fmt"
	"strconv"
	"strings"
	"sync"
)

//go:embed content/*.md
var content embed.FS

// PyHarness — обвязка запуска Python для Pyodide.
//
//go:embed py_harness.py
var PyHarness string

//go:embed web_harness.js
var webHarness string

//go:embed net_lab.js
var netLab string

// WebHarness — обвязка браузера: HTML, CSS, JavaScript и учебная сеть.
func WebHarness() string { return webHarness + "\n" + netLab }

// Course — карточка лобби и язык, которым исполняется код курса.
type Course struct{ ID, Lang string }

// Courses — порядок карточек в лобби.
var Courses = []Course{
	{"sql", "sql"}, {"mongo", "mongo"}, {"python", "python"}, {"golang", "go"},
	{"datascience", "python"}, {"ml", "python"}, {"pytorch", "python"}, {"neural", "python"},
	{"algorithms", "python"}, {"patterns", "python"}, {"architecture", "python"},
	{"html", "html"}, {"css", "css"}, {"javascript", "js"},
	{"networks", "net"},
}

// Projects — большие проекты «Мастерской»: код живёт в папке ученика (project.go).
var Projects = []Course{{"player", "project"}}

// Lang возвращает язык курса; пустая строка — курса нет.
func Lang(course string) string {
	for _, c := range Projects {
		if c.ID == course {
			return c.Lang
		}
	}
	for _, c := range Courses {
		if c.ID == course {
			return c.Lang
		}
	}
	return ""
}

// ClientSide — код на этом языке исполняет браузер ученика.
func ClientSide(lang string) bool {
	return lang == "python" || lang == "html" || lang == "css" || lang == "js" || lang == "net"
}

// Item — задание урока.
type Item struct {
	ID, Kind, Prompt, Title, Explain          string
	XP, Right                                 int
	Options, Accept                           []string
	Start, Solution, Check, Need, Page, After string
	Hint, Require, Forbid                     []string
	// шаги «Мастерской»
	Paths                        []string
	Run, Expect, Gone, Auto, Own string
}

// Step — шаг проекта, а не вопрос или код курса.
func (it *Item) Step() bool { return it.Kind == "file" || it.Kind == "take" || it.Kind == "do" }

func (it *Item) body() bool { return it.Kind == "code" || it.Step() }

// Lesson — урок курса.
type Lesson struct {
	ID, Title, Module, Theory string
	Items                     []*Item
}

func strip(lines []string) string {
	for len(lines) > 0 && strings.TrimSpace(lines[0]) == "" {
		lines = lines[1:]
	}
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	return strings.Join(lines, "\n")
}

func (it *Item) setSection(name, body string) bool {
	switch name {
	case "start":
		it.Start = body
	case "solution":
		it.Solution = body
	case "check":
		it.Check = body
	case "need":
		it.Need = body
	case "page":
		it.Page = body
	case "after":
		it.After = body
	case "run":
		it.Run = body
	case "expect":
		it.Expect = body
	case "gone":
		it.Gone = body
	case "auto":
		it.Auto = body
	case "own":
		it.Own = body
	case "hint":
		it.Hint = append(it.Hint, body)
	case "require":
		it.Require = append(it.Require, body)
	case "forbid":
		it.Forbid = append(it.Forbid, body)
	default:
		return false
	}
	return true
}

func validSection(name string) bool { return new(Item).setSection(name, "") }

// Parse разбирает текст курса.
func Parse(text, name string) ([]*Lesson, error) {
	var lessons []*Lesson
	var lesson *Lesson
	var item *Item
	var buf []string
	module, section, fence := "", "", false
	flush := func() {
		body := strip(buf)
		buf = nil
		switch {
		case lesson == nil:
		case item == nil:
			lesson.Theory = body
		case item.body() && section == "":
			item.Prompt = body
		case item.body():
			item.setSection(section, body)
		}
	}
	add := func(it *Item) {
		it.ID = fmt.Sprintf("%s.%d", lesson.ID, len(lesson.Items)+1)
		lesson.Items = append(lesson.Items, it)
		item, section = it, ""
	}
	text = strings.TrimSuffix(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for i, line := range strings.Split(text, "\n") {
		fail := func(why string) error { return fmt.Errorf("%s:%d: %s", name, i+1, why) }
		if strings.HasPrefix(line, "```") && (item == nil || section == "") {
			fence = !fence
			buf = append(buf, line)
			continue
		}
		if fence {
			buf = append(buf, line)
			continue
		}
		switch {
		case strings.HasPrefix(line, "=== "):
			flush()
			module, lesson, item, section = strings.TrimSpace(line[4:]), nil, nil, ""
		case strings.HasPrefix(line, "== "):
			flush()
			id, title, _ := strings.Cut(line[3:], "|")
			if strings.TrimSpace(title) == "" {
				return nil, fail("у урока нужен вид «== id | Название»")
			}
			lesson = &Lesson{ID: strings.TrimSpace(id), Title: strings.TrimSpace(title), Module: module}
			lessons = append(lessons, lesson)
			item, section = nil, ""
		case lesson == nil:
			if strings.TrimSpace(line) != "" {
				return nil, fail("текст вне урока")
			}
		case strings.HasPrefix(line, "?= "):
			flush()
			add(&Item{Kind: "answer", Prompt: strings.TrimSpace(line[3:]), XP: 5})
		case strings.HasPrefix(line, "? "):
			flush()
			add(&Item{Kind: "quiz", Prompt: strings.TrimSpace(line[2:]), Right: -1, XP: 5})
		case strings.HasPrefix(line, ">> "):
			flush()
			title, xp, _ := strings.Cut(line[3:], "|")
			n := 20
			if s := strings.TrimSpace(xp); s != "" {
				v, err := strconv.Atoi(s)
				if err != nil {
					return nil, fail("неверный xp")
				}
				n = v
			}
			add(&Item{Kind: "code", Title: strings.TrimSpace(title), XP: n})
		case strings.HasPrefix(line, "+> "), strings.HasPrefix(line, "<+ "), strings.HasPrefix(line, "$> "):
			flush()
			name, xp, _ := strings.Cut(line[3:], "|")
			it := &Item{Kind: map[string]string{"+>": "file", "<+": "take", "$>": "do"}[line[:2]], XP: 10}
			if v, err := strconv.Atoi(strings.TrimSpace(xp)); err == nil {
				it.XP = v
			}
			if it.Kind == "do" {
				it.Title = strings.TrimSpace(name)
			} else {
				for _, p := range strings.Split(name, ";") {
					it.Paths = append(it.Paths, strings.TrimSpace(p))
				}
			}
			add(it)
		case item != nil && item.body() && strings.HasPrefix(line, "%%"):
			flush()
			head, rest, _ := strings.Cut(strings.TrimSpace(line[2:]), " ")
			if !validSection(head) {
				return nil, fail("неизвестный раздел %%" + head)
			}
			section = head
			if rest != "" {
				buf = append(buf, rest)
			}
		case item != nil && !item.body():
			switch {
			case item.Kind == "quiz" && (strings.HasPrefix(line, "( ) ") || strings.HasPrefix(line, "(*) ")):
				if line[1] == '*' {
					item.Right = len(item.Options)
				}
				item.Options = append(item.Options, strings.TrimSpace(line[4:]))
			case item.Kind == "answer" && strings.HasPrefix(line, "= "):
				item.Accept = append(item.Accept, strings.TrimSpace(line[2:]))
			case strings.HasPrefix(line, "! "):
				item.Explain = strings.TrimSpace(line[2:])
			case strings.TrimSpace(line) != "":
				if item.Explain != "" {
					item.Explain += "\n" + strings.TrimRight(line, " \t")
				} else {
					item.Prompt += "\n" + strings.TrimRight(line, " \t")
				}
			}
		default:
			buf = append(buf, strings.TrimRight(line, " \t"))
		}
	}
	flush()
	seen := map[string]bool{}
	for _, l := range lessons {
		if seen[l.ID] || l.Theory == "" || len(l.Items) == 0 {
			return nil, fmt.Errorf("%s.%s: повтор урока либо нет теории или заданий", name, l.ID)
		}
		seen[l.ID] = true
		for _, it := range l.Items {
			bad := it.Kind == "quiz" && (it.Right < 0 || len(it.Options) < 2) ||
				it.Kind == "answer" && len(it.Accept) == 0 ||
				!it.body() && it.Explain == "" ||
				it.Step() && it.Prompt == "" ||
				it.Kind == "code" && (it.Solution == "" || it.Prompt == "" || len(it.Hint) == 0)
			if bad {
				return nil, fmt.Errorf("%s.%s: задание заполнено не полностью", name, it.ID)
			}
			if it.Page != "" {
				label := "Сеть"
				if strings.Contains(it.Page, "<") {
					label = "Страница"
				}
				it.Prompt += "\n\n" + label + ":\n```\n" + it.Page + "\n```"
			}
		}
	}
	return lessons, nil
}

var cache sync.Map

// Lessons возвращает уроки курса; nil — курса нет.
func Lessons(course string) []*Lesson {
	if v, ok := cache.Load(course); ok {
		return v.([]*Lesson)
	}
	if Lang(course) == "" {
		return nil
	}
	raw, err := content.ReadFile("content/" + course + ".md")
	if err != nil {
		panic(err)
	}
	text := string(raw)
	if Lang(course) == "project" {
		text = expand(course, text)
	}
	ls, err := Parse(text, course)
	if err != nil {
		panic(err)
	}
	cache.Store(course, ls)
	return ls
}

// Find ищет задание по id.
func Find(course, id string) *Item {
	for _, l := range Lessons(course) {
		for _, it := range l.Items {
			if it.ID == id {
				return it
			}
		}
	}
	return nil
}

// ItemCount — число заданий курса.
func ItemCount(course string) int {
	n := 0
	for _, l := range Lessons(course) {
		n += len(l.Items)
	}
	return n
}
