package api

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"sync"
	"time"
)

const labSnapshotTTL = 600.0

type labSnapJob struct {
	events    []M
	idx       int
	cancelled bool
	created   float64
}

var (
	labSnapJobs = map[string]*labSnapJob{}
	labSnapMu   sync.Mutex
)

func init() {
	on("GET", "/api/lab/visual", labVisual)
	on("GET", "/api/lab/fragment", labFragment)
	on("GET", "/api/lab/neighborhood", labNeighborhood)
	on("POST", "/api/lab/snapshot", labSnapshotStart)
	on("GET", "/api/lab/snapshot/{token}", labSnapshotNext)
	on("DELETE", "/api/lab/snapshot/{token}", labSnapshotCancel)
	on("GET", "/api/lab/snapshot-stream", labSnapshotStream)
	on("GET", "/api/lab/meta", labMeta)
}

func labNewToken() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func labPurgeJobs() {
	now := float64(time.Now().Unix())
	labSnapMu.Lock()
	defer labSnapMu.Unlock()
	for k, v := range labSnapJobs {
		if now-v.created > labSnapshotTTL {
			delete(labSnapJobs, k)
		}
	}
}

func labGraphFor(c *ctx, demo bool) (*labGraph, error) {
	if demo {
		g := labDemoGraph(800, 7, float64(time.Now().Unix()))
		g.Mode = "full"
		return g, nil
	}
	if c.opt() == nil {
		return &labGraph{ActiveDays: map[string]bool{}, Mode: "full"}, nil
	}
	return c.labCollectForPilot("full")
}

func labWithLayout(g *labGraph) M {
	return labAttachLayout(g)
}

func labVisual(c *ctx) (any, error) {
	demo := c.qb("demo")
	full, err := labGraphFor(c, demo)
	if err != nil {
		return nil, err
	}
	vis := labCollapseToClusters(full)
	payload := labWithLayout(vis)
	payload["level"] = "visual"
	return payload, nil
}

func labFragment(c *ctx) (any, error) {
	group := c.q("group")
	if group == "" || len(group) > 200 {
		return nil, herr(422, "invalid group")
	}
	demo := c.qb("demo")
	full, err := labGraphFor(c, demo)
	if err != nil {
		return nil, err
	}
	frag := labFragmentOf(full, group)
	if len(frag.Nodes) == 0 {
		return nil, herr(404, "fragment empty")
	}
	payload := labWithLayout(frag)
	payload["level"] = "work"
	payload["mode"] = "fragment"
	return payload, nil
}

func labNeighborhood(c *ctx) (any, error) {
	nodeID := c.q("id")
	if nodeID == "" || len(nodeID) > 200 {
		return nil, herr(422, "invalid id")
	}
	offset, err := c.qr("offset", 0, 0, 1<<30)
	if err != nil {
		return nil, err
	}
	limit, err := c.qr("limit", labNeighborBatch, 1, 100)
	if err != nil {
		return nil, err
	}
	group := c.q("group")
	demo := c.qb("demo")
	full, err := labGraphFor(c, demo)
	if err != nil {
		return nil, err
	}
	now := float64(time.Now().Unix())
	bund := labStarNeighborhood(full, nodeID, limit, offset, now)
	if bund == nil && group != "" {
		frag := labFragmentOf(full, group)
		bund = labStarNeighborhood(frag, nodeID, limit, offset, now)
	}
	if bund == nil {
		return nil, herr(404, "node not found")
	}
	return bund, nil
}

func labSnapshotStart(c *ctx) (any, error) {
	labPurgeJobs()
	demo := c.qb("demo")
	chunkSize, err := c.qr("chunk_size", labSnapChunk, 10, 500)
	if err != nil {
		return nil, err
	}
	full, err := labGraphFor(c, demo)
	if err != nil {
		return nil, err
	}
	token := labNewToken()
	now := float64(time.Now().Unix())
	events := labIterSnapshot(full, chunkSize, now, nil)
	labSnapMu.Lock()
	labSnapJobs[token] = &labSnapJob{events: events, created: now}
	labSnapMu.Unlock()
	return labSnapshotAdvance(token)
}

func labSnapshotNext(c *ctx) (any, error) {
	return labSnapshotAdvance(c.param("token"))
}

func labSnapshotAdvance(token string) (M, error) {
	labSnapMu.Lock()
	defer labSnapMu.Unlock()
	job := labSnapJobs[token]
	if job == nil {
		return nil, herr(404, "snapshot job not found")
	}
	if job.cancelled {
		return M{"token": token, "phase": "cancelled", "done": 0, "total": 0}, nil
	}
	if job.idx >= len(job.events) {
		return M{"token": token, "phase": "done", "done": 0, "total": 0}, nil
	}
	ev := copyM(job.events[job.idx])
	job.idx++
	ev["token"] = token
	return ev, nil
}

func copyM(m M) M {
	out := make(M, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func labSnapshotCancel(c *ctx) (any, error) {
	token := c.param("token")
	labSnapMu.Lock()
	defer labSnapMu.Unlock()
	if job := labSnapJobs[token]; job != nil {
		job.cancelled = true
		job.idx = len(job.events)
	}
	return M{"ok": true, "phase": "cancelled"}, nil
}

func labSnapshotStream(c *ctx) (any, error) {
	demo := c.qb("demo")
	chunkSize, err := c.qr("chunk_size", labSnapChunk, 10, 500)
	if err != nil {
		return nil, err
	}
	full, err := labGraphFor(c, demo)
	if err != nil {
		return nil, err
	}
	now := float64(time.Now().Unix())
	events := labIterSnapshot(full, chunkSize, now, nil)
	c.w.Header().Set("Content-Type", "application/x-ndjson")
	enc := json.NewEncoder(c.w)
	for _, ev := range events {
		if err := enc.Encode(ev); err != nil {
			return handled, nil
		}
	}
	return handled, nil
}

func labMeta(c *ctx) (any, error) {
	return M{
		"neighbor_batch": labNeighborBatch,
		"snapshot_chunk": labSnapChunk,
		"zoom_min":       labZoomMin,
		"zoom_max":       labZoomMax,
		"zoom_step":      labZoomStep,
		"pitch_max":      labPitchMax,
		"drag_click_px":  labDragClickPx,
		"work_zoom":      labWorkZoom,
	}, nil
}
