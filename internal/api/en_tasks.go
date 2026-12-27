package api

import (
	"math/rand/v2"
	"regexp"
	"slices"
	"strings"
)

var enModes = map[string][3]string{
	"random":    {"СЛУЧАЙНАЯ", "M-RND", "Задания всех типов вперемешку"},
	"speaking":  {"ГОВОРЕНИЕ", "M-SPK", "Скажи слово, прочитай предложение, переведи вслух"},
	"reading":   {"ЧТЕНИЕ", "M-RDG", "Пропуск в предложении, перевод, смысл в контексте"},
	"questions": {"ВОПРОСЫ", "M-QST", "Определение ↔ слово, часть речи"},
}

var enTypes = map[string][]string{
	"speaking":  {"S1", "S2", "S3"},
	"reading":   {"R1", "R2", "R3"},
	"questions": {"Q1", "Q2", "Q3", "Q4"},
}

var enTypeTitle = map[string]string{
	"S1": "СКАЖИ СЛОВО", "S2": "ПРОЧИТАЙ ПРЕДЛОЖЕНИЕ", "S3": "СКАЖИ ПО-АНГЛИЙСКИ",
	"R1": "ЗАПОЛНИ ПРОПУСК", "R2": "ВЫБЕРИ ПЕРЕВОД", "R3": "ЧТО ЗНАЧИТ СЛОВО В КОНТЕКСТЕ?",
	"Q1": "ОПРЕДЕЛЕНИЕ → СЛОВО", "Q2": "СЛОВО → ОПРЕДЕЛЕНИЕ", "Q3": "КАКАЯ ЭТО ЧАСТЬ РЕЧИ?", "Q4": "НАПИШИ СЛОВО",
}

var enPosRU = map[string]string{
	"noun": "существительное", "verb": "глагол", "adjective": "прилагательное", "adverb": "наречие",
	"pronoun": "местоимение", "preposition": "предлог", "conjunction": "союз",
	"interjection": "междометие", "determiner": "определитель",
}

var enPosShort = map[string]string{
	"noun": "noun", "verb": "verb", "adjective": "adj", "adverb": "adverb",
	"pronoun": "pronoun", "preposition": "prep", "conjunction": "conj",
}

type enSent struct{ en, ru string }

func (s enSent) m() M { return M{"en": s.en, "ru": s.ru} }

type enTaskWord struct {
	id                 int
	word, tr, def, pos string
	sents              []enSent
}

func (w *enTaskWord) meaning() string { return orS(w.def, w.tr, w.word) }

func (w *enTaskWord) withRU() []enSent {
	var out []enSent
	for _, s := range w.sents {
		if s.ru != "" {
			out = append(out, s)
		}
	}
	return out
}

func enTaskWordOf(row M) *enTaskWord {
	o := enWordOut(row, nil)
	w := &enTaskWord{id: integer(o["id"]), word: str(o["word"]), tr: str(o["translation"]), def: str(o["definition"]), pos: str(o["pos"])}
	for _, s := range arr(o["sentences"]) {
		d := obj(s)
		if en := strings.TrimSpace(str(d["en"])); en != "" {
			w.sents = append(w.sents, enSent{en, strings.TrimSpace(str(d["ru"]))})
		}
	}
	if ex := str(o["example"]); len(w.sents) == 0 && ex != "" {
		w.sents = append(w.sents, enSent{ex, strings.TrimSpace(str(o["example_ru"]))})
	}
	return w
}

var enFormRE = regexp.MustCompile(`[A-Za-z']+`)

func enFindForm(sentence, word string) string {
	wl := strings.ToLower(word)
	for _, t := range enFormRE.FindAllString(sentence, -1) {
		if strings.HasPrefix(strings.ToLower(t), wl) {
			return t
		}
	}
	return ""
}

func enShuffle[T any](xs []T) { rand.Shuffle(len(xs), func(i, j int) { xs[i], xs[j] = xs[j], xs[i] }) }

func enSample[T any](xs []T, k int) []T {
	out := make([]T, 0, min(k, len(xs)))
	for _, i := range rand.Perm(len(xs))[:min(k, len(xs))] {
		out = append(out, xs[i])
	}
	return out
}

