package api

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	labDay           = 86400.0
	labFloor         = 0.28
	labKnownInterval = 21
	labVerbOK        = 80
	labBookWordEdges = 40
	labSnapVersion   = 1
	labSnapChunk     = 200
	labNeighborBatch = 20
)

var (
	labSkills      = []string{"en", "read", "type"}
	labCPMSteps    = []int{100, 150, 200, 250, 300, 350, 400, 500}
	labAccSteps    = []int{90, 95, 97, 98, 99}
	labWPMSteps    = []int{150, 200, 250, 300, 400, 500, 600, 800}
	labWordRE      = regexp.MustCompile(`[a-z]+(?:'[a-z]+)?`)
	labCefrIdx     = sync.OnceValue(labBuildCefrIndex)
	labVerbByLemma func() map[string]*epVerb
)

func init() {
	labVerbByLemma = func() map[string]*epVerb {
		m := map[string]*epVerb{}
		for _, v := range epAllVerbs() {
			if v != nil && v.Lemma != "" {
				m[v.Lemma] = v
			}
		}
		return m
	}
}

type labNode struct {
	ID, Kind, Skill, Label, Group, Detail string
	Last                                  *float64
	Strength                              float64
	Count                                 int
	hasCount                              bool
}

type labGraph struct {
	Nodes      []labNode
	Edges      [][2]int
	ActiveDays map[string]bool
	Gaps       []string
	Demo       bool
	Mode       string
	Focus      string
	ix         map[string]int
}

func labBuildCefrIndex() map[string][3]string {
	idx := map[string][3]string{}
	for _, l := range epLevels {
		lvl := l[0]
		for _, w := range epCefrWords(lvl) {
			if w.Slug == "" {
				continue
			}
			topic := w.Topic
			idx[w.Slug] = [3]string{lvl, topic, topic}
		}
	}
	return idx
}

func labDayTS(day string) *float64 {
	if day == "" || len(day) < 10 {
		return nil
	}
	t, err := time.ParseInLocation("2006-01-02", day[:10], time.Local)
	if err != nil {
		return nil
	}
	ts := float64(t.Unix()) + 12*3600
	return &ts
}

func labStabilityDays(strength float64) float64 {
	return 3.0 * math.Pow(1.0+math.Max(0, strength), 1.3)
}

func labFreshness(last *float64, strength, now float64) float64 {
	if last == nil {
		return 0.55
	}
	days := math.Max(0, (now-*last)/labDay)
	return labFloor + (1-labFloor)*math.Exp(-days/labStabilityDays(strength))
}

func labEntityState(active map[string]bool, totalStars int, now float64) M {
	today := time.Unix(int64(now), 0)
	recent := 0
	for i := 0; i < 14; i++ {
		if active[today.AddDate(0, 0, -i).Format("2006-01-02")] {
			recent++
		}
	}
	quiet := 0
	for quiet < 365 {
		if active[today.AddDate(0, 0, -quiet).Format("2006-01-02")] {
			break
		}
		quiet++
	}
	if len(active) == 0 {
		quiet = -1
	}
	vitality := float64(recent) / 14.0
	if quiet > 2 {
		vitality *= math.Pow(0.5, float64(quiet-2)/4)
	}
	if vitality < 0.08 {
		vitality = 0.08
	}
	if vitality > 1 {
		vitality = 1
	}
	return M{
		"vitality": round4(vitality, 3), "quiet_days": quiet, "recent_days": recent,
		"growth": round4(math.Log1p(float64(totalStars)), 3),
	}
}

func round4(v float64, prec int) float64 {
	p := math.Pow(10, float64(prec))
	return math.Round(v*p) / p
}

func (g *labGraph) add(nid, kind, skill, label, group string, last *float64, strength float64, detail string) int {
	if g.ix == nil {
		g.ix = map[string]int{}
	}
	if i, ok := g.ix[nid]; ok {
		return i
	}
	i := len(g.Nodes)
	g.ix[nid] = i
	g.Nodes = append(g.Nodes, labNode{ID: nid, Kind: kind, Skill: skill, Label: label, Group: group, Last: last, Strength: strength, Detail: detail})
	return i
}

func (g *labGraph) link(a, b string) {
	ia, oka := g.ix[a]
	ib, okb := g.ix[b]
	if !oka || !okb || ia == ib {
		return
	}
	g.Edges = append(g.Edges, [2]int{ia, ib})
}

func (g *labGraph) index(nid string) (int, bool) {
	i, ok := g.ix[nid]
	return i, ok
}

