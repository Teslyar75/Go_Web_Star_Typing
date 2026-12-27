package api

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/content"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/store"
)

var achLangs = []string{"en", "de", "fr", "es", "it"}

const achBefore = "-before"

type achRule struct {
	id, group, metric, text string
	need                    int
	arg                     any
}

func achR(id, group, metric string, need int, text string, arg any) achRule {
	if text == "" {
		text = metric
	}
	if arg == nil {
		arg = need
	}
	return achRule{id, group, metric, text, need, arg}
}

var achGeneral, achLanguage = func() ([]achRule, []achRule) {
	g := []achRule{
		achR("mission_first", "typing", "missions", 1, "mission", nil),
		achR("missions_3star", "typing", "missions_3star", 5, "mission_stars", nil),
		achR("missions_20", "typing", "missions", 20, "missions_all", nil),
	}
	add := func(dst *[]achRule, group, metric string, ns ...int) {
		for _, n := range ns {
			*dst = append(*dst, achR(fmt.Sprintf("%s_%d", metric, n), group, metric, n, "", nil))
		}
	}
	add(&g, "typing", "book", 25, 50, 100)
	add(&g, "typing", "cpm", 200, 300)
	add(&g, "typing", "clean", 200, 300)
	add(&g, "typing", "acc", 98)
	g = append(g, achR("typing_7", "typing", "typing_days", 7, "", nil))
	add(&g, "reading", "read", 500)
	add(&g, "reading", "schulte", 35)
	add(&g, "days", "days", 7, 30)
	g = append(g, achR("comeback", "days", "comeback", 1, "", nil))
	for _, r := range enStarRanks[1:] {
		g = append(g, achR(fmt.Sprintf("rank_%d", r.at), "rank", "xp", r.at, "rank", r.name))
	}
	l := []achRule{achR("first_step", "lang", "answers", 1, "first_step", nil)}
	add(&l, "lang", "known", 10, 100, 500, 1000)
	l = append(l, achR("set_1000", "lang", "set_1000", 1, "", nil))
	add(&l, "lang", "streak", 3, 7, 30)
	l = append(l,
		achR("perfect_session", "lang", "perfect", 10, "", nil),
		achR("speaker", "lang", "speaker", 50, "", nil),
		achR("reviewer", "lang", "reviewer", 7, "", nil),
		achR("dictation_7", "lang", "dictation", 7, "", nil),
		achR("gender_100", "lang", "gender", 100, "", nil),
		achR("hard_word", "lang", "hard_word", 1, "", nil),
	)
	for _, x := range []string{"A1", "A2", "B1", "B2", "C1", "C2"} {
		l = append(l, achR("level_"+strings.ToLower(x), "lang", "level_"+x, 1, "level", x))
	}
	return g, l
}()

func achFits(r achRule, lang string) bool { return !(r.metric == "gender" && lang == "en") }

func achRuleOf(key string) (achRule, bool) {
	i := strings.LastIndex(key, ":")
	lang, id := "", key
	list := achGeneral
	if i >= 0 {
		lang, id = key[:i], key[i+1:]
	}
	if lang != "" {
		if !slices.Contains(achLangs, lang) {
			return achRule{}, false
		}
		list = achLanguage
	}
	for _, r := range list {
		if r.id == id {
			return r, lang == "" || achFits(r, lang)
		}
	}
	return achRule{}, false
}

type achKey struct {
	key, lang string
	r         achRule
}

func (k achKey) fact() string {
	if k.lang == "" {
		return k.r.metric
	}
	return k.lang + ":" + k.r.metric
}

func achRules(langs map[string]bool) []achKey {
	out := []achKey{}
	for _, r := range achGeneral {
		out = append(out, achKey{r.id, "", r})
	}
	for _, l := range achLangs {
		if !langs[l] {
			continue
		}
		for _, r := range achLanguage {
			if achFits(r, l) {
				out = append(out, achKey{l + ":" + r.id, l, r})
			}
		}
	}
	return out
}

func (r achRule) meets(v float64) bool {
	if r.metric == "schulte" {
		return v > 0 && v < float64(r.need)
	}
	return v >= float64(r.need)
}

func achRound(v float64) int { return int(math.RoundToEven(v)) }

