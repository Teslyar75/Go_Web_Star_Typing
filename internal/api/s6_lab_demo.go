package api

import (
	"fmt"
	"math"
	"math/rand"
	"time"
)

var (
	labDemoTopics = []string{"Food", "Home", "City", "Travel", "Work", "Body", "Nature", "Feelings", "Time", "School"}
	labDemoLevels = []string{"A1", "A2", "B1", "B2", "C1"}
	labDemoSyl    = []string{"ka", "lo", "ri", "men", "sta", "vor", "ten", "bel", "dra", "qui", "son", "fe"}
)

func labDemoGraph(n int, seed int, now float64) *labGraph {
	if now == 0 {
		now = float64(time.Now().Unix())
	}
	rnd := rand.New(rand.NewSource(int64(seed)))
	g := &labGraph{Demo: true, ActiveDays: map[string]bool{}}
	nWords := max(0, int(float64(n)*0.82))
	for i := 0; i < nWords; i++ {
		lvl := labDemoLevels[min(len(labDemoLevels)-1, int(math.Pow(rnd.Float64(), 1.6)*float64(len(labDemoLevels))))]
		topic := labDemoTopics[i%len(labDemoTopics)]
		word := ""
		for j := 0; j < rnd.Intn(3)+1; j++ {
			word += labDemoSyl[rnd.Intn(len(labDemoSyl))]
		}
		word += strconvItoa(i)
		last := now - rnd.ExpFloat64()*9*labDay
		g.add(fmt.Sprintf("w:%s", word), "word", "en", word, fmt.Sprintf("cefr:%s:%s", lvl, topic), &last, float64(rnd.Intn(9)), lvl+" · "+topic)
	}
	for i := 0; i < min(40, n/25); i++ {
		v := fmt.Sprintf("verb%d", i)
		last := now - rnd.Float64()*20*labDay
		g.add("v:"+v, "verb", "en", v, "verbs", &last, 3, "v2 · v3")
		for _, f := range []string{"v2", "v3"} {
			fid := fmt.Sprintf("vf:%s:%s", v, f)
			g.add(fid, "form", "en", v+"-"+f, "verbs", &last, 3, v)
			g.link("v:"+v, fid)
		}
	}
	words := []string{}
	for _, node := range g.Nodes {
		if node.Kind == "word" {
			words = append(words, node.ID)
		}
	}
	for b := 0; b < min(6, max(1, n/150)); b++ {
		bid := fmt.Sprintf("b:demo%d", b)
		last := now - float64(b)*4*labDay
		g.add(bid, "book", "read", fmt.Sprintf("Book %d", b+1), fmt.Sprintf("book:demo%d", b), &last, 4, "")
		sample := min(25, len(words))
		picked := rnd.Perm(len(words))[:sample]
		for _, wi := range picked {
			g.link(words[wi], bid)
		}
	}
	var prev string
	for _, thr := range labWPMSteps[:5] {
		nid := fmt.Sprintf("sr:wpm:%d", thr)
		last := now - rnd.Float64()*30*labDay
		g.add(nid, "milestone", "read", strconvItoa(thr), "sr:speed", &last, 2, "")
		if prev != "" {
			g.link(prev, nid)
		}
		prev = nid
	}
	prev = ""
	for _, thr := range labCPMSteps[:6] {
		nid := fmt.Sprintf("ty:cpm:%d", thr)
		last := now - rnd.Float64()*15*labDay
		g.add(nid, "milestone", "type", strconvItoa(thr), "type:cpm", &last, 2, "")
		if prev != "" {
			g.link(prev, nid)
		}
		prev = nid
	}
	i := 0
	for len(g.Nodes) < n {
		i++
		nid := fmt.Sprintf("ty:m:demo-%02d", i)
		last := now - float64(i)*labDay
		g.add(nid, "mission", "type", fmt.Sprintf("demo-%02d", i), "type:missions:demo", &last, 4, "")
		if i > 1 {
			g.link(fmt.Sprintf("ty:m:demo-%02d", i-1), nid)
		}
	}
	today := time.Unix(int64(now), 0)
	for d := 0; d < 20; d++ {
		if d%3 != 2 {
			g.ActiveDays[today.AddDate(0, 0, -d).Format("2006-01-02")] = true
		}
	}
	g.Mode = "full"
	return g
}