func (g *labGraph) counts() M {
	out := M{}
	for _, s := range labSkills {
		out[s] = 0
	}
	for _, n := range g.Nodes {
		out[n.Skill] = integer(out[n.Skill]) + 1
	}
	return out
}

func (g *labGraph) entity(now float64) M {
	return labEntityState(g.ActiveDays, len(g.Nodes), now)
}

func (g *labGraph) toPayload(now float64) M {
	nodes := make([]M, 0, len(g.Nodes))
	for _, n := range g.Nodes {
		row := M{"id": n.ID, "kind": n.Kind, "skill": n.Skill, "label": n.Label, "group": n.Group,
			"last": n.Last, "strength": n.Strength, "detail": n.Detail}
		row["fresh"] = round4(labFreshness(n.Last, n.Strength, now), 4)
		if n.hasCount {
			row["count"] = n.Count
		}
		nodes = append(nodes, row)
	}
	edges := make([][2]string, 0, len(g.Edges))
	for _, e := range g.Edges {
		edges = append(edges, [2]string{g.Nodes[e[0]].ID, g.Nodes[e[1]].ID})
	}
	edgeOut := make([]any, len(edges))
	for i, e := range edges {
		edgeOut[i] = []string{e[0], e[1]}
	}
	var focus any
	if g.Focus != "" {
		focus = g.Focus
	}
	gaps := g.Gaps
	if gaps == nil {
		gaps = []string{}
	}
	return M{
		"mode": g.Mode, "focus": focus, "demo": g.Demo, "gaps": gaps,
		"entity": g.entity(now), "counts": g.counts(), "nodes": nodes, "edges": edgeOut,
	}
}

func labQLast(rec M) *float64 {
	slots := obj(rec["slots"])
	var days []string
	for _, v := range slots {
		if pair, ok := v.([]any); ok && len(pair) > 1 {
			if s := str(pair[1]); s != "" {
				days = append(days, s)
			}
		}
	}
	if len(days) == 0 {
		return nil
	}
	sort.Strings(days)
	return labDayTS(days[len(days)-1])
}

func labQComplete(rec M) bool {
	if len(rec) == 0 {
		return false
	}
	goal := integer(rec["goal"])
	if goal == 0 {
		goal = 20
	}
	return len(obj(rec["slots"])) >= max(1, goal)
}

