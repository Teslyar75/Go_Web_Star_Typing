package content

import (
	"strings"
	"sync"
)

type FreqSet struct {
	ID         string `json:"id"`
	Size       int    `json:"size"`
	NameEN     string `json:"name_en"`
	NameTarget string `json:"name_target"`
	ShortCode  string `json:"short_code"`
}

type Language struct {
	Code         string         `json:"code"`
	NameTarget   string         `json:"name_target"`
	NameNative   string         `json:"name_native"`
	Flag         string         `json:"flag_emoji"`
	CEFRLevels   []string       `json:"cefr_levels"`
	FreqSets     []FreqSet      `json:"freq_sets"`
	ThematicSets map[string]any `json:"thematic_sets"`
	OrderNo      int            `json:"order_no"`
	Sections     []string       `json:"sections"`
}

func Languages() []Language { return Cached[[]Language]("languages") }

func Lang(code string) *Language {
	ls := Languages()
	for i := range ls {
		if ls[i].Code == code {
			return &ls[i]
		}
	}
	return nil
}

type Word struct {
	Slug   string              `json:"slug"`
	Lemma  string              `json:"lemma"`
	Pos    string              `json:"pos"`
	CEFR   string              `json:"cefr"`
	Rank   int                 `json:"rank"`
	Band   string              `json:"band"`
	Tr     map[string][]string `json:"tr"`
	IPA    string              `json:"ipa"`
	Resp   string              `json:"resp"`
	Gender string              `json:"gender"`
	Topic  string              `json:"topic"`
	Tags   []string            `json:"tags"`
	Ex     [][2]string         `json:"ex"`
}

type Vocab struct {
	Code   string
	Words  []*Word
	Slugs  []string
	bySlug map[string]*Word
	byCEFR map[string][]string
	byBand map[string][]string
	lower  []string
}

var (
	vmu   sync.Mutex
	vocab = map[string]*Vocab{}
)

// Dict — словарь языка плагина; nil, если языка нет.
func Dict(code string) *Vocab {
	vmu.Lock()
	defer vmu.Unlock()
	if v, ok := vocab[code]; ok {
		return v
	}
	if Lang(code) == nil {
		return nil
	}
	var ws []*Word
	if err := Load("vocab_"+code, &ws); err != nil {
		panic(err)
	}
	v := &Vocab{Code: code, Words: ws, bySlug: make(map[string]*Word, len(ws)), byCEFR: map[string][]string{}, byBand: map[string][]string{}}
	for _, w := range ws {
		v.Slugs = append(v.Slugs, w.Slug)
		v.bySlug[w.Slug] = w
		v.byCEFR[w.CEFR] = append(v.byCEFR[w.CEFR], w.Slug)
		v.byBand[w.Band] = append(v.byBand[w.Band], w.Slug)
		v.lower = append(v.lower, strings.ToLower(w.Lemma))
	}
	vocab[code] = v
	return v
}

func (v *Vocab) Word(slug string) *Word { return v.bySlug[slug] }

// ByCEFR и ByBand возвращают копии, которые можно менять.
func (v *Vocab) ByCEFR(level string) []string { return append([]string{}, v.byCEFR[level]...) }
func (v *Vocab) ByBand(band string) []string  { return append([]string{}, v.byBand[band]...) }
func (v *Vocab) All() []string                { return append([]string{}, v.Slugs...) }

func (v *Vocab) Search(q string) []*Word {
	q = strings.ToLower(q)
	out := []*Word{}
	for i, l := range v.lower {
		if strings.Contains(l, q) {
			out = append(out, v.Words[i])
		}
	}
	return out
}

type Grammar struct {
	Levels  []map[string]any `json:"levels"`
	Lessons []map[string]any `json:"lessons"`
	Tables  []map[string]any `json:"tables"`
	Bridges map[string]any   `json:"bridges"`
}

// GrammarOf — грамматика плагина; nil для английского.
func GrammarOf(code string) *Grammar {
	if !Has("grammar_" + code) {
		return nil
	}
	return Cached[*Grammar]("grammar_" + code)
}
