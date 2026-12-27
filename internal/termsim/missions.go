package termsim

import (
	_ "embed"
	"encoding/json"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Mission — задание тренажёра. Проверка живёт в коде: checks.
type Mission struct {
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	Subtitle string   `json:"subtitle"`
	Desc     string   `json:"desc"`
	Hint     string   `json:"hint"`
	Tips     []string `json:"tips"`
	Expected []string `json:"expected"`
	After    string   `json:"after"`
	Need     []string `json:"need"`
	Setup    []string `json:"setup"`
	XP       int      `json:"xp"`
}

// Command — строка учебника.
type Command struct {
	Cmd     string `json:"cmd"`
	Desc    string `json:"desc"`
	Example string `json:"example"`
	Sim     bool   `json:"sim"`
}

// Topic — тема учебника.
type Topic struct {
	ID       string    `json:"id"`
	Title    string    `json:"title"`
	Blurb    string    `json:"blurb"`
	Theory   []string  `json:"theory"`
	Commands []Command `json:"commands"`
}

// Trainer — тексты одного тренажёра.
type Trainer struct {
	PanelTitle string    `json:"panel_title"`
	SimHint    string    `json:"sim_hint"`
	RealHint   string    `json:"real_hint"`
	Missions   []Mission `json:"missions"`
	Topics     []Topic   `json:"topics"`
}

//go:embed content.json
var contentJSON []byte

var trainers = func() map[string]*Trainer {
	var m map[string]*Trainer
	if err := json.Unmarshal(contentJSON, &m); err != nil {
		panic(err)
	}
	return m
}()

// Titles — названия тренажёров.
var Titles = map[string]string{"linux": "Linux Terminal", "docker": "Docker CLI", "powershell": "PowerShell"}

// Get возвращает тексты тренажёра; nil — такого нет.
func Get(kind string) *Trainer { return trainers[kind] }

// Find ищет миссию по id.
func (t *Trainer) Find(id string) *Mission {
	for i := range t.Missions {
		if t.Missions[i].ID == id {
			return &t.Missions[i]
		}
	}
	return nil
}

// Solution — уровень подсказки «показано решение».
const Solution = 99

// Reward — XP: за самостоятельное решение полностью, за подсмотренное четверть.
func (m *Mission) Reward(tips int) int {
	if tips >= Solution {
		return max(1, m.XP/4)
	}
	return max(1, int(math.RoundToEven(float64(m.XP)*math.Max(0.4, 1-0.25*float64(tips)))))
}

func (m *Mission) done(log []string) int {
	n := 0
	for _, p := range m.Need {
		rx := regexp.MustCompile("(?i)" + p)
		for _, c := range log {
			if rx.MatchString(c) {
				n++
				break
			}
		}
	}
	return n
}

// Note — «Шагов выполнено: 1 из 2» для миссий из нескольких шагов.
func (m *Mission) Note(log []string) string {
	if n := m.done(log); len(m.Need) > 1 && n > 0 && n < len(m.Need) {
		return "Шагов выполнено: " + strconv.Itoa(n) + " из " + strconv.Itoa(len(m.Need))
	}
	return ""
}

// Solved проверяет миссию по состоянию стенда, выводу и успешным командам.
func (m *Mission) Solved(kind string, sim Simulator, out string, log []string) (ok bool) {
	if m.done(log) < len(m.Need) {
		return false
	}
	if m.ID == "sandbox" {
		return true
	}
	defer func() {
		if recover() != nil { // нет нужного файла или процесса: ещё не решено
			ok = false
		}
	}()
	switch s := sim.(type) {
	case *Docker:
		f := dockerChecks[m.ID]
		return f != nil && f(s, out)
	case *Linux:
		f := linuxChecks[m.ID]
		return f != nil && f(s, out)
	case *PowerShell:
		f := psChecks[m.ID]
		return f != nil && f(s, out)
	}
	return false
}

// ─── Docker ───

func (d *Docker) box(name string) *dkContainer {
	for _, c := range d.list() {
		if c.Name == name {
			return c
		}
	}
	panic("нет контейнера")
}

func (d *Docker) exists(name string) bool {
	for _, c := range d.list() {
		if c.Name == name {
			return true
		}
	}
	return false
}

func (c *dkContainer) port(host, inner int) bool {
	for _, p := range c.Ports {
		if p.Host == host && p.Container == inner {
			return true
		}
	}
	return false
}

func (c *dkContainer) mount(src, dst string) bool {
	for _, v := range c.Volumes {
		if v.Source == src && v.Target == dst {
			return true
		}
	}
	return false
}

var dockerChecks = map[string]func(d *Docker, out string) bool{
	"mission_1": func(d *Docker, _ string) bool {
		for _, c := range d.list() {
			if n, _ := parseRef(c.Image); n == "ship/radio" && c.Status == "running" {
				return true
			}
		}
		return false
	},
	"mission_2": func(d *Docker, _ string) bool {
		c := d.box("my_orion")
		return c.Status == "running" && c.port(9000, 9000)
	},
	"mission_3": func(_ *Docker, out string) bool { return strings.Contains(out, "my_orion") },
	"mission_4": func(_ *Docker, out string) bool { return strings.Contains(out, "Module ready") },
	"mission_5": func(d *Docker, _ string) bool { return !d.exists("my_orion") },
	"mission_6": func(d *Docker, _ string) bool { return d.Volumes.has("ship_data") },
	"mission_7": func(d *Docker, _ string) bool {
		n := 0
		for _, c := range d.compose() {
			if c.Status == "running" {
				n++
			}
		}
		return d.Networks.has("shipnet") && n >= 3
	},
	"mission_8": func(_ *Docker, out string) bool { return strings.Contains(out, "reclaimed") },
	"mission_9": func(d *Docker, _ string) bool { return d.box("radio_store").mount("radio_data", "/data") },
	"mission_10": func(d *Docker, out string) bool {
		return d.box("radio_fm").Env.m["LOG_LEVEL"] == "debug" && strings.Contains(out, "LOG_LEVEL=debug")
	},
	"mission_11": func(d *Docker, out string) bool {
		return d.box("radio_web").port(8090, 8080) && strings.Contains(out, "8090")
	},
	"mission_12": func(d *Docker, _ string) bool { return d.Images.has("ship/app:1.0") },
	"mission_13": func(d *Docker, _ string) bool { return len(d.compose()) == 0 },
	"mission_14": func(d *Docker, out string) bool {
		return strings.Contains(out, "64 bytes") && has(d.box("web").Networks, "appnet") && has(d.box("db").Networks, "appnet")
	},
	"mission_15": func(d *Docker, out string) bool {
		return d.box("lab_box").Restart == "unless-stopped" && strings.Contains(out, "unless-stopped")
	},
	"mission_16": func(d *Docker, _ string) bool { return d.box("probe").Status == "running" },
	"mission_17": func(d *Docker, _ string) bool { return d.Images.has("registry.local/app:1.0") },
	"mission_18": func(d *Docker, out string) bool {
		site, pg := d.box("site"), d.box("pg")
		return strings.Contains(out, "64 bytes") && site.Restart == "always" && site.Env.m["DB_HOST"] == "pg" &&
			pg.mount("pg_data", "/var/lib/data") && has(pg.Networks, "prod") && has(site.Networks, "prod")
	},
}

// ─── Linux ───

func (s *Linux) text(p string) string { return *s.FS[p].Text }

func fieldsEq(s string, want ...string) bool {
	return strings.Join(strings.Fields(s), " ") == strings.Join(want, " ")
}

var linuxChecks = map[string]func(s *Linux, out string) bool{
	"mission_1": func(*Linux, string) bool { return true },
	"mission_2": func(_ *Linux, out string) bool { return strings.Contains(out, "Module boot ok") },
	"mission_3": func(s *Linux, _ string) bool {
		return strings.Contains(s.text(Home+"/backup/logs/app.old"), "app started") && s.FS[Home+"/backup/logs/app.log"] == nil
	},
	"mission_4": func(_ *Linux, out string) bool {
		return strings.Count(out, "ERROR") == 3 && strings.Contains(out, "base.log")
	},
	"mission_5": func(s *Linux, _ string) bool { _, ok := s.Procs[3777]; return !ok },
	"mission_6": func(_ *Linux, out string) bool { return strings.Contains(out, "hello") },
	"mission_7": func(s *Linux, _ string) bool { return *s.Units["radio"] == [2]string{"active", "enabled"} },
	"mission_8": func(s *Linux, out string) bool {
		return strings.Contains(out, "deploy finished") && s.FS[Home+"/ship/deploy.sh"].Mode&0o100 != 0
	},
	"mission_9": func(s *Linux, _ string) bool { return fieldsEq(s.text(Home+"/report.txt"), "start", "done") },
	"mission_10": func(_ *Linux, out string) bool {
		ls := lines(strings.TrimSpace(out))
		return len(ls) > 1 && fieldsEq(ls[0], "4", "10.0.0.9") && fieldsEq(ls[1], "3", "10.0.0.5")
	},
	"mission_11": func(s *Linux, out string) bool {
		return strings.Contains(s.text(Home+"/ship/config.yml"), "log_level: debug") && strings.TrimSpace(out) == "31400"
	},
	"mission_12": func(s *Linux, _ string) bool {
		for f := range s.Archives["/tmp/ship-logs.tar.gz"] {
			if strings.Contains(f, "radio.log") {
				return true
			}
		}
		return false
	},
	"mission_13": func(s *Linux, out string) bool { return strings.TrimSpace(out) == "vega: 5" && s.Exported["SHIP"] },
	"mission_14": func(_ *Linux, out string) bool { return perFile(out) },
	"mission_15": func(s *Linux, _ string) bool {
		for _, x := range s.Crontab {
			f := strings.Fields(x)
			if len(f) > 5 && strings.Contains(x, "backup.sh") && f[0] == "30" && (f[1] == "2" || f[1] == "02") && f[2] == "*" && f[3] == "*" && f[4] == "1-5" {
				return true
			}
		}
		return false
	},
	"mission_16": func(_ *Linux, out string) bool {
		return strings.Contains(out, "orion") && len(lines(strings.TrimSpace(out))) == 3
	},
	"mission_17": func(_ *Linux, out string) bool {
		return strings.Contains(out, "up ") && strings.Contains(out, "10.0.0.5")
	},
	"mission_18": func(s *Linux, _ string) bool {
		return strings.TrimSpace(s.text(Home+"/attack.txt")) == "10.0.0.9" && s.FS[Home+"/attack.txt"].Mode == 0o600
	},
}

// ─── PowerShell ───

func (s *PowerShell) proc(name string) bool {
	for _, p := range s.procs {
		if p.str("ProcessName") == name {
			return true
		}
	}
	return false
}

func (s *PowerShell) svc(name string) *psObj {
	for _, x := range s.services {
		if strings.EqualFold(x.str("Name"), name) {
			return x
		}
	}
	panic("нет службы")
}

func (s *PowerShell) fileText(p string) string { return *s.files.m[p] }

func contains(out string, words ...string) bool {
	for _, w := range words {
		if !strings.Contains(out, w) {
			return false
		}
	}
	return true
}

var psChecks = map[string]func(s *PowerShell, out string) bool{
	"mission_1": func(_ *PowerShell, out string) bool { return contains(out, "pwsh", "ProcessName") },
	"mission_2": func(_ *PowerShell, out string) bool { return contains(out, "StartType", "Property") },
	"mission_3": func(_ *PowerShell, out string) bool {
		return contains(out, "listening") && len(lines(strings.TrimSpace(out))) == 2
	},
	"mission_4": func(s *PowerShell, _ string) bool {
		return s.files.has(`C:\ship\backup\app.log`) && !s.files.has(`C:\ship\tmp`)
	},
	"mission_5": func(_ *PowerShell, out string) bool {
		return contains(out, "ship-radio") && !strings.Contains(out, "sshd") && !strings.Contains(out, "docker")
	},
	"mission_6": func(_ *PowerShell, out string) bool {
		ls := lines(strings.TrimSpace(out))
		var names []string
		for _, l := range ls[2:] {
			names = append(names, strings.Fields(l)[0])
		}
		return strings.Join(names, " ") == "runaway chrome chrome"
	},
	"mission_7": func(s *PowerShell, _ string) bool { return !s.proc("runaway") && s.proc("chrome") && s.proc("orion") },
	"mission_8": func(s *PowerShell, _ string) bool {
		return s.svc("ship-radio").str("Status") == "Running" && s.svc("sshd").str("StartType") == "Automatic"
	},
	"mission_9": func(_ *PowerShell, out string) bool { return contains(out, "Running", "Stopped", "Count") },
	"mission_10": func(s *PowerShell, out string) bool {
		n := strconv.Itoa(len(s.procs))
		return strings.TrimSpace(out) == "Процессов: "+n && textOf(s.vars.m["n"]) == n
	},
	"mission_11": func(s *PowerShell, out string) bool {
		var want []string
		for _, x := range s.services {
			want = append(want, x.str("Name")+": "+iif(x.str("Status") == "Running", "OK", "DOWN"))
		}
		got := lines(strings.TrimSpace(out))
		sort.Strings(got)
		sort.Strings(want)
		return strings.Join(got, "\n") == strings.Join(want, "\n")
	},
	"mission_12": func(s *PowerShell, _ string) bool {
		t := s.fileText(`C:\ship\rich.csv`)
		return contains(t, "Ada", "Chen", "Hana") && !strings.Contains(t, "Boris")
	},
	"mission_13": func(_ *PowerShell, out string) bool {
		return contains(out, "orion") && !strings.Contains(out, "chrome")
	},
	"mission_14": func(s *PowerShell, out string) bool {
		n := 0
		for _, f := range s.files.keys {
			if t := s.files.m[f]; t != nil && strings.HasSuffix(f, ".log") {
				for _, l := range lines(*t) {
					if strings.Contains(strings.ToUpper(l), "ERROR") {
						n++
					}
				}
			}
		}
		_, rest, _ := strings.Cut(out, ":")
		first, _, _ := strings.Cut(rest, "\n")
		return strings.TrimSpace(out) == strconv.Itoa(n) || strings.TrimSpace(first) == strconv.Itoa(n)
	},
	"mission_15": func(s *PowerShell, out string) bool {
		if !fieldsEq(lines(out)[0], "Name", "MB") {
			return false
		}
		for _, p := range s.procs {
			if !strings.Contains(out, strconv.Itoa(int(toF(p.m["WS"]))>>20)) {
				return false
			}
		}
		return true
	},
	"mission_16": func(s *PowerShell, _ string) bool {
		type row struct {
			n string
			m int
		}
		var want []row
		for _, p := range s.procs {
			if w := int(toF(p.m["WS"])); w > 100<<20 {
				want = append(want, row{p.str("ProcessName"), w >> 20})
			}
		}
		sort.SliceStable(want, func(i, j int) bool { return want[i].m > want[j].m })
		ls := lines(strings.ReplaceAll(s.fileText(`C:\ship\top.csv`), `"`, ""))
		if ls[0] != "Name,MB" || len(ls)-1 != len(want) {
			return false
		}
		for i, l := range ls[1:] {
			c := strings.Split(l, ",")
			f, err := strconv.ParseFloat(c[1], 64)
			if err != nil || c[0] != want[i].n || int(f) != want[i].m {
				return false
			}
		}
		for _, x := range s.services {
			if x.str("Status") == "Stopped" && x.str("StartType") == "Automatic" {
				return false
			}
		}
		return true
	},
}

// perFile — в отчёте у каждого файла своё число ошибок.
func perFile(out string) bool {
	for _, w := range [][2]string{{"radio.log", "1"}, {"lab.log", "0"}, {"base.log", "2"}} {
		ok := false
		for _, l := range lines(out) {
			f := strings.Fields(l)
			ok = ok || strings.Contains(l, w[0]) && len(f) > 0 && strings.HasSuffix(f[len(f)-1], w[1])
		}
		if !ok {
			return false
		}
	}
	return true
}