func labEnglish(g *labGraph, eng, lib M) {
	words := obj(eng["words"])
	cards := obj(eng["cards"])
	quality := obj(eng["quality"])
	learned := map[string]struct {
		last     *float64
		strength float64
	}{}
	keys := map[string]bool{}
	for k := range words {
		keys[k] = true
	}
	for k := range cards {
		keys[k] = true
	}
	for k := range quality {
		if !strings.Contains(k, ":") {
			keys[k] = true
		}
	}
	idx := labCefrIdx()
	for slug := range keys {
		w := obj(words[slug])
		c := obj(cards[slug])
		q := obj(quality[slug])
		known := truthy(w["known"]) || integer(c["interval"]) >= labKnownInterval || labQComplete(q)
		if !known {
			continue
		}
		var lasts []*float64
		if t := labDayTS(str(c["last"])); t != nil {
			lasts = append(lasts, t)
		}
		if t := labQLast(q); t != nil {
			lasts = append(lasts, t)
		}
		if t := labDayTS(str(w["known_at"])); t != nil {
			lasts = append(lasts, t)
		}
		strength := float64(integer(c["reps"])) + float64(len(obj(q["slots"])))/5
		if truthy(w["known"]) && len(c) == 0 {
			strength = math.Max(strength, 3)
		}
		var last *float64
		if len(lasts) > 0 {
			mx := *lasts[0]
			for _, t := range lasts[1:] {
				if t != nil && *t > mx {
					mx = *t
				}
			}
			last = &mx
		}
		learned[slug] = struct {
			last     *float64
			strength float64
		}{last, strength}
	}
	slugs := make([]string, 0, len(learned))
	for s := range learned {
		slugs = append(slugs, s)
	}
	sort.Strings(slugs)
	for _, slug := range slugs {
		lf := learned[slug]
		lvl, topic, topicEn := "", "", ""
		if t, ok := idx[slug]; ok {
			lvl, topic, topicEn = t[0], t[1], t[2]
		}
		te := topicEn
		if te == "" {
			te = topic
		}
		group := "en:other"
		if lvl != "" {
			group = "cefr:" + lvl + ":" + te
		}
		detail := ""
		if lvl != "" {
			detail = lvl + " · " + te
		}
		g.add("w:"+slug, "word", "en", slug, group, lf.last, lf.strength, detail)
	}
	verbs := labVerbByLemma()
	passed := map[string]int{}
	for key, score := range obj(eng["verb_scores"]) {
		parts := strings.SplitN(str(key), ":", 2)
		if integer(score) >= labVerbOK && len(parts) > 0 {
			passed[parts[0]] = max(passed[parts[0]], 1)
		}
	}
	for k, rec := range quality {
		if strings.HasPrefix(k, "verb:") && labQComplete(obj(rec)) {
			passed[k[5:]] = max(passed[k[5:]], 1)
		}
	}
	pverb := make([]string, 0, len(passed))
	for s := range passed {
		pverb = append(pverb, s)
	}
	sort.Strings(pverb)
	for _, slug := range pverb {
		v := verbs[slug]
		if v == nil {
			continue
		}
		last := labQLast(obj(quality["verb:"+slug]))
		n := passed[slug]
		g.add("v:"+slug, "verb", "en", slug, "verbs", last, float64(n), v.V2+" · "+v.V3)
		for _, form := range []string{"v2", "v3"} {
			f := ""
			if form == "v2" {
				f = v.V2
			} else {
				f = v.V3
			}
			if f != "" && f != slug {
				fid := "vf:" + slug + ":" + form
				g.add(fid, "form", "en", f, "verbs", last, float64(n), slug)
				g.link("v:"+slug, fid)
			}
		}
	}
	// book_sentences из payload (в web-БД не собирается — только sync/тесты)
	bs := obj(eng["book_sentences"])
	bcards := obj(bs["cards"])
	for tid, bookV := range obj(bs["books"]) {
		book := obj(bookV)
		var practised []M
		for _, sV := range arr(book["sentences"]) {
			s := obj(sV)
			cid := str(s["id"])
			if integer(obj(bcards[cid])["reps"]) > 0 {
				practised = append(practised, s)
			}
		}
		if len(practised) == 0 {
			continue
		}
		var lasts []*float64
		for _, s := range practised {
			if t := labDayTS(str(obj(bcards[str(s["id"])])["last"])); t != nil {
				lasts = append(lasts, t)
			}
		}
		var last *float64
		if len(lasts) > 0 {
			mx := *lasts[0]
			for _, t := range lasts[1:] {
				if *t > mx {
					mx = *t
				}
			}
			last = &mx
		}
		bid := "b:" + str(tid)
		g.add(bid, "book", "read", orS(book["title"], str(tid)), "book:"+str(tid), last, float64(len(practised))/5, str(book["author"]))
		seen := 0
		for _, s := range practised {
			for _, tok := range labWordRE.FindAllString(strings.ToLower(str(s["en"])), -1) {
				if _, ok := learned[tok]; ok && seen < labBookWordEdges {
					g.link("w:"+tok, bid)
					seen++
				}
			}
		}
	}
}