type achPoint struct {
	day string
	v   float64
}

// achFact — число или ряд «день, значение».
type achFact struct {
	series bool
	pts    []achPoint
}

func achOne(v float64) achFact     { return achFact{false, []achPoint{{"", v}}} }
func achMany(p []achPoint) achFact { return achFact{true, p} }

type achGot struct {
	day    string
	value  int
	source string
}

func achCheck(facts map[string]achFact, have map[string]bool, add func(string, achGot)) {
	all := map[string]bool{}
	for _, l := range achLangs {
		all[l] = true
	}
	for _, k := range achRules(all) {
		f, ok := facts[k.fact()]
		if !ok || have[k.key] {
			continue
		}
		var best *achPoint
		for i, p := range f.pts {
			if k.r.meets(p.v) && (best == nil || p.day < best.day) {
				best = &f.pts[i]
			}
		}
		if best != nil {
			add(k.key, achGot{day: best.day, value: achRound(best.v)})
		}
	}
}

func achCounted(days []string) achFact {
	ds := make([]string, len(days))
	for i, d := range days {
		ds[i] = cut(d, 10)
	}
	sort.Strings(ds)
	pts := make([]achPoint, len(ds))
	for i, d := range ds {
		pts[i] = achPoint{d, float64(i + 1)}
	}
	return achMany(pts)
}

// achTally — счётчики по журналу; формат хранения совпадает с эталоном.
type achTally struct {
	Sets  map[string][][2]int          `json:"sets"`
	Runs  map[string]int               `json:"runs"`
	Best  map[string]int               `json:"best"`
	Hard  map[string]map[string][2]int `json:"hard"`
	Clean map[string][]string          `json:"clean"`

	have map[string]bool
	got  map[string]achGot
	seq  []string
	day  string
}

func achLoadTally(s string) *achTally {
	t := &achTally{}
	if json.Unmarshal([]byte(s), t) != nil {
		t = &achTally{}
	}
	if t.Sets == nil {
		t.Sets = map[string][][2]int{}
	}
	if t.Runs == nil {
		t.Runs = map[string]int{}
	}
	if t.Best == nil {
		t.Best = map[string]int{}
	}
	if t.Hard == nil {
		t.Hard = map[string]map[string][2]int{}
	}
	if t.Clean == nil {
		t.Clean = map[string][]string{}
	}
	return t
}

func (t *achTally) langs() map[string]bool {
	out := map[string]bool{}
	for name := range t.Sets {
		if l, ok := strings.CutPrefix(name, "lang:"); ok {
			out[l] = true
		}
	}
	return out
}

func achName(lang, s string) string {
	if lang == "" {
		return s
	}
	return lang + ":" + s
}

func (t *achTally) win(lang, id string, v int) {
	k := achName(lang, id)
	if _, ok := t.got[k]; ok || t.have[k] {
		return
	}
	if _, ok := achRuleOf(k); ok {
		t.got[k] = achGot{day: t.day, value: v}
		t.seq = append(t.seq, k)
	}
}

func (t *achTally) reach(lang, metric, id string, v, need int) {
	n := achName(lang, metric)
	t.Best[n] = max(v, t.Best[n])
	if v >= need {
		t.win(lang, id, v)
	}
}

func (t *achTally) run(lang, metric, id string, ok bool, need int) {
	n := achName(lang, metric)
	v := 0
	if ok {
		v = t.Runs[n] + 1
	}
	t.Runs[n] = v
	t.reach(lang, metric, id, v, need)
}

type achSet struct {
	metric, id string
	needs      []int
}

var achSets = map[string]achSet{
	"days":   {"days", "days_%d", []int{7, 30}},
	"typing": {"typing_days", "typing_%d", []int{7}},
	"lang":   {"streak", "streak_%d", []int{3, 7, 30}},
	"review": {"reviewer", "reviewer", []int{7}},
}