func enPick[T any](xs []T) T { return xs[rand.IntN(len(xs))] }

type enFactory []*enTaskWord

func (f enFactory) distract(w *enTaskWord, k int) []*enTaskWord {
	var same, all []*enTaskWord
	for _, x := range f {
		if x.id == w.id {
			continue
		}
		all = append(all, x)
		if x.pos == w.pos {
			same = append(same, x)
		}
	}
	if len(same) < k {
		same = all
	}
	return enSample(same, k)
}

func enOptions(t M, opts []string) {
	correct := opts[0]
	enShuffle(opts)
	t["options"], t["answer"] = opts, slices.Index(opts, correct)
}

func (f enFactory) make(w *enTaskWord, typ string) M {
	t := M{"type": typ, "title": enTypeTitle[typ], "word_id": w.id, "word": w.word, "translation": w.tr, "definition": w.def, "pos": w.pos}
	words := func() []string {
		opts := []string{w.word}
		for _, x := range f.distract(w, 3) {
			opts = append(opts, x.word)
		}
		return opts
	}
	meanings := func(k int) []string {
		opts := []string{w.meaning()}
		for _, x := range f.distract(w, k) {
			opts = append(opts, x.meaning())
		}
		return opts
	}
	switch typ {
	case "S1":
	case "S2", "R3":
		if len(w.sents) == 0 {
			return nil
		}
		t["sentence"] = enPick(w.sents).m()
		if typ == "R3" {
			enOptions(t, meanings(2))
		}
	case "S3":
		ru := w.withRU()
		if len(ru) == 0 {
			return nil
		}
		t["sentence"] = enPick(ru).m()
	case "R1":
		var cand []enSent
		for _, s := range w.sents {
			if enFindForm(s.en, w.word) != "" {
				cand = append(cand, s)
			}
		}
		if len(cand) == 0 {
			return nil
		}
		s := enPick(cand)
		form := enFindForm(s.en, w.word)
		cloze := s.en
		if loc := regexp.MustCompile(`\b` + regexp.QuoteMeta(form) + `\b`).FindStringIndex(s.en); loc != nil {
			cloze = s.en[:loc[0]] + "_____" + s.en[loc[1]:]
		}
		t["sentence"], t["cloze"] = s.m(), cloze
		enOptions(t, words())
	case "R2":
		ru := w.withRU()
		if len(ru) == 0 {
			return nil
		}
		s := enPick(ru)
		opts := []string{s.ru}
		for _, x := range enSample(f, 40) {
			if x.id == w.id {
				continue
			}
			if xs := x.withRU(); len(xs) > 0 {
				opts = append(opts, xs[0].ru)
			}
			if len(opts) >= 3 {
				break
			}
		}
		if len(opts) < 3 {
			return nil
		}
		t["sentence"] = s.m()
		enOptions(t, opts)
	case "Q1":
		t["prompt"] = orS(w.def, w.tr)
		enOptions(t, words())
	case "Q2":
		enOptions(t, meanings(3))
	case "Q3":
		if _, ok := enPosRU[w.pos]; !ok {
			return nil
		}
		var others []string
		for _, p := range []string{"noun", "verb", "adjective", "adverb", "preposition", "pronoun"} {
			if p != w.pos {
				others = append(others, p)
			}
		}
		ps := append([]string{w.pos}, enSample(others, 3)...)
		enShuffle(ps)
		labels := make([]string, len(ps))
		for i, p := range ps {
			labels[i] = enPosRU[p] + " (" + orS(enPosShort[p], p) + ")"
		}
		t["options"], t["answer"] = labels, slices.Index(ps, w.pos)
	case "Q4":
		t["revealed"] = 1
	default:
		return nil
	}
	return t
}

