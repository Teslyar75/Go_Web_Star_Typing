package api_test

import (
	"testing"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/api"
)

func TestTerminalUnknownKind404(t *testing.T) {
	h := setup(t)
	g := anon(t, h)
	g.do(404, "GET", "/api/lounge/terminal/dos/state", nil)
}

func TestTerminalGuestState(t *testing.T) {
	h := setup(t)
	g := anon(t, h)
	st := g.obj("GET", "/api/lounge/terminal/linux/state", nil)
	if st["kind"] != "linux" || len(s2L(st["missions"])) == 0 {
		t.Fatalf("guest state: %v", st)
	}
	if len(s2L(st["completed_ids"])) != 0 {
		t.Fatal("guest should start with empty completed_ids")
	}
}

func TestTerminalPilotsIsolated(t *testing.T) {
	h := setup(t)
	a, b := pilot(t, h, "TermA"), pilot(t, h, "TermB")
	a.obj("POST", "/api/lounge/terminal/linux/mission", J{"mission_id": "mission_1"})
	var r1 map[string]any
	for _, cmd := range termAnswer(t, "linux", "mission_1") {
		r1 = a.obj("POST", "/api/lounge/terminal/linux/exec", J{"cmd": cmd, "mission_id": "mission_1"})
	}
	if len(s2L(r1["completed_ids"])) != 1 {
		t.Fatal(r1)
	}
	stB := b.obj("GET", "/api/lounge/terminal/linux/state", nil)
	if len(s2L(stB["completed_ids"])) != 0 {
		t.Fatal("pilot B should not see pilot A progress", stB["completed_ids"])
	}
}

func TestTerminalExecEmptyNoSolve(t *testing.T) {
	h := setup(t)
	g := anon(t, h)
	r := g.obj("POST", "/api/lounge/terminal/linux/exec", J{"cmd": "  ", "mission_id": "mission_1"})
	if r["solved"] != false || s2N(r["xp_gained"]) != 0 {
		t.Fatal(r)
	}
}

func TestTerminalHandles(t *testing.T) {
	paths := []string{
		"GET /api/lounge/terminal/linux/state",
		"GET /api/lounge/terminal/docker/reference",
		"POST /api/lounge/terminal/powershell/exec",
		"POST /api/lounge/terminal/linux/reset",
	}
	for _, line := range paths {
		method, path, _ := stringsCut(line, " ")
		if !api.Handles(method, path) {
			t.Errorf("Handles false for %s %s", method, path)
		}
	}
}

func stringsCut(s, sep string) (string, string, bool) {
	i := 0
	for i < len(s) && s[i] != ' ' {
		i++
	}
	if i >= len(s) {
		return s, "", false
	}
	return s[:i], s[i+1:], true
}