func (t *achTally) addDay(name, lang, kind string, n int) {
	s := achSets[kind]
	days := t.Sets[name]
	before := 0
	for _, d := range days {
		if d[1] < n {
			before = max(before, d[1])
		}
	}
	for _, d := range days {
		if d[0] <= n && n <= d[1] {
			return
		}
	}
	if kind == "days" && before > 0 && n-before > 7 {
		t.win("", "comeback", n-before)
	}
	span := [2]int{n, n}
	next := [][2]int{}
	for _, d := range days {
		switch {
		case d[1] == n-1:
			span[0] = d[0]
		case d[0] == n+1:
			span[1] = d[1]
		default:
			next = append(next, d)
		}
	}
	next = append(next, span)
	sort.Slice(next, func(i, j int) bool { return next[i][0] < next[j][0] })
	t.Sets[name] = next
	size := span[1] - span[0] + 1
	for _, need := range s.needs {
		id := s.id
		if strings.Contains(id, "%d") {
			id = fmt.Sprintf(id, need)
		}
		t.reach(lang, s.metric, id, size, need)
	}
}

func (t *achTally) feed(e M, have map[string]bool) map[string]achGot {
	t.have, t.got, t.seq, t.day = have, map[string]achGot{}, nil, cut(str(e["day"]), 10)
	n := ordinal(t.day)
	if n == 0 {
		return t.got
	}
	lang, sec := str(e["lang"]), str(e["section"])
	t.addDay("days", "", "days", n)
	if sec == "typing" {
		t.addDay("typing", "", "typing", n)
		return t.got
	}
	if !slices.Contains(achLangs, lang) {
		return t.got
	}
	t.addDay("lang:"+lang, lang, "lang", n)
	t.win(lang, "first_step", 1)
	if sec == "review" {
		t.addDay("review:"+lang, lang, "review", n)
	}
	score, ref := integer(e["score"]), str(e["ref"])
	if sec == "speaking" && score >= 85 {
		t.reach(lang, "speaker", "speaker", t.Best[lang+":speaker"]+1, 50)
	}
	if sec == "dictation" && e["score"] != nil && score == 100 && !have[lang+":dictation_7"] {
		refs := t.Clean[lang]
		if refs == nil {
			refs = []string{}
			t.Clean[lang] = refs
		}
		if !slices.Contains(refs, ref) {
			refs = append(refs, ref)
			t.Clean[lang] = refs
			t.reach(lang, "dictation", "dictation_7", len(refs), 7)
		}
	}
	if e["ok"] == nil {
		return t.got
	}
	ok := truthy(e["ok"])
	t.run(lang, "perfect", "perfect_session", ok, 10)
	if sec == "gender" {
		t.run(lang, "gender", "gender_100", ok, 100)
	}
	if ref != "" {
		if have[lang+":hard_word"] {
			delete(t.Hard, lang)
		} else {
			box := t.Hard[lang]
			if box == nil {
				box = map[string][2]int{}
				t.Hard[lang] = box
			}
			h := box[ref]
			if !ok {
				box[ref] = [2]int{h[0] + 1, 0}
			} else if h[0] > 0 {
				box[ref] = [2]int{h[0], h[1] + 1}
				if h[0] >= 3 && h[1]+1 >= 3 {
					t.win(lang, "hard_word", 1)
				}
			}
		}
	}
	return t.got
}

func achView(got map[string]achGot, values map[string]achFact, langs map[string]bool) []M {
	ls := map[string]bool{}
	for l := range langs {
		ls[l] = true
	}
	for k := range got {
		if l, _, ok := strings.Cut(k, ":"); ok {
			ls[l] = true
		}
	}
	out := []M{}
	for _, k := range achRules(ls) {
		mine, earned := got[k.key]
		var value any
		if earned {
			value = mine.value
		} else if f, ok := values[k.fact()]; ok && len(f.pts) > 0 {
			v := f.pts[0].v
			for _, p := range f.pts[1:] {
				if k.r.metric == "schulte" {
					v = min(v, p.v)
				} else {
					v = max(v, p.v)
				}
			}
			value = achRound(v)
		}
		out = append(out, M{
			"key": k.key, "id": k.r.id, "lang": k.lang, "group": k.r.group, "text": k.r.text,
			"metric": k.r.metric, "arg": k.r.arg, "need": k.r.need, "earned": earned,
			"day": mine.day, "source": mine.source, "value": value,
		})
	}
	return out
}

func achDay(v any) string {
	t := store.ParseStamp(str(v))
	if t.IsZero() {
		return ""
	}
	return t.Local().Format("2006-01-02")
}