func (f enFactory) build(mode string, words []*enTaskWord, speechOK bool) []M {
	types := enTypes[mode]
	if mode == "random" {
		types = slices.Concat(enTypes["reading"], enTypes["questions"])
		if speechOK {
			types = append(types, enTypes["speaking"]...)
		}
	}
	out := []M{}
	last := ""
	for k, w := range words {
		var order []string
		if mode == "random" {
			for _, t := range types {
				if t != last {
					order = append(order, t)
				}
			}
			enShuffle(order)
		} else {
			for j := range types {
				order = append(order, types[(k+j)%len(types)])
			}
		}
		var task M
		for _, t := range order {
			if task = f.make(w, t); task != nil {
				break
			}
		}
		if task == nil {
			task = f.make(w, "Q1")
		}
		out = append(out, task)
		last = str(task["type"])
	}
	return out
}

func enMissionStart(c *ctx) (any, error) {
	b, err := c.enBody()
	if err != nil {
		return nil, err
	}
	mode := b.oneOf("mode", "", true, "random", "speaking", "reading", "questions")
	setID := b.str("set_id", "top-3000")
	length := b.int("length", 10, 5, 20)
	source := b.str("source", "set")
	speechOK := b.bool("speech_ok", true)
	var listID int64
	if b.has("list_id") {
		listID = int64(b.optInt("list_id", 0))
	}
	single := ""
	if b.has("single") {
		single = b.str("single", "")
	}
	if b.err != nil {
		return nil, b.err
	}
	if err := c.ensureVocab(); err != nil {
		return nil, err
	}
	pid := c.pid()
	sel := `SELECT ` + enWordCols + ` FROM vocab_words `
	cards := func(cond string, args ...any) ([]M, error) {
		ids, err := c.enIDs(`SELECT word_id AS id FROM card_progress WHERE pilot_id=? AND `+cond, append([]any{pid}, args...)...)
		if err != nil {
			return nil, err
		}
		return c.enWordsByIDs(ids)
	}
	var ws []M
	switch {
	case single != "":
		q := strings.ToLower(strings.TrimSpace(single))
		ws, err = c.rows(sel+`WHERE word=? OR slug=? OR word LIKE ? ORDER BY id LIMIT 1`, q, q, q)
	case source == "due":
		ws, err = cards(`substr(due,1,10)<=? AND bin!='learned' ORDER BY id LIMIT ?`, today(), length*2)
	case source == "favorite" || source == "inbox":
		ws, err = cards(`bin=? ORDER BY id LIMIT 40`, source)
	case source == "list" && listID != 0:
		var ids []int64
		if ids, err = c.enListIDs(listID, 80); err == nil {
			ws, err = c.enWordsByIDs(ids)
		}
	case source == "mistakes" || source == "book":
		ws, err = cards(`bin!='learned' ORDER BY due, id LIMIT ?`, length*3)
	default:
		if lv := enCEFRLevel(setID); lv != "" {
			needles := enCEFR().levels[lv]
			args := make([]any, 0, 2*len(needles))
			for range 2 {
				for _, n := range needles {
					args = append(args, n)
				}
			}
			in := enMarks(len(needles))
			ws, err = c.rows(sel+`WHERE (slug IN (`+in+`) OR lower(word) IN (`+in+`)) AND slug NOT LIKE 'dev:%' ORDER BY id LIMIT 400`, args...)
		} else if setID == enDevSet {
			ws, err = c.rows(sel + `WHERE slug LIKE 'dev:%' ORDER BY id LIMIT 200`)
		} else {
			ws, err = c.rows(sel+`WHERE rank>0 AND rank<=? ORDER BY rank, id LIMIT 400`, enSetLimit(setID))
		}
	}
	if err != nil {
		return nil, err
	}
	if len(ws) == 0 {
		if ws, err = c.rows(sel + `ORDER BY id LIMIT 80`); err != nil {
			return nil, err
		}
	}
	pool := make(enFactory, 0, len(ws))
	for _, w := range ws {
		pool = append(pool, enTaskWordOf(w))
	}
	enShuffle(pool)
	tasks := pool.build(mode, page(pool, 0, length), speechOK)
	m := enModes[mode]
	return M{"mode": mode, "code": m[1], "title": m[0], "blurb": m[2], "length": len(tasks), "tasks": tasks}, nil
}
