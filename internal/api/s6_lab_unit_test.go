package api

import (
	"math"
	"testing"
)

func TestLabCollectPayload(t *testing.T) {
	now := float64(1_761_494_400) // fixed instant
	eng := M{
		"words": M{"case": M{"known": true, "known_at": "2026-11-01"}},
		"cards": M{
			"time": M{"interval": 25, "reps": 4, "last": "2026-11-03"},
			"dog":  M{"interval": 3, "reps": 1, "last": "2026-11-03"},
		},
		"verb_scores": M{"go:0": 92, "go:1": 85, "be:0": 40},
		"xp":          M{"by_day": M{"2026-11-04": 5}},
	}
	stats := M{
		"runs": []any{
			M{"ts": now - 86400, "chars": 300, "cpm": 210, "acc": 96},
			M{"ts": now - 5*86400, "chars": 300, "cpm": 120, "acc": 91, "mission": "en-01"},
		},
		"missions": M{"en-01": M{"stars": 2}, "en-02": M{"stars": 1}, "en-03": M{"stars": 0}},
	}
	sr := M{
		"sessions":  []any{M{"title": "Tale", "words": 900, "eff_wpm": 260, "ts": now - 2*86400}},
		"exercises": M{"E-SHL": M{"5x5-a": M{"runs": []any{M{"ts": now - 86400, "result": 40}}}}},
		"days":      []any{"2026-11-03"},
	}
	lib := M{"texts": []any{M{"id": "t1", "title": "Tale"}}}
	g := labCollectFromPayload(eng, stats, sr, lib, "full")
	ids := map[string]bool{}
	for _, n := range g.Nodes {
		ids[n.ID] = true
	}
	for _, want := range []string{"w:case", "w:time", "v:go", "vf:go:v2", "b:t1", "ty:cpm:100", "ty:m:en-01", "sr:wpm:250"} {
		if !ids[want] {
			t.Fatalf("missing %s in %v", want, ids)
		}
	}
	for _, absent := range []string{"w:dog", "ty:cpm:250", "ty:m:en-03"} {
		if ids[absent] {
			t.Fatalf("unexpected %s", absent)
		}
	}
	f0 := labFreshness(ptr(now), 0, now)
	fOld := labFreshness(ptr(now-3650*86400), 0, now)
	if math.Abs(f0-1) > 1e-9 || fOld < labFloor-1e-9 {
		t.Fatalf("freshness %v %v", f0, fOld)
	}
}

func ptr(f float64) *float64 { return &f }