func labReading(g *labGraph, sr, lib M) {
	sess := []M{}
	for _, sV := range arr(sr["sessions"]) {
		if m, ok := sV.(M); ok {
			sess = append(sess, m)
		}
	}
	titles := map[string]M{}
	for _, tV := range arr(lib["texts"]) {
		t := obj(tV)
		titles[str(t["title"])] = t
	}
	byTitle := map[string][]M{}
	for _, s := range sess {
		byTitle[str(s["title"])] = append(byTitle[str(s["title"])], s)
	}
	for title, rows := range byTitle {
		meta := titles[title]
		if len(meta) == 0 {
			continue
		}
		bid := "b:" + str(meta["id"])
		words := 0
		var maxTS float64
		for _, r := range rows {
			words += integer(r["words"])
			maxTS = math.Max(maxTS, num(r["ts"]))
		}
		var last *float64
		if maxTS > 0 {
			last = &maxTS
		}
		g.add(bid, "book", "read", title, "book:"+str(meta["id"]), last, float64(words)/2000, str(meta["author"]))
		if i, ok := g.index(bid); ok && last != nil {
			g.Nodes[i].Last = last
		}
	}
	for _, tV := range arr(lib["texts"]) {
		t := obj(tV)
		if str(t["id"]) == "" {
			continue
		}
		bid := "b:" + str(t["id"])
		if _, ok := g.index(bid); ok {
			continue
		}
		g.add(bid, "book", "read", orS(t["title"], str(t["id"])), "book:"+str(t["id"]), labDayTS(str(t["last"])), 1, str(t["author"]))
	}
	var prev string
	for _, thr := range labWPMSteps {
		var hit []M
		for _, s := range sess {
			if num(s["eff_wpm"]) >= float64(thr) {
				hit = append(hit, s)
			}
		}
		if len(hit) == 0 {
			break
		}
		var mx float64
		for _, s := range hit {
			mx = math.Max(mx, num(s["ts"]))
		}
		nid := fmtInt("sr:wpm:", thr)
		g.add(nid, "milestone", "read", fmtInt("", thr), "sr:speed", &mx, float64(len(hit)), "eff_wpm")
		if prev != "" {
			g.link(prev, nid)
		}
		prev = nid
	}
	for ex, variants := range obj(sr["exercises"]) {
		var runs []M
		for _, recV := range obj(variants) {
			rec := obj(recV)
			for _, rV := range arr(rec["runs"]) {
				if r, ok := rV.(M); ok {
					runs = append(runs, r)
				}
			}
		}
		if len(runs) > 0 {
			var mx float64
			for _, r := range runs {
				mx = math.Max(mx, num(r["ts"]))
			}
			g.add("sr:ex:"+ex, "exercise", "read", ex, "sr:exercises", &mx, float64(len(runs))/3, "")
		}
	}
	for _, day := range arr(sr["days"]) {
		if g.ActiveDays == nil {
			g.ActiveDays = map[string]bool{}
		}
		g.ActiveDays[str(day)] = true
	}
}

func fmtInt(prefix string, n int) string {
	if prefix == "" {
		return strconvItoa(n)
	}
	return prefix + strconvItoa(n)
}

func strconvItoa(n int) string { return strconv.Itoa(n) }

func labTyping(g *labGraph, stats M) {
	runs := []M{}
	for _, rV := range arr(stats["runs"]) {
		r := obj(rV)
		if integer(r["chars"]) >= 30 {
			runs = append(runs, r)
		}
	}
	if g.ActiveDays == nil {
		g.ActiveDays = map[string]bool{}
	}
	for _, r := range runs {
		if ts := num(r["ts"]); ts > 0 {
			g.ActiveDays[time.Unix(int64(ts), 0).Format("2006-01-02")] = true
		}
	}
	type step struct {
		kind, key string
		steps     []int
	}
	for _, st := range []step{{"cpm", "cpm", labCPMSteps}, {"acc", "acc", labAccSteps}} {
		var prev string
		for _, thr := range st.steps {
			var hit []M
			for _, r := range runs {
				if num(r[st.key]) >= float64(thr) {
					hit = append(hit, r)
				}
			}
			if len(hit) == 0 {
				break
			}
			var mx float64
			for _, r := range hit {
				mx = math.Max(mx, num(r["ts"]))
			}
			lbl := strconvItoa(thr)
			if st.kind == "acc" {
				lbl += " %"
			}
			nid := "ty:" + st.kind + ":" + strconvItoa(thr)
			g.add(nid, "milestone", "type", lbl, "type:"+st.kind, &mx, float64(len(hit))/2, st.kind)
			if prev != "" {
				g.link(prev, nid)
			}
			prev = nid
		}
	}
	missions := obj(stats["missions"])
	lastByM := map[string]float64{}
	for _, r := range runs {
		if m := str(r["mission"]); m != "" {
			lastByM[m] = math.Max(lastByM[m], num(r["ts"]))
		}
	}
	chains := map[string][][2]any{}
	for mid, recV := range missions {
		rec := obj(recV)
		if integer(rec["stars"]) <= 0 {
			continue
		}
		lang, numS, _ := strings.Cut(mid, "-")
		nid := "ty:m:" + mid
		var last *float64
		if t := lastByM[mid]; t > 0 {
			last = &t
		}
		g.add(nid, "mission", "type", mid, "type:missions:"+lang, last, float64(integer(rec["stars"]))*2,
			fmt.Sprintf("%v · %v %%", rec["best_cpm"], rec["best_acc"]))
		n := 0
		if numS != "" {
			n, _ = strconv.Atoi(numS)
		}
		chains[lang] = append(chains[lang], [2]any{n, nid})
	}
	for _, items := range chains {
		sort.Slice(items, func(i, j int) bool { return integer(items[i][0]) < integer(items[j][0]) })
		for i := 1; i < len(items); i++ {
			g.link(str(items[i-1][1]), str(items[i][1]))
		}
	}
}
