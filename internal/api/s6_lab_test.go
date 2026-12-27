package api_test

import (
	"bufio"
	"fmt"
	"strings"
	"testing"
)

func TestLabAPIDemoVisual(t *testing.T) {
	h := setup(t)
	c := pilot(t, h, "LabDemo")
	vis := c.obj("GET", "/api/lab/visual?demo=1", nil)
	if vis["level"] != "visual" || vis["demo"] != true {
		t.Fatal(vis)
	}
	nodes := vis["nodes"].([]any)
	for _, n := range nodes {
		if labJStr(obj(n)["kind"]) == "word" {
			t.Fatal("visual must not contain words")
		}
	}
	pos := vis["positions"].([]any)
	if len(pos) != len(nodes) {
		t.Fatalf("positions %d nodes %d", len(pos), len(nodes))
	}
	var cluster string
	for _, n := range nodes {
		if labJStr(obj(n)["kind"]) == "cluster" {
			cluster = labJStr(obj(n)["group"])
			break
		}
	}
	if cluster == "" {
		t.Fatal("no cluster")
	}
	frag := c.obj("GET", "/api/lab/fragment?demo=1&group="+cluster, nil)
	if frag["level"] != "work" || len(frag["nodes"].([]any)) == 0 {
		t.Fatal(frag)
	}
	star := obj(frag["nodes"].([]any)[0])
	bund := c.obj("GET", "/api/lab/neighborhood?demo=1&id="+labJStr(star["id"])+"&limit=5", nil)
	if labJStr(obj(bund["selected"])["id"]) != labJStr(star["id"]) {
		t.Fatal(bund)
	}
}

func TestLabSnapshotAndCancel(t *testing.T) {
	h := setup(t)
	c := pilot(t, h, "LabSnap")
	first := c.obj("POST", "/api/lab/snapshot?demo=1&chunk_size=50", nil)
	token := labJStr(first["token"])
	if token == "" {
		t.Fatal(first)
	}
	for i := 0; i < 40; i++ {
		nxt := c.obj("GET", "/api/lab/snapshot/"+token, nil)
		if nxt["phase"] == "done" {
			snap := obj(nxt["snapshot"])
			if snap["kind"] != "lab_entity_snapshot" {
				t.Fatal(nxt)
			}
			break
		}
		if nxt["phase"] == "cancelled" {
			break
		}
	}
	first2 := c.obj("POST", "/api/lab/snapshot?demo=1&chunk_size=20", nil)
	tok2 := labJStr(first2["token"])
	cancel := c.obj("DELETE", "/api/lab/snapshot/"+tok2, nil)
	if cancel["phase"] != "cancelled" {
		t.Fatal(cancel)
	}
}

func TestLabGuestEmpty(t *testing.T) {
	h := setup(t)
	g := anon(t, h)
	vis := g.obj("GET", "/api/lab/visual", nil)
	nodes, _ := vis["nodes"].([]any)
	if len(nodes) != 0 {
		t.Fatalf("guest should be empty, got %d nodes", len(nodes))
	}
	ent := obj(vis["entity"])
	if ent["quiet_days"].(float64) != -1 && len(nodes) != 0 {
		t.Fatal(ent)
	}
}

func TestLabMeta(t *testing.T) {
	h := setup(t)
	m := anon(t, h).obj("GET", "/api/lab/meta", nil)
	if m["neighbor_batch"].(float64) != 20 || m["zoom_step"].(float64) != 1.12 {
		t.Fatal(m)
	}
}

func TestLabSnapshotStream(t *testing.T) {
	h := setup(t)
	code, body := pilot(t, h, "LabStream").raw("GET", "/api/lab/snapshot-stream?demo=1&chunk_size=30", nil)
	if code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	sc := bufio.NewScanner(strings.NewReader(string(body)))
	lines := 0
	for sc.Scan() {
		lines++
	}
	if lines < 2 {
		t.Fatal("expected ndjson lines")
	}
}

func obj(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func labJStr(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprint(v)
}
