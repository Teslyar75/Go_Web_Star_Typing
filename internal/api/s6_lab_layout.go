package api

import (
	"math"
	"time"
)

const (
	labMaxStars     = 1600
	labMaxEdges     = 900
	labZoomMin      = 0.45
	labZoomMax      = 4.0
	labZoomStep     = 1.12
	labWorkZoom     = 1.55
	labPitchMax     = 1.15
	labDragClickPx = 5
)

var labGolden = math.Pi * (3 - math.Sqrt(5))

func labAggregate(graph *labGraph, limit int) *labGraph {
	if len(graph.Nodes) <= limit {
		return graph
	}
	groups := map[string][]int{}
	for i, n := range graph.Nodes {
		groups[n.Group] = append(groups[n.Group], i)
	}
	order := make([]string, 0, len(groups))
	for k := range groups {
		order = append(order, k)
	}
	for i := 0; i < len(order); i++ {
		for j := i + 1; j < len(order); j++ {
			if len(groups[order[j]]) < len(groups[order[i]]) {
				order[i], order[j] = order[j], order[i]
			}
		}
	}
	fold := map[string]bool{}
	total := len(graph.Nodes)
	for _, k := range order {
		if total <= limit {
			break
		}
		fold[k] = true
		total -= len(groups[k]) - 1
	}
	out := &labGraph{Demo: graph.Demo, ActiveDays: copyDays(graph), Gaps: append([]string{}, graph.Gaps...), Mode: graph.Mode, Focus: graph.Focus}
	remap := map[int]int{}
	for k, ids := range groups {
		if fold[k] {
			ns := make([]labNode, len(ids))
			for j, i := range ids {
				ns[j] = graph.Nodes[i]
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
			st := 0.0
			for _, n := range ns {
				st += n.Strength
			}
			st /= float64(len(ns))
			j := out.add("agg:"+k, "cluster", ns[0].Skill, strconvItoa(len(ns)), k, last, st, k)
			out.Nodes[j].Count = len(ns)
			out.Nodes[j].hasCount = true
			for _, i := range ids {
				remap[i] = j
			}
		} else {
			for _, i := range ids {
				n := graph.Nodes[i]
				remap[i] = out.add(n.ID, n.Kind, n.Skill, n.Label, n.Group, n.Last, n.Strength, n.Detail)
			}
		}
	}
	seen := map[[2]int]bool{}
	for _, e := range graph.Edges {
		a, b := remap[e[0]], remap[e[1]]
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
		out.Edges = append(out.Edges, [2]int{a, b})
	}
	return out
}

func labLayout(graph *labGraph) ([][]float64, [][2]int) {
	n := len(graph.Nodes)
	pos := make([][]float64, n)
	for i := range pos {
		pos[i] = []float64{0, 0, 0}
	}
	shape := [][2]int{}
	if n == 0 {
		return pos, shape
	}
	bySkill := map[string][]int{}
	for i, node := range graph.Nodes {
		bySkill[node.Skill] = append(bySkill[node.Skill], i)
	}
	enIDs := bySkill["en"]
	enGroups := map[string][]int{}
	for _, i := range enIDs {
		enGroups[graph.Nodes[i].Group] = append(enGroups[graph.Nodes[i].Group], i)
	}
	enKeys := sortedGroupKeys(enGroups)
	nEn := max(1, len(enKeys))
	for gi, gkey := range enKeys {
		ids := enGroups[gkey]
		t := (float64(gi) + 0.5) / float64(nEn)
		ang := math.Pi * (0.55 + 1.05*t)
		rArm := 0.42 + 0.28*math.Abs(math.Sin(t*math.Pi))
		cx, cy := rArm*math.Cos(ang), rArm*math.Sin(ang)*0.92
		labPlaceCluster(&pos, &shape, ids, cx, cy, -0.12+0.08*float64(gi%3), 0.018+0.16*math.Sqrt(float64(len(ids))/float64(max(1, n))))
	}
	readIDs := bySkill["read"]
	books, otherRead := []int{}, []int{}
	for _, i := range readIDs {
		if graph.Nodes[i].Kind == "book" {
			books = append(books, i)
		} else {
			otherRead = append(otherRead, i)
		}
	}
	wordOfBook := map[int][]int{}
	linked := map[int]bool{}
	idToBook := map[int]int{}
	for _, b := range books {
		idToBook[b] = b
	}
	for _, e := range graph.Edges {
		for _, pair := range [][2]int{{e[0], e[1]}, {e[1], e[0]}} {
			src, dst := pair[0], pair[1]
			if _, isBook := idToBook[src]; isBook {
				k := graph.Nodes[dst].Kind
				if k == "word" || k == "cluster" || k == "form" {
					wordOfBook[src] = append(wordOfBook[src], dst)
					linked[dst] = true
				}
			}
		}
	}
	freeRead := []int{}
	for _, i := range otherRead {
		if !linked[i] {
			freeRead = append(freeRead, i)
		}
	}
	nBooks := max(1, len(books))
	for bi, bidx := range books {
		t := (float64(bi) + 0.5) / float64(nBooks)
		ang := -0.55 + 1.1*t
		r := 0.38 + 0.12*float64(bi%3)/2
		bx, by := r*math.Cos(ang), r*math.Sin(ang)*0.85
		bz := 0.05 * math.Sin(float64(bi)*1.7)
		pos[bidx] = []float64{bx, by, bz}
		fans := wordOfBook[bidx]
		for j, wi := range fans {
			ft := (float64(j) + 0.5) / float64(max(1, len(fans)))
			fang := ang + (ft-0.5)*1.0
			fr := 0.10 + 0.22*math.Sqrt((float64(j)+0.5)/float64(max(1, len(fans))))
			pos[wi] = []float64{bx + fr*math.Cos(fang), by + fr*math.Sin(fang), bz + 0.04*math.Sin(float64(j)*labGolden)}
			shape = append(shape, [2]int{bidx, wi})
		}
	}
	freeGroups := map[string][]int{}
	for _, i := range freeRead {
		freeGroups[graph.Nodes[i].Group] = append(freeGroups[graph.Nodes[i].Group], i)
	}
	fgKeys := sortedGroupKeys(freeGroups)
	for gi, gkey := range fgKeys {
		ids := freeGroups[gkey]
		t := (float64(gi) + 0.5) / float64(max(1, len(fgKeys)))
		ang := -0.2 + 0.9*t
		r := 0.62 + 0.08*float64(gi%2)
		labPlaceCluster(&pos, &shape, ids, r*math.Cos(ang), r*math.Sin(ang)*0.8, 0.08, 0.02+0.1*math.Sqrt(float64(len(ids))/float64(max(1, n))))
	}
	typeIDs := bySkill["type"]
	typeGroups := map[string][]int{}
	for _, i := range typeIDs {
		typeGroups[graph.Nodes[i].Group] = append(typeGroups[graph.Nodes[i].Group], i)
	}
	typeKeys := sortedGroupKeys(typeGroups)
	for gi, gkey := range typeKeys {
		ids := typeGroups[gkey]
		t := (float64(gi) + 0.5) / float64(max(1, len(typeKeys)))
		ang := -0.9 - 0.85*t
		r := 0.30 + 0.55*math.Sqrt(t)
		labPlaceCluster(&pos, &shape, ids, r*math.Cos(ang), r*math.Sin(ang)*0.9, 0.1-0.05*float64(gi%2), 0.018+0.14*math.Sqrt(float64(len(ids))/float64(max(1, n))))
	}
	return pos, shape
}

func sortedGroupKeys(m map[string][]int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	for i := 0; i < len(keys); i++ {
		for j := i + 1; j < len(keys); j++ {
			li, lj := len(m[keys[i]]), len(m[keys[j]])
			if lj > li || lj == li && keys[j] < keys[i] {
				keys[i], keys[j] = keys[j], keys[i]
			}
		}
	}
	return keys
}

func labPlaceCluster(pos *[][]float64, shape *[][2]int, ids []int, cx, cy, z0, spread float64) {
	for j, ni := range ids {
		rr := spread * math.Sqrt((float64(j)+0.5)/float64(max(1, len(ids))))
		aa := float64(j) * labGolden
		(*pos)[ni] = []float64{cx + rr*math.Cos(aa), cy + rr*math.Sin(aa), z0 + rr*0.55*math.Sin(aa*1.3)}
	}
	for j := 1; j < len(ids); j++ {
		x, y := (*pos)[ids[j]][0], (*pos)[ids[j]][1]
		best := max(0, j-6)
		bestI := best
		bestD := math.MaxFloat64
		for q := best; q < j; q++ {
			px, py := (*pos)[ids[q]][0], (*pos)[ids[q]][1]
			d := (px-x)*(px-x) + (py-y)*(py-y)
			if d < bestD {
				bestD, bestI = d, q
			}
		}
		*shape = append(*shape, [2]int{ids[bestI], ids[j]})
	}
}

func labAttachLayout(graph *labGraph) M {
	g := graph
	if graph.Mode != "fragment" {
		g = labAggregate(graph, labMaxStars)
	}
	pos, shape := labLayout(g)
	payload := g.toPayload(float64(time.Now().Unix()))
	positions := make([]any, len(pos))
	for i, p := range pos {
		positions[i] = []float64{round4(p[0], 5), round4(p[1], 5), round4(p[2], 5)}
	}
	payload["positions"] = positions
	edgeIDs := [][]string{}
	for _, e := range arr(payload["edges"]) {
		if pair, ok := e.([]any); ok && len(pair) == 2 {
			edgeIDs = append(edgeIDs, []string{str(pair[0]), str(pair[1])})
		}
	}
	for _, e := range shape {
		edgeIDs = append(edgeIDs, []string{g.Nodes[e[0]].ID, g.Nodes[e[1]].ID})
	}
	seen := map[[2]string]bool{}
	uniq := [][]string{}
	for _, pair := range edgeIDs {
		a, b := pair[0], pair[1]
		if a == b {
			continue
		}
		if a > b {
			a, b = b, a
		}
		key := [2]string{a, b}
		if seen[key] {
			continue
		}
		seen[key] = true
		uniq = append(uniq, []string{a, b})
	}
	if len(uniq) > labMaxEdges {
		uniq = uniq[:labMaxEdges]
	}
	edgesOut := make([]any, len(uniq))
	for i, e := range uniq {
		edgesOut[i] = e
	}
	payload["edges"] = edgesOut
	if nodes, ok := payload["nodes"].([]M); ok && len(nodes) > labMaxStars {
		payload["nodes"] = nodes[:labMaxStars]
		payload["positions"] = positions[:labMaxStars]
	}
	return payload
}