const achLearned = `pilot_id=? AND (known=1 OR bin='learned' OR interval>=21)`

func (c *ctx) achStamp(p *store.Pilot) (string, error) {
	r, err := c.row(`SELECT
		COALESCE((SELECT MAX(id) FROM study_events WHERE pilot_id=?1),0) AS e,
		COALESCE((SELECT MAX(id) FROM typing_sessions WHERE pilot_id=?1),0) AS t,
		COALESCE((SELECT MAX(id) FROM speed_results WHERE pilot_id=?1),0) AS s,
		COALESCE((SELECT SUM(best_stars) FROM drill_progress WHERE pilot_id=?1),0) AS d,
		(SELECT COUNT(*) FROM card_progress WHERE pilot_id=?1 AND (known=1 OR bin='learned' OR interval>=21)) AS c,
		(SELECT COUNT(*) FROM language_word_progress WHERE pilot_id=?1 AND known=1) AS w,
		COALESCE((SELECT MAX(updated_at) FROM language_progress WHERE pilot_id=?1),'') AS u`, p.ID)
	if err != nil {
		return "", err
	}
	u := str(r["u"])
	if t := store.ParseStamp(u); !t.IsZero() {
		u = t.Format("2006-01-02 15:04:05")
		if t.Nanosecond() != 0 {
			u = t.Format("2006-01-02 15:04:05.000000")
		}
	}
	return cut(fmt.Sprintf("%d|%d|%d|%d|%d|%d|%d|%s", p.XP, integer(r["e"]), integer(r["t"]), integer(r["s"]),
		integer(r["d"]), integer(r["c"]), integer(r["w"]), u), 160), nil
}

func (c *ctx) achFacts(p *store.Pilot) (map[string]achFact, error) {
	pid := p.ID
	runs, err := c.rows(`SELECT created_at, cpm, acc FROM typing_sessions WHERE pilot_id=? AND chars>=30`, pid)
	if err != nil {
		return nil, err
	}
	var cpm, clean, acc []achPoint
	for _, r := range runs {
		d, v, a := achDay(r["created_at"]), num(r["cpm"]), num(r["acc"])
		cpm = append(cpm, achPoint{d, v})
		acc = append(acc, achPoint{d, a})
		if a >= 97 {
			clean = append(clean, achPoint{d, v})
		}
	}
	stars, err := c.rows(`SELECT best_stars FROM drill_progress WHERE pilot_id=?`, pid)
	if err != nil {
		return nil, err
	}
	m, m3 := 0.0, 0.0
	for _, s := range stars {
		n := integer(s["best_stars"])
		if n > 0 {
			m++
		}
		if n >= 3 {
			m3++
		}
	}
	speed, err := c.rows(`SELECT created_at, mode, wpm, words, score FROM speed_results WHERE pilot_id=?`, pid)
	if err != nil {
		return nil, err
	}
	var read, schulte []achPoint
	for _, s := range speed {
		d, wpm, sc := achDay(s["created_at"]), num(s["wpm"]), num(s["score"])
		if wpm != 0 && sc > 0 && sc < wpm {
			read = append(read, achPoint{d, sc})
		}
		if str(s["mode"]) == "schulte" && integer(s["words"]) == 25 && s["score"] != nil {
			schulte = append(schulte, achPoint{d, sc})
		}
	}
	out := map[string]achFact{
		"cpm": achMany(cpm), "clean": achMany(clean), "acc": achMany(acc),
		"missions": achOne(m), "missions_3star": achOne(m3), "xp": achOne(float64(p.XP)),
		"read": achMany(read), "schulte": achMany(schulte),
	}
	known, err := c.count(`SELECT COUNT(*) FROM card_progress WHERE `+achLearned, pid)
	if err != nil {
		return nil, err
	}
	if known > 0 {
		out["en:known"] = achOne(float64(known))
		if known >= 1000 {
			top, err := c.count(`SELECT COUNT(*) FROM card_progress JOIN vocab_words ON vocab_words.id=card_progress.word_id
				WHERE card_progress.pilot_id=? AND (card_progress.known=1 OR card_progress.bin='learned' OR card_progress.interval>=21)
				AND vocab_words.rank BETWEEN 1 AND 1000`, pid)
			if err != nil {
				return nil, err
			}
			out["en:set_1000"] = achOne(float64(b2i(top >= 1000)))
		}
	}
	words := map[string]map[string]bool{}
	box := func(l string) map[string]bool {
		if words[l] == nil {
			words[l] = map[string]bool{}
		}
		return words[l]
	}
	ws, err := c.rows(`SELECT language, slug FROM language_word_progress WHERE pilot_id=? AND known=1`, pid)
	if err != nil {
		return nil, err
	}
	for _, w := range ws {
		box(str(w["language"]))[str(w["slug"])] = true
	}
	ps, err := c.rows(`SELECT language, data FROM language_progress WHERE pilot_id=?`, pid)
	if err != nil {
		return nil, err
	}
	for _, r := range ps {
		l := str(r["language"])
		if !slices.Contains(achLangs, l) {
			continue
		}
		data := parseObj(str(r["data"]))
		mine := box(l)
		for s, cd := range obj(data["cards"]) {
			if cm, ok := cd.(M); ok && num(cm["interval"]) >= 21 {
				mine[s] = true
			}
		}
		wd := obj(data["words"])
		days := make([]string, 0, len(mine))
		for s := range mine {
			days = append(days, str(obj(wd[s])["known_at"]))
		}
		out[l+":known"] = achCounted(days)
	}
	for l, mine := range words {
		if _, ok := out[l+":known"]; !ok {
			out[l+":known"] = achOne(float64(len(mine)))
		}
		if len(mine) >= 1000 {
			whole := false
			if v := content.Dict(l); v != nil {
				set := uniq(v.ByBand("top-1000"))
				whole = len(set) >= 1000
				for _, s := range set {
					if !mine[s] {
						whole = false
						break
					}
				}
			}
			out[l+":set_1000"] = achOne(float64(b2i(whole)))
		}
	}
	return out, nil
}

