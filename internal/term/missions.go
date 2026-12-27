package term

import (
	"strings"
	"unicode"
)

// MissionXP — xp по умолчанию для миссий (каталог missions.py).
var MissionXP = map[string]map[string]int{
	"linux": {
		"mission_1": 50, "mission_2": 50, "mission_3": 40, "mission_4": 40, "mission_5": 50,
		"mission_6": 50, "mission_7": 50, "mission_8": 50, "mission_9": 50, "mission_10": 50,
		"mission_11": 40, "mission_12": 40, "sandbox": 30,
	},
	"powershell": {
		"mission_1": 50, "mission_2": 50, "mission_3": 40, "mission_4": 50, "mission_5": 30,
		"mission_6": 40, "mission_7": 30, "mission_8": 60, "mission_9": 50, "mission_10": 40,
		"mission_11": 40, "mission_12": 50, "mission_13": 40, "sandbox": 30,
	},
	"docker": {
		"mission_1": 50, "mission_2": 50, "mission_3": 30, "mission_4": 30, "mission_5": 50,
		"mission_6": 40, "mission_7": 60, "mission_8": 50, "mission_9": 50, "mission_10": 40,
		"mission_11": 40, "mission_12": 50, "mission_13": 50, "sandbox": 30,
	},
}

// CheckMission проверяет выполнение миссии по выводу и состоянию симулятора.
func CheckMission(kind, missionID string, sim any, output string) bool {
	switch kind {
	case "linux":
		ft, ok := sim.(*FakeTerminal)
		if !ok {
			return false
		}
		return checkLinuxMission(missionID, ft, output)
	case "powershell":
		ft, ok := sim.(*FakeTerminal)
		if !ok {
			return false
		}
		return checkPSMission(missionID, ft, output)
	case "docker":
		ds, ok := sim.(*DockerSim)
		if !ok {
			return false
		}
		return checkDockerMission(missionID, ds, output)
	default:
		return false
	}
}

func checkLinuxMission(id string, sim *FakeTerminal, out string) bool {
	low := strings.ToLower(out)
	switch id {
	case "mission_1":
		return strings.Contains(out, "uid=")
	case "mission_2":
		return strings.Contains(out, "Module boot ok") || strings.Contains(low, "boot")
	case "mission_3":
		return strings.Contains(low, "error")
	case "mission_4":
		return strings.Contains(out, "PID")
	case "mission_5":
		return strings.Contains(out, "8080")
	case "mission_6":
		return strings.Contains(low, "active") || strings.Contains(low, "running")
	case "mission_7":
		return strings.Contains(out, "-rw-r-----")
	case "mission_8":
		if !strings.Contains(out, "Filesystem") {
			return false
		}
		for _, c := range sim.Calls {
			if strings.HasPrefix(c, "tar -czf /tmp/logs.tar.gz") {
				return true
			}
		}
		return false
	case "mission_9":
		return isDigits(strings.TrimSpace(out))
	case "mission_10":
		return strings.Contains(out, "backup.sh")
	case "mission_11":
		return strings.Contains(out, "orion")
	case "mission_12":
		return strings.Contains(out, "up ") && strings.Contains(out, "10.0.0.5")
	case "sandbox":
		return true
	default:
		return false
	}
}

func checkPSMission(id string, sim *FakeTerminal, out string) bool {
	switch id {
	case "mission_1":
		return strings.Contains(out, "pwsh")
	case "mission_2":
		return strings.Contains(out, "Status")
	case "mission_3":
		return strings.Contains(out, "app started")
	case "mission_4":
		return strings.Contains(out, "TcpTestSucceeded")
	case "mission_5":
		return strings.Contains(out, "CommandType")
	case "mission_6":
		for _, c := range sim.Calls {
			if strings.HasPrefix(strings.ToLower(c), "stop-process") {
				return true
			}
		}
		return false
	case "mission_7":
		return strings.Contains(out, "PSVersion")
	case "mission_8":
		if len(sim.Calls) == 0 {
			return false
		}
		last := sim.Calls[len(sim.Calls)-1]
		return strings.Contains(out, "docker") && strings.Contains(last, "|")
	case "mission_9":
		return strings.Contains(out, "Running") && !strings.Contains(out, "Stopped")
	case "mission_10":
		return strings.Contains(out, "Sum") && strings.Contains(out, "Count")
	case "mission_11":
		return strings.Contains(out, "app.log")
	case "mission_12":
		return strings.Contains(out, `"Name"`) && strings.Contains(out, `"Status"`)
	case "mission_13":
		return strings.Contains(out, "OwningProcess")
	case "sandbox":
		return true
	default:
		return false
	}
}

func checkDockerMission(id string, sim *DockerSim, out string) bool {
	switch id {
	case "mission_1":
		for _, c := range sim.Containers {
			if c.Image.Name == "ship/radio" {
				return true
			}
		}
		return false
	case "mission_2":
		for _, c := range sim.Containers {
			if c.Name != "my_orion" {
				continue
			}
			for _, p := range c.Ports {
				if p.HostPort == 9000 {
					return true
				}
			}
		}
		return false
	case "mission_3":
		return strings.Contains(out, "my_orion")
	case "mission_4":
		return strings.Contains(out, "Module ready") || strings.Contains(out, "Agent")
	case "mission_5":
		for _, c := range sim.Containers {
			if c.Name == "my_orion" {
				return false
			}
		}
		return true
	case "mission_6":
		_, ok := sim.Volumes["ship_data"]
		return ok
	case "mission_7":
		if _, ok := sim.Networks["shipnet"]; !ok {
			return false
		}
		n := 0
		for _, c := range sim.Containers {
			if strings.HasPrefix(c.Name, "compose_") {
				n++
			}
		}
		return n >= 3
	case "mission_8":
		return strings.Contains(out, "Deleted") || strings.Contains(out, "reclaimed")
	case "mission_9":
		for _, c := range sim.Containers {
			if c.Name != "radio_store" {
				continue
			}
			for _, vm := range c.Volumes {
				if vm.Source == "radio_data" && vm.Target == "/data" {
					return true
				}
			}
		}
		return false
	case "mission_10":
		for _, c := range sim.Containers {
			if c.Name == "radio_fm" && c.Env["LOG_LEVEL"] == "debug" {
				return true
			}
		}
		return false
	case "mission_11":
		return strings.Contains(out, "8090")
	case "mission_12":
		return strings.Contains(out, "Successfully tagged")
	case "mission_13":
		for _, c := range sim.Containers {
			if strings.HasPrefix(c.Name, "compose_") {
				return false
			}
		}
		return true
	case "sandbox":
		return true
	default:
		return false
	}
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}
