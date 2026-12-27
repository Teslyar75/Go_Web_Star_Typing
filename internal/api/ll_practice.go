package api

import (
	"math/rand/v2"
	"strings"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/content"
)

func init() {
	on("POST", llBase+"/practice", llPractice)
	on("POST", llBase+"/practice/answer", llPracticeAnswer)
}

type llGenerator struct {
	v     *content.Vocab
	p     *progress
	pool  []string
	gloss string
}

func llShuffle[T any](xs []T) { rand.Shuffle(len(xs), func(i, j int) { xs[i], xs[j] = xs[j], xs[i] }) }

func (g *llGenerator) mission(w *content.Word, mode string) M {
	tr := llGlosses(w, g.gloss)
	expected := w.Lemma
	if len(tr) > 0 {
		expected = tr[0]
	}
	options := []string{}
	prompt := ""
	switch mode {
	case "type":
		prompt = "Напишите перевод: " + w.Lemma
	case "speak":
		prompt = "Произнесите: " + w.Lemma
		expected = w.Lemma
	case "listen":
		prompt = "Прослушайте и напишите"
	default:
		mode = "choice"
		prompt = "Переведите: " + w.Lemma
		options = append(options, expected)
		// Случайный обход пула без копирования всего набора.
		n := len(g.pool)
		swapped := map[int]int{}
		at := func(i int) int {
			if j, ok := swapped[i]; ok {
				return j
			}
			return i
		}
		for i := 0; i < n && len(options) < 4; i++ {
			j := i + rand.IntN(n-i)
			pick := at(j)
			swapped[j] = at(i)
			s := g.pool[pick]
			if s == w.Slug {
				continue
			}
			o := g.v.Word(s)
			if o == nil {
				continue
			}
			opt := ""
			if ru := o.Tr["ru"]; len(ru) > 0 {
				opt = ru[0]
			}
			if opt != expected {
				options = append(options, opt)
			}
		}
		llShuffle(options)
	}
	typ := "fill"
	if mode == "choice" {
		typ = "choice"
	}
	return M{"slug": w.Slug, "mode": mode, "type": typ, "prompt": prompt, "options": options,
		"answer": []string{expected}, "why": "", "word": w.Lemma}
}

func (g *llGenerator) session(limit int) []M {
	type pick struct {
		w    *content.Word
		mode string
	}
	modes := []string{"choice", "type", "speak", "listen"}
	picks := []pick{}
	for _, s := range g.p.dueCards(g.pool, limit) {
		if w := g.v.Word(s); w != nil {
			picks = append(picks, pick{w, modes[rand.IntN(len(modes))]})
		}
	}
	cards := g.p.cards()
	taken := 0
	for _, s := range g.pool {
		if taken >= limit {
			break
		}
		if _, ok := cards[s]; ok {
			continue
		}
		taken++
		if w := g.v.Word(s); w != nil {
			picks = append(picks, pick{w, "choice"})
		}
	}
	llShuffle(picks)
	out := []M{}
	for _, pk := range page(picks, 0, limit) {
		out = append(out, g.mission(pk.w, pk.mode))
	}
	return out
}

func (g *llGenerator) cards(limit int) []M {
	out := []M{}
	for _, s := range page(g.pool, 0, limit) {
		if w := g.v.Word(s); w != nil {
			out = append(out, g.mission(w, "choice"))
		}
	}
	llShuffle(out)
	return out
}

func llPractice(c *ctx) (any, error) {
	b, l, v, lerr := c.llWrite()
	if b == nil {
		return nil, lerr
	}
	source := b.str("source", "set", false)
	length := b.int("length", 10, false)
	setID := ""
	if raw := b.m["set_id"]; raw != nil {
		setID = b.str("set_id", "", false)
	}
	if raw := b.m["slugs"]; raw != nil {
		b.strs("slugs")
	}
	if b.err != nil {
		return nil, b.err
	}
	if lerr != nil {
		return nil, lerr
	}
	p, err := c.loadProgress(l.Code)
	if err != nil {
		return nil, err
	}
	slugs := []string{}
	switch source {
	case "due":
		slugs = llNonNil(p.dueCards(llKeys(p.cards()), 200))
	case "mistakes":
		slugs = p.mistakes(7)
	default:
		source = "set"
		if setID == "" {
			return nil, herr(422, "set_id is required for source=set")
		}
		var chosen *content.FreqSet
		for i := range l.FreqSets {
			if l.FreqSets[i].ID == setID {
				chosen = &l.FreqSets[i]
				break
			}
		}
		if chosen == nil {
			return nil, herr(404, "set not found")
		}
		slugs = llNonNil(page(v.ByBand(setID), 0, chosen.Size))
	}
	missions := []M{}
	if len(slugs) > 0 && length > 0 {
		length = min(length, len(slugs)*2)
		g := &llGenerator{v, p, slugs, llGlossLang(p.settings())}
		missions = g.session(length)
		if len(missions) == 0 {
			missions = g.cards(length)
		}
	}
	return M{"missions": missions, "source": source, "slugs": slugs, "total": len(missions)}, nil
}

func llPracticeAnswer(c *ctx) (any, error) {
	b, l, _, lerr := c.llWrite()
	if b == nil {
		return nil, lerr
	}
	raw := b.str("slug", "", true)
	ok := b.bool("ok", false)
	mode := b.str("mode", "choice", false)
	if b.err != nil {
		return nil, b.err
	}
	if lerr != nil {
		return nil, lerr
	}
	slug := strings.TrimSpace(raw)
	if slug == "" {
		return nil, herr(400, "empty slug")
	}
	p, err := c.loadProgress(l.Code)
	if err != nil {
		return nil, err
	}
	if err := p.recordAttempt(slug, ok, mode, nil); err != nil {
		return nil, err
	}
	return M{"ok": true, "slug": slug, "correct": ok}, nil
}