func (c *ctx) achRows(pid int64) ([]M, map[string]M, error) {
	rs, err := c.rows(`SELECT id, achievement_id, earned_at, value, source FROM pilot_achievements WHERE pilot_id=? ORDER BY id`, pid)
	if err != nil {
		return nil, nil, err
	}
	by := map[string]M{}
	for _, r := range rs {
		by[str(r["achievement_id"])] = r
	}
	return rs, by, nil
}

func achGotOf(rs []M) map[string]achGot {
	out := map[string]achGot{}
	for _, r := range rs {
		k := str(r["achievement_id"])
		if _, ok := achRuleOf(k); !ok {
			continue
		}
		src := str(r["source"])
		d := cut(str(r["earned_at"]), 10)
		if s, ok := strings.CutSuffix(src, achBefore); ok {
			src, d = s, ""
		}
		out[k] = achGot{d, integer(r["value"]), src}
	}
	return out
}

func achNoon(day string) string { return day + " 12:00:00.000000" }

func (c *ctx) achSave(pid int64, key, day string, value int, source string) error {
	at := nowStamp()
	if day != "" {
		at = achNoon(day)
	} else {
		source += achBefore
	}
	return c.exec(`INSERT OR IGNORE INTO pilot_achievements(pilot_id, achievement_id, earned_at, value, source) VALUES(?,?,?,?,?)`,
		pid, key, at, value, source)
}

var achMu sync.Mutex

