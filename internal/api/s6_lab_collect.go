package api

import (
	"encoding/json"
	"strings"
	"time"
)

func labGapsCopy(g []string) []string {
	if len(g) == 0 {
		return []string{}
	}
	return append([]string{}, g...)
}

func labCollectFromPayload(eng, stats, sr, lib M, mode string) *labGraph {
	g := &labGraph{ActiveDays: map[string]bool{}, Mode: mode}
	defer func() {
		if r := recover(); r != nil {
			g.Gaps = append(g.Gaps, "parse")
		}
	}()
	labTyping(g, stats)
	labEnglish(g, eng, lib)
	labReading(g, sr, lib)
	byDay := obj(obj(eng["xp"])["by_day"])
	for day, n := range byDay {
		if integer(n) > 0 {
			g.ActiveDays[str(day)] = true
		}
	}
	if mode == "" {
		g.Mode = "full"
	}
	return g
}

func labCollapseToClusters(graph *labGraph) *labGraph {
	if graph == nil {
		return &labGraph{ActiveDays: map[string]bool{}, Mode: "visual"}
	}
	if len(graph.Nodes) == 0 {
		out := &labGraph{Demo: graph.Demo, ActiveDays: copyDays(graph), Gaps: append([]string{}, graph.Gaps...), Mode: "visual"}
		if out.ActiveDays == nil {
			out.ActiveDays = map[string]bool{}
		}
		return out
	}
	groups := map[string][]int{}
	for i, n := range graph.Nodes {
		groups[n.Group] = append(groups[n.Group], i)
	}
	out := &labGraph{Demo: graph.Demo, ActiveDays: copyDays(graph), Gaps: append([]string{}, graph.Gaps...), Mode: "visual"}
	remap := map[int]int{}
	singletonKinds := map[string]bool{"book": true, "milestone": true, "exercise": true, "mission": true, "cluster": true}
	for gkey, ids := range groups {
		ns := make([]labNode, len(ids))
		for j, i := range ids {
			ns[j] = graph.Nodes[i]
		}
		if len(ns) == 1 && singletonKinds[ns[0].Kind] {
			n := ns[0]
			j := out.add(n.ID, n.Kind, n.Skill, n.Label, n.Group, n.Last, n.Strength, n.Detail)
			if ns[0].hasCount {
				out.Nodes[j].Count = ns[0].Count
				out.Nodes[j].hasCount = true
			}
			remap[ids[0]] = j
			continue
		}
		var lasts []*float64
		for _, n := range ns {
			if n.Last != nil {
				lasts = append(lasts, n.Last)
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
		strength := 0.0
		for _, n := range ns {
			strength += n.Strength
		}
		strength /= float64(max(1, len(ns)))
		j := out.add("agg:"+gkey, "cluster", ns[0].Skill, labClusterLabel(gkey, len(ns)), gkey, last, strength, gkey)
		out.Nodes[j].Count = len(ns)
		out.Nodes[j].hasCount = true
		for _, i := range ids {
			remap[i] = j
		}
	}
	seen := map[[2]int]bool{}
	for _, e := range graph.Edges {
		ia, ib := remap[e[0]], remap[e[1]]
		if ia == ib {
			continue
		}
		pair := [2]int{ia, ib}
		if ia > ib {
			pair = [2]int{ib, ia}
		}
		if seen[pair] {
			continue
		}
		seen[pair] = true
		out.Edges = append(out.Edges, [2]int{ia, ib})
	}
	return out
}

func labClusterLabel(group string, count int) string {
	if strings.HasPrefix(group, "cefr:") {
		parts := strings.SplitN(group, ":", 3)
		topic, lvl := "", ""
		if len(parts) > 2 {
			topic = parts[2]
		}
		if len(parts) > 1 {
			lvl = parts[1]
		}
		if topic != "" {
			return lvl + " · " + topic
		}
		if lvl != "" {
			return lvl
		}
		return strconvItoa(count)
	}
	switch group {
	case "verbs":
		return "verbs"
	}
	if strings.HasPrefix(group, "book:") {
		return strconvItoa(count)
	}
	if i := strings.LastIndex(group, ":"); i >= 0 {
		return group[i+1:]
	}
	return strconvItoa(count)
}

func copyDays(g *labGraph) map[string]bool {
	if g == nil || g.ActiveDays == nil {
		return map[string]bool{}
	}
	out := make(map[string]bool, len(g.ActiveDays))
	for k, v := range g.ActiveDays {
		out[k] = v
	}
	return out
}

func labFragmentOf(graph *labGraph, group string) *labGraph {
	out := &labGraph{Demo: graph.Demo, ActiveDays: copyDays(graph), Gaps: append([]string{}, graph.Gaps...), Mode: "fragment", Focus: group}
	keep := map[int]bool{}
	for i, n := range graph.Nodes {
		if n.Group == group {
			keep[i] = true
		}
	}
	for _, e := range graph.Edges {
		if keep[e[0]] || keep[e[1]] {
			keep[e[0]], keep[e[1]] = true, true
		}
	}
	idxs := make([]int, 0, len(keep))
	for i := range keep {
		idxs = append(idxs, i)
	}
	sortInts(idxs)
	remap := map[int]int{}
	for _, i := range idxs {
		n := graph.Nodes[i]
		remap[i] = out.add(n.ID, n.Kind, n.Skill, n.Label, n.Group, n.Last, n.Strength, n.Detail)
	}
	for _, e := range graph.Edges {
		if keep[e[0]] && keep[e[1]] {
			out.Edges = append(out.Edges, [2]int{remap[e[0]], remap[e[1]]})
		}
	}
	return out
}

func sortInts(xs []int) {
	for i := 1; i < len(xs); i++ {
		for j := i; j > 0 && xs[j] < xs[j-1]; j-- {
			xs[j], xs[j-1] = xs[j-1], xs[j]
		}
	}
}

func labAdjacency(graph *labGraph) [][]int {
	adj := make([][]int, len(graph.Nodes))
	seen := map[[2]int]bool{}
	for _, e := range graph.Edges {
		a, b := e[0], e[1]
		if a == b {
			continue
		}
		pair := [2]int{a, b}
		if a > b {
			pair = [2]int{b, a}
		}
		if seen[pair] {
			continue
		}
		seen[pair] = true
		adj[a] = append(adj[a], b)
		adj[b] = append(adj[b], a)
	}
	for i := range adj {
		sortInts(adj[i])
	}
	return adj
}

func labStarNeighborhood(graph *labGraph, nodeID string, limit, offset int, now float64) M {
	ix, ok := graph.index(nodeID)
	if !ok {
		return nil
	}
	adj := labAdjacency(graph)
	nids := adj[ix]
	total := len(nids)
	end := offset + limit
	if end > total {
		end = total
	}
	if offset > end {
		offset = end
	}
	chunk := nids[offset:end]
	sel := labNodeRow(graph.Nodes[ix], now, "full")
	neighbors := make([]M, 0, len(chunk))
	edges := make([]any, 0, len(chunk))
	for _, j := range chunk {
		neighbors = append(neighbors, labNodeRow(graph.Nodes[j], now, "compact"))
		edges = append(edges, []string{nodeID, graph.Nodes[j].ID})
	}
	return M{
		"selected": sel, "neighbors": neighbors, "edges": edges,
		"neighbor_total": total, "neighbor_offset": offset, "neighbor_limit": limit,
		"has_more": offset+len(chunk) < total,
	}
}

func labNodeRow(n labNode, now float64, detailLevel string) M {
	row := M{"id": n.ID, "kind": n.Kind, "skill": n.Skill, "label": n.Label, "group": n.Group,
		"last": n.Last, "strength": n.Strength, "detail": n.Detail,
		"fresh": round4(labFreshness(n.Last, n.Strength, now), 4), "detail_level": detailLevel}
	if n.hasCount {
		row["count"] = n.Count
	}
	return row
}

func labIterSnapshot(graph *labGraph, chunkSize int, now float64, cancel func() bool) []M {
	var out []M
	out = append(out, M{"phase": "collect", "done": 0, "total": 0})
	if cancel != nil && cancel() {
		return append(out, M{"phase": "cancelled", "done": 0, "total": 0})
	}
	if graph == nil {
		graph = &labGraph{}
	}
	total := len(graph.Nodes)
	var nodesOut []M
	step := max(1, chunkSize)
	for i := 0; i < max(total, 1); i += step {
		if cancel != nil && cancel() {
			return append(out, M{"phase": "cancelled", "done": len(nodesOut), "total": total})
		}
		if total == 0 {
			break
		}
		for _, n := range graph.Nodes[i:min(i+step, total)] {
			row := labNodeRow(n, now, "")
			delete(row, "detail_level")
			if n.Last != nil {
				row["last_iso"] = time.Unix(int64(*n.Last), 0).Format("2006-01-02")
			}
			nodesOut = append(nodesOut, row)
		}
		out = append(out, M{"phase": "nodes", "done": min(i+step, total), "total": total})
	}
	if cancel != nil && cancel() {
		return append(out, M{"phase": "cancelled", "done": len(nodesOut), "total": total})
	}
	edges := make([]any, 0, len(graph.Edges))
	for _, e := range graph.Edges {
		edges = append(edges, []string{graph.Nodes[e[0]].ID, graph.Nodes[e[1]].ID})
	}
	out = append(out, M{
		"phase": "done", "done": total, "total": total,
		"snapshot": M{
			"version": labSnapVersion, "kind": "lab_entity_snapshot",
			"created_at": time.Unix(int64(now), 0).Format("2006-01-02T15:04:05"),
			"entity":     graph.entity(now), "counts": graph.counts(),
			"nodes": nodesOut, "edges": edges, "gaps": labGapsCopy(graph.Gaps), "demo": graph.Demo,
		},
	})
	return out
}

func labTSFrom(v any) float64 {
	switch x := v.(type) {
	case time.Time:
		return float64(x.Unix())
	case string:
		if x == "" {
			return 0
		}
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05", "2006-01-02"} {
			if t, err := time.ParseInLocation(layout, x, time.Local); err == nil {
				return float64(t.Unix())
			}
		}
	}
	return 0
}

func (c *ctx) labPilotPayload() (eng, stats, sr, lib M, err error) {
	eng = M{"words": M{}, "cards": M{}, "quality": M{}, "verb_scores": M{}, "xp": M{"by_day": M{}}}
	stats = M{"runs": []any{}, "missions": M{}}
	sr = M{"sessions": []any{}, "exercises": M{}, "days": []any{}}
	lib = M{"texts": []any{}}
	pid := c.pid()
	if pid == 0 {
		return eng, stats, sr, lib, nil
	}
	cards, err := c.rows(`SELECT p.word_id, p.known, p.interval, p.reps, CAST(p.due AS TEXT) AS due, p.english_xp, p.wh_q,
		v.slug, v.word FROM card_progress p LEFT JOIN vocab_words v ON v.id=p.word_id WHERE p.pilot_id=?`, pid)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	engXP := obj(eng["xp"])
	byDay := obj(engXP["by_day"])
	for _, row := range cards {
		slug := orS(row["slug"], str(row["word_id"]))
		if truthy(row["known"]) {
			obj(eng["words"])[slug] = M{"known": true, "known_at": time.Now().Format("2006-01-02")}
		}
		last := ""
		if due := str(row["due"]); due != "" && integer(row["reps"]) > 0 {
			if t := labDayTS(due); t != nil {
				ts := *t - float64(integer(row["interval"]))*labDay
				last = time.Unix(int64(ts), 0).Format("2006-01-02")
			}
		}
		obj(eng["cards"])[slug] = M{"interval": integer(row["interval"]), "reps": integer(row["reps"]), "last": last}
		if raw := strings.TrimSpace(str(row["wh_q"])); raw != "" {
			var rec M
			if json.Unmarshal([]byte(raw), &rec) == nil && len(rec) > 0 {
				obj(eng["quality"])[slug] = rec
			}
		}
		if integer(row["english_xp"]) > 0 {
			day := time.Now().Format("2006-01-02")
			byDay[day] = integer(byDay[day]) + integer(row["english_xp"])
		}
	}
	vscores, err := c.rows(`SELECT score_key, best_score FROM verb_scores WHERE pilot_id=?`, pid)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	for _, r := range vscores {
		obj(eng["verb_scores"])[str(r["score_key"])] = integer(r["best_score"])
	}
	sess, err := c.rows(`SELECT chars, cpm, acc, created_at FROM typing_sessions WHERE pilot_id=?`, pid)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	runs := []any{}
	for _, s := range sess {
		runs = append(runs, M{"ts": labTSFrom(s["created_at"]), "chars": integer(s["chars"]), "cpm": num(s["cpm"]), "acc": num(s["acc"]), "mission": ""})
	}
	stats["runs"] = runs
	drills, err := c.rows(`SELECT mission_id, best_stars FROM drill_progress WHERE pilot_id=?`, pid)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	for _, d := range drills {
		if integer(d["best_stars"]) <= 0 {
			continue
		}
		obj(stats["missions"])[str(d["mission_id"])] = M{"stars": integer(d["best_stars"]), "best_cpm": 0, "best_acc": 0}
	}
	speed, err := c.rows(`SELECT mode, wpm, words, score, created_at FROM speed_results WHERE pilot_id=?`, pid)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	for _, r := range speed {
		ts := labTSFrom(r["created_at"])
		sr["days"] = append(arr(sr["days"]), time.Unix(int64(ts), 0).Format("2006-01-02"))
		sr["sessions"] = append(arr(sr["sessions"]), M{"title": "", "words": integer(r["words"]), "eff_wpm": num(r["wpm"]), "ts": ts})
		mode := str(r["mode"])
		if mode != "" && mode != "rsvp" {
			ex := obj(sr["exercises"])
			variants := obj(ex[mode])
			if variants["default"] == nil {
				variants["default"] = M{"runs": []any{}}
			}
			def := obj(variants["default"])
			def["runs"] = append(arr(def["runs"]), M{"ts": ts, "result": num(r["score"])})
			variants["default"] = def
			ex[mode] = variants
		}
	}
	pts, err := c.rows(`SELECT t.id, t.title FROM pilot_texts p JOIN texts t ON t.id=p.text_id WHERE p.pilot_id=?`, pid)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	texts := []any{}
	for _, p := range pts {
		title := str(p["title"])
		author := ""
		if i := strings.Index(title, " · "); i >= 0 {
			title, author = title[:i], title[i+3:]
		} else if i := strings.Index(title, " — "); i >= 0 {
			title, author = title[:i], title[i+3:]
		}
		texts = append(texts, M{"id": str(p["id"]), "title": title, "author": author})
	}
	lib["texts"] = texts
	return eng, stats, sr, lib, nil
}

func (c *ctx) labCollectForPilot(mode string) (*labGraph, error) {
	eng, stats, sr, lib, err := c.labPilotPayload()
	if err != nil {
		return nil, err
	}
	return labCollectFromPayload(eng, stats, sr, lib, mode), nil
}
