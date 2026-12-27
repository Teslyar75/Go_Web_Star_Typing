package api

import (
	"fmt"
	"math/rand/v2"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

var s2WordsEN = strings.Fields(`
a about after again air all also always am an and any are around as ask at away back be
because been before began being best better big black blue body book both boy bring but by
call came can car care carry change child city close cold come could country cut dark day
did do does dog done door down draw dream during each early earth east eat end enough even
ever every eye face fall family far fast father feel few field find fine fire first fish
five fly follow food for form found four free friend from full game gave get girl give
glad go gold good got great green grow had half hand hard has have he head hear heard help
her here high hill him his hold home horse hot house how idea if in into is it its jump
just keep kind king knew know land large last late laugh learn leave left less let life
light like line list little live long look lost love made make man many map mark may me
mean men might mile mind miss moon more most mother move much must my name near need never
new next night no north not note now number of off often oil old on once one only open or
order other our out over own page paper part pass past people pick place plan plant play
point press pull put quick quiet rain ran reach read ready real red rest right river road
rock room round run safe said same sat saw say school sea second see seem self send set
shall ship short should show side sign simple since sing sit six size sky sleep slow small
snow so some song soon sound south space spell stand star start state stay step still stop
story street strong such sun sure swim table tail take talk tell ten than that the their
them then there these they thing think this those though three through time to today
together told too took top toward tree true try turn two under until up upon us use very
voice walk wall want warm was watch water way we well went were west what wheel when where
which while white who whole why wide wild will wind window with without word work world
would write year yes yet you young your zero zone jazz quiz fuel orbit planet rocket comet
galaxy pilot signal radar engine launch crew deck hatch laser mission module
`)
var s2WordsRU = strings.Fields(`
а без более большой будет бы был была были было быть в вам вас ваш весь вдруг ведь вес
вода вот время все всегда всё вы где глаз год голова город да даже два дверь дело день для
до дом дорога друг думать душа его ее если есть ещё жизнь жить за звезда земля знать и или
им имя их к как какой когда кто куда ли лицо лишь луна люди мать между меня мир мне много
может можно мой мы на над надо нас наш не него нет ни нибудь никогда ничего но новый ночь
ну о об один она они оно от опять перед по под после потом почему почти при про раз разве
рука с сам свое свой себе себя сейчас сказал сказала слово совсем так там твой тогда того
тоже только тот три тут ты у уж уже улица уметь хороший хотеть хоть чего чей через что
чтобы чуть чья эта эти это я язык ясный яркий юный яблоко якорь яхта
`)

type s2Drill struct {
	ID, Lang, Title, Sector, Keys, New string
	Num, Goal                          int
}

var s2Drills, s2DrillByID = s2BuildDrills()

func s2BuildDrills() ([]*s2Drill, map[string]*s2Drill) {
	titles := [][2]string{
		{"Стыковка", "Домашний ряд"},
		{"Орбита", "Домашний ряд"},
		{"Притяжение", "Домашний ряд"},
		{"Домашний ряд", "Домашний ряд"},
		{"Верхняя палуба I", "Верхний ряд"},
		{"Верхняя палуба II", "Верхний ряд"},
		{"Нижний отсек I", "Нижний ряд"},
		{"Нижний отсек II", "Нижний ряд"},
		{"Гиперпрыжок", "Все буквы"},
		{"Коды доступа", "Цифры"},
	}
	goals := []int{50, 60, 70, 80, 90, 100, 110, 120, 140, 110}
	const en, ru, digits = "abcdefghijklmnopqrstuvwxyz", "абвгдеёжзийклмнопрстуфхцчшщъыьэюя", "0123456789"
	layouts := []struct {
		lang string
		keys [][2]string
	}{
		{"en", [][2]string{
			{"fj", "fj"}, {"fjdk", "dk"}, {"fjdksl", "sl"}, {"asdfghjkl", "agh"},
			{"asdfghjkleiru", "eiru"}, {"asdfghjkleirutywoqp", "tywoqp"},
			{"asdfghjkleirutywoqpvmcnb", "vmcnb"}, {en, "xz"}, {en, ""}, {en + digits, digits},
		}},
		{"ru", [][2]string{
			{"ао", "ао"}, {"аовл", "вл"}, {"аовлыд", "ыд"}, {"фывапролджэ", "фпржэ"},
			{"фывапролджэкенг", "кенг"}, {"фывапролджэкенгуцшщйзхъ", "уцшщйзхъ"},
			{"фывапролджэкенгуцшщйзхъмитьсб", "митьсб"}, {ru, "ячюё"}, {ru, ""}, {ru + digits, digits},
		}},
	}
	var all []*s2Drill
	byID := map[string]*s2Drill{}
	for _, l := range layouts {
		for i, k := range l.keys {
			d := &s2Drill{ID: s2DrillID(l.lang, i+1), Lang: l.lang, Num: i + 1, Title: titles[i][0], Sector: titles[i][1],
				Keys: k[0], New: k[1], Goal: goals[i]}
			all = append(all, d)
			byID[d.ID] = d
		}
	}
	return all, byID
}

func s2DrillID(lang string, n int) string { return fmt.Sprintf("%s-%02d", lang, n) }

func s2DrillLang(lang string) string {
	if strings.HasPrefix(lang, "ru") {
		return "ru"
	}
	return "en"
}

func s2Stars(acc, cpm, goal float64) int {
	switch {
	case acc < 92:
		return 0
	case acc >= 98 && cpm >= goal*1.25:
		return 3
	case acc >= 95 && cpm >= goal:
		return 2
	}
	return 1
}

func s2StarsXP(stars, chars int) int {
	if stars <= 0 {
		return 0
	}
	return max(5, chars/20) + stars*8
}

func s2Pick(xs []string) string { return xs[rand.IntN(len(xs))] }

func s2Pseudo(letters, focus string) string {
	n := 2 + rand.IntN(4)
	pool := []rune(letters + strings.Repeat(focus, 3))
	if len(pool) == 0 {
		pool = []rune("abc")
	}
	w := make([]rune, n)
	for i := range w {
		w[i] = pool[rand.IntN(len(pool))]
	}
	return string(w)
}

func s2Focused(words []string, focus string) []string {
	var out []string
	for _, w := range words {
		if strings.ContainsAny(w, focus) {
			out = append(out, w)
		}
	}
	return out
}

func s2Build(words []string, letters, focus string, length int, share float64) string {
	var out []string
	size := 0
	focused := s2Focused(words, focus)
	for size < length {
		var w string
		if len(words) > 0 && rand.Float64() < share {
			if len(focused) > 0 && rand.Float64() < 0.6 {
				w = s2Pick(focused)
			} else {
				w = s2Pick(words)
			}
		} else {
			w = s2Pseudo(letters, focus)
		}
		if len(out) > 0 && w == out[len(out)-1] {
			continue
		}
		out = append(out, w)
		size += rlen(w) + 1
	}
	return strings.Join(out, " ")
}

func s2Source(lang string) []string {
	if lang == "en" {
		return s2WordsEN
	}
	return s2WordsRU
}

func s2MissionText(m *s2Drill) string {
	length := 180
	letters := strings.Map(func(r rune) rune {
		if unicode.IsDigit(r) {
			return -1
		}
		return r
	}, m.Keys)
	var words []string
	for _, w := range s2Source(m.Lang) {
		if strings.Trim(w, m.Keys) == "" {
			words = append(words, w)
		}
	}
	if m.New != "" && strings.Trim(m.New, "0123456789") == "" {
		var out []string
		for size := 0; size < length; {
			w := "42"
			if rand.Float64() < 0.4 {
				w = strconv.Itoa(1 + rand.IntN(9999))
			} else if len(words) > 0 {
				w = s2Pick(words)
			}
			out = append(out, w)
			size += rlen(w) + 1
		}
		return strings.Join(out, " ")
	}
	share := 0.55
	if len(words) < 6 {
		share = 0
	} else if len(words) > 60 {
		share = 0.9
	}
	if m.New == "" {
		share, length = 1, 260
	}
	if letters == "" {
		letters = "asdf"
	}
	return s2Build(words, letters, m.New, length, share)
}

func s2IsAlpha(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !unicode.IsLetter(r) {
			return false
		}
	}
	return true
}

func s2RepairText(weak []string, lang string) string {
	source := s2Source(lang)
	focus := ""
	for _, ch := range weak {
		if s2IsAlpha(ch) {
			focus += ch
		}
	}
	if focus == "" {
		focus = strings.Join(weak, "")
	}
	if focus == "" {
		focus = "ао"
		if lang == "en" {
			focus = "fj"
		}
	}
	seen := map[rune]bool{}
	var letters []rune
	for _, w := range source {
		for _, r := range w {
			if !seen[r] {
				seen[r] = true
				letters = append(letters, r)
			}
		}
	}
	sort.Slice(letters, func(i, j int) bool { return letters[i] < letters[j] })
	words := s2Focused(source, focus)
	if len(words) == 0 {
		words = source
	}
	return s2Build(words, string(letters), focus, 180, 0.8)
}