// achEvaluate дочитывает журнал и записывает новое; nil — с прошлого раза ничего не изменилось.
func (c *ctx) achEvaluate(force bool) (map[string]achFact, error) {
	p := c.opt()
	if p == nil {
		return nil, nil
	}
	achMu.Lock()
	defer achMu.Unlock()
	// Опыт мог измениться в этом же запросе.
	xp, err := c.count(`SELECT xp FROM pilots WHERE id=?`, p.ID)
	if err != nil {
		return nil, err
	}
	cur := *p
	cur.XP = xp
	p = &cur
	st, err := c.row(`SELECT last_event, told, stamp, tally, ready FROM achievement_state WHERE pilot_id=?`, p.ID)
	if err != nil {
		return nil, err
	}
	stamp, err := c.achStamp(p)
	if err != nil {
		return nil, err
	}
	if st != nil && truthy(st["ready"]) && str(st["stamp"]) == stamp && !force {
		return nil, nil
	}
	first := st == nil || !truthy(st["ready"])
	if st == nil {
		if err := c.exec(`INSERT OR IGNORE INTO achievement_state(pilot_id, last_event, told, stamp, tally, ready) VALUES(?,0,0,'','{}',0)`, p.ID); err != nil {
			return nil, err
		}
		st = M{"tally": "{}"}
	}
	_, rows, err := c.achRows(p.ID)
	if err != nil {
		return nil, err
	}
	have := map[string]bool{}
	for k, r := range rows {
		if strings.HasPrefix(str(r["source"]), "server") {
			have[k] = true
		}
	}
	tally := achLoadTally(str(st["tally"]))
	last := int64(integer(st["last_event"]))
	order := "id"
	if first {
		order = "done_at, id"
	}
	events, err := c.rows(`SELECT id, day, section, lang, ref, ok, score FROM study_events WHERE pilot_id=? AND id>? ORDER BY `+order, p.ID, last)
	if err != nil {
		return nil, err
	}
	fresh := map[string]achGot{}
	var keys []string
	add := func(k string, g achGot) {
		fresh[k], have[k] = g, true
		keys = append(keys, k)
	}
	for _, e := range events {
		got := tally.feed(e, have)
		for _, k := range tally.seq {
			add(k, got[k])
		}
		last = max(last, int64(integer(e["id"])))
	}
	found, err := c.achFacts(p)
	if err != nil {
		return nil, err
	}
	achCheck(found, have, func(k string, g achGot) {
		if g.day == "" && !first {
			g.day = today()
		}
		add(k, g)
	})
	for _, k := range keys {
		g := fresh[k]
		if r, ok := rows[k]; ok {
			src := "server"
			if strings.HasSuffix(str(r["source"]), achBefore) {
				src += achBefore
			}
			err = c.exec(`UPDATE pilot_achievements SET source=? WHERE id=?`, src, r["id"])
		} else {
			err = c.achSave(p.ID, k, g.day, g.value, "server")
		}
		if err != nil {
			return nil, err
		}
	}
	told := integer(st["told"])
	if first {
		if told, err = c.count(`SELECT MAX(id) FROM pilot_achievements WHERE pilot_id=?`, p.ID); err != nil {
			return nil, err
		}
	}
	if err := c.exec(`UPDATE achievement_state SET last_event=?, told=?, stamp=?, tally=?, ready=1 WHERE pilot_id=?`,
		last, told, stamp, toJSON(tally), p.ID); err != nil {
		return nil, err
	}
	out := map[string]achFact{}
	for k, v := range tally.Best {
		out[k] = achOne(float64(v))
	}
	for k, v := range found {
		out[k] = v
	}
	return out, nil
}

// achGrant записывает достижение, которое видит только сам раздел.
func (c *ctx) achGrant(key string) error {
	pid := c.pid()
	r, ok := achRuleOf(key)
	if pid == 0 || !ok {
		return nil
	}
	row, err := c.row(`SELECT id, source FROM pilot_achievements WHERE pilot_id=? AND achievement_id=?`, pid, key)
	if err != nil {
		return err
	}
	if row == nil {
		return c.achSave(pid, key, today(), r.need, "server")
	}
	src := str(row["source"])
	if strings.HasPrefix(src, "server") {
		return nil
	}
	return c.exec(`UPDATE pilot_achievements SET source=? WHERE id=?`, strings.ReplaceAll(src, "device", "server"), row["id"])
}

func (c *ctx) achEarned() (map[string]achGot, error) {
	if _, err := c.achEvaluate(false); err != nil {
		return nil, err
	}
	rs, _, err := c.achRows(c.pid())
	if err != nil {
		return nil, err
	}
	return achGotOf(rs), nil
}

var achSecret = regexp.MustCompile(`hash|apekey|api_key|secret|token`)

var achService = map[string]bool{"account_link_codes": true, "account_pilots": true, "pilot_summary": true, "achievement_state": true, "github_logins": true}

