package termsim

import (
	"bytes"
	"encoding/json"
	"strings"
)

// Simulator — любой из трёх стендов.
type Simulator interface {
	Execute(cmd string) (out string, code int)
}

// Run — ход текущей миссии: успешные команды и открытые подсказки.
type Run struct {
	Mission string   `json:"mission"`
	Log     []string `json:"log"`
	Tips    int      `json:"tips"`
}

// Session — стенд вместе с ходом миссии.
type Session struct {
	Kind string
	Sim  Simulator
	Run  Run
}

func fresh(kind string) Simulator {
	switch kind {
	case "docker":
		return NewDocker()
	case "powershell":
		return NewPowerShell()
	}
	return NewLinux()
}

// Load восстанавливает сохранённое; состояние прошлой версии начинает чистый стенд.
func Load(kind, state string) *Session {
	s := &Session{Kind: kind, Sim: fresh(kind)}
	if state == "" {
		return s
	}
	var extra struct {
		Calls []string `json:"_calls"`
		Run   Run      `json:"_run"`
	}
	if json.Unmarshal([]byte(state), &extra) != nil {
		return s
	}
	switch kind {
	case "docker":
		d, err := loadDocker([]byte(state))
		if err != nil {
			return s
		}
		d.Calls, s.Sim = extra.Calls, d
	case "powershell":
		p, err := loadPS([]byte(state))
		if err != nil {
			return s
		}
		p.Calls, s.Sim = extra.Calls, p
	default:
		l, err := loadLinux([]byte(state))
		if err != nil {
			return s
		}
		l.Calls, s.Sim = extra.Calls, l
	}
	s.Run = extra.Run
	return s
}

// Dump сериализует стенд для базы.
func (s *Session) Dump() string {
	var body any
	var calls []string
	switch x := s.Sim.(type) {
	case *Docker:
		body, calls = x, x.Calls
	case *PowerShell:
		body, calls = x.dump(), x.Calls
	case *Linux:
		body, calls = x.dump(), x.Calls
	}
	enc := func(v any) []byte {
		var b bytes.Buffer
		e := json.NewEncoder(&b)
		e.SetEscapeHTML(false)
		_ = e.Encode(v)
		return bytes.TrimSpace(b.Bytes())
	}
	run := s.Run
	run.Log = append([]string{}, run.Log[max(0, len(run.Log)-60):]...)
	calls = append([]string{}, calls[max(0, len(calls)-80):]...)
	raw := enc(body)
	return string(raw[:len(raw)-1]) + `,"_calls":` + string(enc(calls)) + `,"_run":` + string(enc(run)) + "}"
}

// Begin готовит стенд к миссии и забывает ход предыдущей.
func (s *Session) Begin(m *Mission) {
	s.Run = Run{Mission: m.ID}
	for _, c := range m.Setup {
		s.Sim.Execute(c)
	}
}

// Prompt — текущая папка и приглашение.
func (s *Session) Prompt() (cwd, prompt string) {
	switch x := s.Sim.(type) {
	case *PowerShell:
		return x.cwd, "PS " + x.cwd + ">"
	case *Linux:
		short := x.Cwd
		if strings.HasPrefix(short, Home) {
			short = "~" + short[len(Home):]
		}
		return x.Cwd, "orion@ship:" + short + "$"
	}
	return "~", "docker@ship:~$"
}

// Extras добавляет счётчики Docker.
func (s *Session) Extras(out map[string]any) {
	if d, ok := s.Sim.(*Docker); ok {
		out["containers_count"], out["images_count"] = len(d.Containers.keys), len(d.Images.keys)
	}
}

// Completions — начала команд для подсказки по Tab.
func (t *Trainer) Completions(kind string) []string {
	out := []string{}
	for _, tp := range t.Topics {
		for _, c := range tp.Commands {
			w := strings.Fields(c.Cmd)
			head := strings.Join(w[:min(2, len(w))], " ")
			if head == "" || head[0] == '-' || has(out, head) || kind == "docker" && !strings.HasPrefix(head, "docker") {
				continue
			}
			out = append(out, head)
		}
	}
	return out
}
