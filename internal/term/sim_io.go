package term

import (
	"encoding/json"
	"strings"
)

// OwnerKey — ключ владельца прогресса (как engine._owner_key).
func OwnerKey(pilotID int64) string {
	if pilotID != 0 {
		return "pilot:" + formatInt(pilotID)
	}
	return "guest"
}

func formatInt(n int64) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

// LoadSim восстанавливает симулятор из JSON (engine._load_sim).
func LoadSim(kind, stateJSON string) any {
	if stateJSON != "" {
		var data map[string]any
		if json.Unmarshal([]byte(stateJSON), &data) == nil {
			if kind == "docker" {
				return FromMap(data)
			}
			ft := LoadFakeTerminal(data)
			if calls, ok := data["_calls"].([]any); ok {
				ft.Calls = callsToStrings(calls, 80)
			}
			return ft
		}
	}
	if kind == "docker" {
		return NewDockerSim()
	}
	return NewFakeTerminal()
}

// DumpSim сериализует симулятор в JSON (engine._dump_sim).
func DumpSim(kind string, sim any) string {
	switch kind {
	case "docker":
		if d, ok := sim.(*DockerSim); ok {
			raw, _ := json.Marshal(d.ToMap())
			return string(raw)
		}
	default:
		if ft, ok := sim.(*FakeTerminal); ok {
			data := ft.ToMap()
			if len(ft.Calls) > 0 {
				start := 0
				if len(ft.Calls) > 80 {
					start = len(ft.Calls) - 80
				}
				data["_calls"] = append([]string(nil), ft.Calls[start:]...)
			}
			raw, _ := json.Marshal(data)
			return string(raw)
		}
	}
	return ""
}

func callsToStrings(calls []any, max int) []string {
	out := make([]string, 0, len(calls))
	for _, c := range calls {
		if s, ok := c.(string); ok {
			out = append(out, s)
		}
	}
	if len(out) > max {
		out = out[len(out)-max:]
	}
	return out
}

// PromptFor — cwd и prompt строки (engine._prompt_for).
func PromptFor(kind string, sim any) (cwd, prompt string) {
	if kind == "docker" {
		return "~", "docker@ship:~$"
	}
	ft, ok := sim.(*FakeTerminal)
	if !ok {
		return "/home/orion", "orion@ship:~$"
	}
	dir := ft.Cwd
	if kind == "powershell" {
		win := "C:\\ship"
		if dir != "/home/orion" {
			win = "C:" + strings.ReplaceAll(dir, "/", "\\")
		}
		return win, "PS " + win + ">"
	}
	short := "~"
	if dir != "/home/orion" {
		short = dir
	}
	return dir, "orion@ship:" + short + "$"
}

// CompletionsFromTopics — подсказки автодополнения из справочника.
func CompletionsFromTopics(kind string, topics []map[string]any) []string {
	var result []string
	seen := map[string]bool{}
	for _, tp := range topics {
		cmds, _ := tp["commands"].([]any)
		for _, raw := range cmds {
			cm, _ := raw.(map[string]any)
			cmd := strField(cm, "cmd")
			words := strings.Fields(cmd)
			head := cmd
			if len(words) >= 2 {
				head = words[0] + " " + words[1]
			}
			if head == "" || strings.HasPrefix(head, "-") || seen[head] {
				continue
			}
			if kind == "docker" && !strings.HasPrefix(head, "docker") {
				continue
			}
			seen[head] = true
			result = append(result, head)
		}
	}
	return result
}

func strField(m map[string]any, k string) string {
	if m == nil {
		return ""
	}
	switch v := m[k].(type) {
	case string:
		return v
	default:
		return ""
	}
}

// DockerExtras добавляет containers_count/images_count в ответ exec/state.
func DockerExtras(kind string, sim any, out map[string]any) {
	if kind != "docker" {
		return
	}
	d, ok := sim.(*DockerSim)
	if !ok {
		return
	}
	out["containers_count"] = len(d.Containers)
	out["images_count"] = len(d.Images)
}