// achExport — все данные пилота одним объектом, без ключей и паролей.
func (c *ctx) achExport(pid int64) (M, error) {
	tables, err := c.strs(`SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' ORDER BY rowid`)
	if err != nil {
		return nil, err
	}
	cols := map[string][]string{}
	bools := map[string]map[string]bool{}
	for _, t := range tables {
		info, err := c.rows(`SELECT name, type FROM pragma_table_info(?)`, t)
		if err != nil {
			return nil, err
		}
		bools[t] = map[string]bool{}
		for _, i := range info {
			n := str(i["name"])
			cols[t] = append(cols[t], n)
			if strings.EqualFold(str(i["type"]), "BOOLEAN") {
				bools[t][n] = true
			}
		}
	}
	load := func(t, where string, args ...any) ([]M, error) {
		sel := []string{}
		for _, n := range cols[t] {
			if !achSecret.MatchString(n) {
				sel = append(sel, `"`+n+`"`)
			}
		}
		rs, err := c.rows(`SELECT `+strings.Join(sel, ",")+` FROM "`+t+`" WHERE `+where, args...)
		for _, r := range rs {
			for n := range bools[t] {
				if v, ok := r[n]; ok && v != nil {
					r[n] = truthy(v)
				}
			}
		}
		return rs, err
	}
	me, err := load("pilots", "id=?", pid)
	if err != nil || len(me) == 0 {
		return nil, fmt.Errorf("export pilot: %v", err)
	}
	out := M{"format": "star-typing-data", "version": 1, "pilot": me[0]}
	put := func(t, where string, args ...any) error {
		if achService[t] {
			return nil
		}
		rs, err := load(t, where, args...)
		if err != nil || len(rs) == 0 {
			return err
		}
		prev, _ := out[t].([]M)
		out[t] = append(prev, rs...)
		return nil
	}
	for _, t := range tables {
		if slices.Contains(cols[t], "pilot_id") {
			if err := put(t, "pilot_id=?", pid); err != nil {
				return nil, err
			}
		}
	}
	extra := []struct {
		t, col, where string
		arg           any
	}{
		{"english_list_items", "list_id", "list_id IN (SELECT id FROM english_lists WHERE pilot_id=?)", pid},
		{"teacher_groups", "teacher_id", "teacher_id=?", pid},
		{"comm_messages", "author_id", "author_id=?", pid},
		{"terminal_progress", "owner_key", "owner_key=?", fmt.Sprintf("pilot:%d", pid)},
	}
	for _, x := range extra {
		if slices.Contains(cols[x.t], x.col) {
			if err := put(x.t, x.where, x.arg); err != nil {
				return nil, err
			}
		}
	}
	err = put("texts", `id IN (SELECT text_id FROM pilot_texts WHERE pilot_id=?1)
		AND id NOT IN (SELECT text_id FROM pilot_texts WHERE pilot_id!=?1) AND COALESCE(is_public,0)=0`, pid)
	return out, err
}

