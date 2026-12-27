package termsim

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
)

type simulator interface{ Execute(string) (string, int) }

// replay сверяет вывод с записью Python-оригинала: testdata/<kind>.json.
func replay(t *testing.T, kind string, fresh func() simulator) {
	raw, err := os.ReadFile("testdata/" + kind + ".json")
	if err != nil {
		t.Fatal(err)
	}
	var runs [][][3]any
	if err := json.Unmarshal(raw, &runs); err != nil {
		t.Fatal(err)
	}
	total, bad := 0, 0
	for i, run := range runs {
		s := fresh()
		for _, step := range run {
			cmd := step[0].(string)
			out, code := s.Execute(cmd)
			total++
			if p := "Conversion from JSON failed"; strings.HasPrefix(out, p) && strings.HasPrefix(step[1].(string), p) {
				continue // пояснение разборщика у Go своё
			}
			if out != step[1].(string) || code != int(step[2].(float64)) {
				if bad++; bad <= 25 {
					t.Errorf("прогон %d: %s\n получили (%d): %q\n ждали    (%v): %q", i, cmd, code, out, step[2], step[1])
				}
			}
		}
	}
	t.Logf("%s: %d команд, расхождений %d", kind, total, bad)
}

func TestLinuxReplay(t *testing.T) { replay(t, "linux", func() simulator { return NewLinux() }) }

func TestPowerShellReplay(t *testing.T) {
	replay(t, "powershell", func() simulator { return NewPowerShell() })
}

func TestDockerReplay(t *testing.T) {
	replay(t, "docker", func() simulator {
		d, n := NewDocker(), 0
		d.newID = func() string { n++; return fmt.Sprintf("%06x000000", n) }
		return d
	})
}

// Каждая миссия решается своим ответом, не решается сразу после подготовки и переживает сохранение.
func TestMissions(t *testing.T) {
	for _, kind := range []string{"linux", "docker", "powershell"} {
		tr := Get(kind)
		for i := range tr.Missions {
			m := &tr.Missions[i]
			if m.ID == "sandbox" {
				continue
			}
			s := Load(kind, "")
			s.Begin(m)
			solved := false
			for k, cmd := range m.Expected {
				out, code := s.Sim.Execute(cmd)
				if code == 0 {
					s.Run.Log = append(s.Run.Log, cmd)
				}
				solved = m.Solved(kind, s.Sim, out, s.Run.Log)
				if solved && k < len(m.Expected)-1 && len(m.Need) > 1 {
					t.Logf("%s %s: решена раньше последнего шага", kind, m.ID)
				}
				state := s.Dump()
				s = Load(kind, state)
				if again := s.Dump(); again != state {
					t.Fatalf("%s %s: состояние меняется при сохранении\n%s\n%s", kind, m.ID, state, again)
				}
			}
			if !solved {
				t.Errorf("%s %s: ответ не засчитан: %q", kind, m.ID, m.Expected)
			}
			if clean := Load(kind, ""); m.Solved(kind, clean.Sim, "", nil) && len(m.Need) > 0 {
				t.Errorf("%s %s: засчитана без единой команды", kind, m.ID)
			}
		}
	}
}