func init() {
	const base = "/api/achievements"
	on("GET", base, func(c *ctx) (any, error) {
		p, err := c.me()
		if err != nil {
			return nil, err
		}
		values, err := c.achEvaluate(true)
		if err != nil {
			return nil, err
		}
		st, err := c.row(`SELECT tally FROM achievement_state WHERE pilot_id=?`, p.ID)
		if err != nil {
			return nil, err
		}
		langs := achLoadTally(str(st["tally"])).langs()
		for k, f := range values {
			if l, ok := strings.CutSuffix(k, ":known"); ok && len(f.pts) > 0 && (f.series || f.pts[0].v != 0) {
				langs[l] = true
			}
		}
		if l := c.q("lang"); slices.Contains(achLangs, l) {
			langs[l] = true
		}
		rs, _, err := c.achRows(p.ID)
		if err != nil {
			return nil, err
		}
		items := achView(achGotOf(rs), values, langs)
		done := 0
		for _, x := range items {
			if x["earned"] == true {
				done++
			}
		}
		return M{"items": items, "done": done, "total": len(items), "in_rating": p.InRating}, nil
	})
	on("POST", base+"/check", func(c *ctx) (any, error) {
		p, err := c.me()
		if err != nil {
			return nil, err
		}
		if _, err := c.achEvaluate(false); err != nil {
			return nil, err
		}
		achMu.Lock()
		defer achMu.Unlock()
		told, err := c.count(`SELECT told FROM achievement_state WHERE pilot_id=?`, p.ID)
		if err != nil {
			return nil, err
		}
		rs, err := c.rows(`SELECT id, achievement_id, earned_at, value, source FROM pilot_achievements WHERE pilot_id=? AND id>? ORDER BY id`, p.ID, told)
		if err != nil {
			return nil, err
		}
		out := []M{}
		if len(rs) == 0 {
			return M{"new": out}, nil
		}
		if err := c.exec(`UPDATE achievement_state SET told=? WHERE pilot_id=?`, rs[len(rs)-1]["id"], p.ID); err != nil {
			return nil, err
		}
		mine := []M{}
		for _, r := range rs {
			if str(r["source"]) == "server" {
				mine = append(mine, r)
			}
		}
		for _, x := range achView(achGotOf(mine), nil, nil) {
			if x["earned"] == true {
				out = append(out, x)
			}
		}
		return M{"new": out}, nil
	})
	on("POST", base, func(c *ctx) (any, error) {
		p, err := c.me()
		if err != nil {
			return nil, err
		}
		var b struct {
			Items []struct {
				Key   *string `json:"key"`
				Day   string  `json:"day"`
				Value float64 `json:"value"`
			} `json:"items"`
		}
		if err := c.bind(&b); err != nil {
			return nil, err
		}
		if b.Items == nil || len(b.Items) > 1000 {
			return nil, herr(422, "invalid items")
		}
		for _, x := range b.Items {
			if x.Key == nil || rlen(*x.Key) > 64 || rlen(x.Day) > 10 || x.Value < 0 || x.Value > 1e9 {
				return nil, herr(422, "invalid item")
			}
		}
		if _, err := c.achEvaluate(false); err != nil {
			return nil, err
		}
		_, rows, err := c.achRows(p.ID)
		if err != nil {
			return nil, err
		}
		limit := time.Now().AddDate(0, 0, 1).Format("2006-01-02")
		for _, x := range b.Items {
			k := *x.Key
			r, ok := achRuleOf(k)
			if !ok || !r.meets(x.Value) {
				continue
			}
			day := ""
			if ordinal(x.Day) > 0 && "2000" < x.Day && x.Day <= limit {
				day = x.Day
			}
			row := rows[k]
			if row == nil {
				if err := c.achSave(p.ID, k, day, achRound(x.Value), "device"); err != nil {
					return nil, err
				}
				continue
			}
			src := str(row["source"])
			if day != "" && (strings.HasSuffix(src, achBefore) || day < cut(str(row["earned_at"]), 10)) {
				src = strings.TrimSuffix(src, achBefore)
				row["earned_at"], row["source"] = achNoon(day), src
				if err := c.exec(`UPDATE pilot_achievements SET earned_at=?, source=? WHERE id=?`, row["earned_at"], src, row["id"]); err != nil {
					return nil, err
				}
			}
		}
		rs, _, err := c.achRows(p.ID)
		if err != nil {
			return nil, err
		}
		got := achGotOf(rs)
		items := []M{}
		for _, r := range rs {
			k := str(r["achievement_id"])
			if g, ok := got[k]; ok {
				items = append(items, M{"key": k, "day": g.day, "value": g.value, "source": g.source})
			}
		}
		return M{"items": items}, nil
	})
	on("PUT", base+"/rating", func(c *ctx) (any, error) {
		p, err := c.me()
		if err != nil {
			return nil, err
		}
		var b struct {
			On *bool `json:"on"`
		}
		if err := c.bind(&b); err != nil {
			return nil, err
		}
		if b.On == nil {
			return nil, herr(422, "on required")
		}
		if err := c.exec(`UPDATE pilots SET in_rating=? WHERE id=?`, b2i(*b.On), p.ID); err != nil {
			return nil, err
		}
		return M{"in_rating": *b.On}, nil
	})
	on("GET", base+"/data", func(c *ctx) (any, error) {
		p, err := c.me()
		if err != nil {
			return nil, err
		}
		out, err := c.achExport(p.ID)
		if err != nil {
			return nil, err
		}
		var b strings.Builder
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", " ")
		if err := enc.Encode(out); err != nil {
			return nil, err
		}
		c.w.Header().Set("Content-Type", "application/json")
		c.w.Header().Set("Content-Disposition", `attachment; filename="star-typing-data.json"`)
		_, _ = c.w.Write([]byte(b.String()))
		return handled, nil
	})
}
