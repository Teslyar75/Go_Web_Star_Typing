package termsim

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

type (
	dkLayer struct {
		ID          string `json:"id"`
		Instruction string `json:"instruction"`
		Size        int    `json:"size"`
		Cached      bool   `json:"cached"`
	}
	dkImage struct {
		Name   string    `json:"name"`
		Tag    string    `json:"tag"`
		Size   int       `json:"size"`
		Layers []dkLayer `json:"layers"`
	}
	dkPort struct {
		Host      int    `json:"host_port"`
		Container int    `json:"container_port"`
		Protocol  string `json:"protocol"`
	}
	dkMount struct {
		Source   string `json:"source"`
		Target   string `json:"target"`
		ReadOnly bool   `json:"read_only"`
		Type     string `json:"type"`
	}
	dkContainer struct {
		ID       string        `json:"id"`
		Name     string        `json:"name"`
		Image    string        `json:"image"`
		Command  []string      `json:"command"`
		Status   string        `json:"status"`
		Ports    []dkPort      `json:"ports"`
		Volumes  []dkMount     `json:"volumes"`
		Networks []string      `json:"networks"`
		Env      *omap[string] `json:"env"`
		Labels   *omap[string] `json:"labels"`
		Logs     []string      `json:"logs"`
		ExitCode int           `json:"exit_code"`
		Restart  string        `json:"restart"`
		Memory   string        `json:"memory"`
	}
	dkNetwork struct {
		Name       string   `json:"name"`
		Driver     string   `json:"driver"`
		Containers []string `json:"containers"`
		Subnet     string   `json:"subnet"`
		Gateway    string   `json:"gateway"`
	}
	dkVolume struct {
		Name       string        `json:"name"`
		Driver     string        `json:"driver"`
		Mountpoint string        `json:"mountpoint"`
		Labels     *omap[string] `json:"labels"`
	}
)

// Docker — учебный Docker CLI.
type Docker struct {
	Images     *omap[*dkImage]     `json:"images"`
	Containers *omap[*dkContainer] `json:"containers"`
	Networks   *omap[*dkNetwork]   `json:"networks"`
	Volumes    *omap[*dkVolume]    `json:"volumes"`
	Used       []int               `json:"used_host_ports"`
	Disk       int                 `json:"disk_usage"`
	Calls      []string            `json:"-"`
	newID      func() string
}

const maxObjects = 200

var dkShip = [][2]string{{"radio", "8080"}, {"orion", "9000"}, {"lab", "8888"}, {"scanner", "7777"}, {"base", "5432"}}

func layerID(x string) string {
	h := sha256.Sum256([]byte(x))
	return "sha256:" + hex.EncodeToString(h[:])[:12]
}

func randomID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func layer(ins string, size int) dkLayer { return dkLayer{layerID(ins), ins, size, true} }

func (i *dkImage) full() string { return i.Name + ":" + i.Tag }

func (i *dkImage) sum() *dkImage {
	i.Size = 0
	for _, l := range i.Layers {
		i.Size += l.Size
	}
	return i
}

// NewDocker создаёт стенд с образами корабля.
func NewDocker() *Docker {
	d := &Docker{Images: newMap[*dkImage](), Containers: newMap[*dkContainer](), Networks: newMap[*dkNetwork](),
		Volumes: newMap[*dkVolume](), newID: randomID}
	for _, x := range dkShip {
		img := &dkImage{Name: "ship/" + x[0], Tag: "latest", Layers: []dkLayer{layer("FROM scratch", 0),
			layer("COPY "+x[0]+" /app", 1<<20), layer("EXPOSE "+x[1], 0), layer(`CMD ["./`+x[0]+`"]`, 512<<10)}}
		d.Images.set(img.full(), img.sum())
	}
	return d
}

func parseRef(ref string) (string, string) {
	if i := strings.LastIndexByte(ref, ':'); i >= 0 && !strings.HasPrefix(ref, "sha256:") && !strings.Contains(ref[i+1:], "/") {
		return ref[:i], ref[i+1:]
	}
	return ref, "latest"
}

func (d *Docker) image(ref string) *dkImage {
	n, t := parseRef(ref)
	img := d.Images.m[n+":"+t]
	if img == nil {
		fail("pull access denied for ", ref, ", repository does not exist or may require 'docker login': image not found")
	}
	return img
}

func (d *Docker) list() []*dkContainer {
	out := make([]*dkContainer, 0, len(d.Containers.keys))
	for _, k := range d.Containers.keys {
		out = append(out, d.Containers.m[k])
	}
	return out
}

func (d *Docker) lookup(ref string) *dkContainer {
	if c := d.Containers.m[ref]; c != nil {
		return c
	}
	for _, c := range d.list() {
		if c.Name == ref {
			return c
		}
	}
	for _, c := range d.list() {
		if strings.HasPrefix(c.ID, ref) {
			return c
		}
	}
	return nil
}

func (d *Docker) must(ref string) *dkContainer {
	if ref == "" {
		fail("не указан контейнер (requires at least 1 argument)")
	}
	c := d.lookup(ref)
	if c == nil {
		fail("No such container: ", ref)
	}
	return c
}

func plainArgs(a []string) []string {
	var out []string
	for _, x := range a {
		if !strings.HasPrefix(x, "-") {
			out = append(out, x)
		}
	}
	return out
}

func first(a []string) string {
	if len(a) > 0 {
		return a[0]
	}
	return ""
}

func orEmpty(a []string) []string {
	if len(a) == 0 {
		return []string{""}
	}
	return a
}

func (d *Docker) busy(p int) bool {
	for _, x := range d.Used {
		if x == p {
			return true
		}
	}
	return false
}

func (d *Docker) release(c *dkContainer) {
	for _, p := range c.Ports {
		for i, x := range d.Used {
			if x == p.Host {
				d.Used = append(d.Used[:i:i], d.Used[i+1:]...)
				break
			}
		}
	}
}

func without(xs []string, x string) []string {
	out := []string{}
	for _, y := range xs {
		if y != x {
			out = append(out, y)
		}
	}
	return out
}

// ─── docker run ───

type dkRun struct {
	c      dkContainer
	image  string
	net    string
	detach bool
	rm     bool
}

func pint(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		fail("invalid literal for int() with base 10: '", s, "'")
	}
	return n
}

func parsePort(s string) dkPort {
	p := strings.Split(s, ":")
	if len(p) != 2 && len(p) != 3 {
		fail("Invalid port spec: ", s)
	}
	port, proto, ok := strings.Cut(p[len(p)-1], "/")
	return dkPort{pint(p[len(p)-2]), pint(port), iif(ok, proto, "tcp")}
}

func (d *Docker) parseVolume(s string) dkMount {
	p := strings.Split(s, ":")
	if len(p) == 1 {
		return dkMount{"vol_" + d.newID()[:8], p[0], false, "volume"}
	}
	m := dkMount{p[0], p[1], false, "volume"}
	if len(p) > 2 {
		m.ReadOnly = strings.Contains(p[2], "ro")
	}
	if p[0] != "" && strings.IndexByte("/.~", p[0][0]) >= 0 {
		m.Type = "bind"
	}
	return m
}

var rxBundle = regexp.MustCompile(`^-[ditP]{2,}$`)

func (d *Docker) parseRun(a []string) *dkRun {
	r := &dkRun{c: dkContainer{Command: []string{}, Ports: []dkPort{}, Volumes: []dkMount{}, Networks: []string{},
		Env: newMap[string](), Labels: newMap[string](), Logs: []string{}, Restart: "no", Status: "created"}}
	for i := 0; i < len(a); i++ {
		x := a[i]
		next := func() (string, bool) {
			if i++; i < len(a) {
				return a[i], true
			}
			return "", false
		}
		key, val, eq := strings.Cut(x, "=")
		switch {
		case x == "-d" || x == "--detach":
			r.detach = true
		case x == "--name" || x == "-n":
			r.c.Name, _ = next()
		case x == "-p" || x == "--publish":
			if v, ok := next(); ok {
				r.c.Ports = append(r.c.Ports, parsePort(v))
			}
		case x == "-v" || x == "--volume":
			if v, ok := next(); ok {
				r.c.Volumes = append(r.c.Volumes, d.parseVolume(v))
			}
		case x == "-e" || x == "--env" || x == "--label":
			if v, ok := next(); ok {
				k, w, _ := strings.Cut(v, "=")
				if x == "--label" {
					r.c.Labels.set(k, w)
				} else {
					r.c.Env.set(k, w)
				}
			}
		case x == "--rm":
			r.rm = true
		case has([]string{"--network", "--net", "--restart", "--memory", "-m"}, key):
			if !eq {
				val, _ = next()
			}
			switch key {
			case "--network", "--net":
				r.net = val
			case "--restart":
				r.c.Restart = val
			default:
				r.c.Memory = val
			}
		case has(strings.Fields("--mount --env-file --entrypoint -u --user -w --workdir --health-cmd --cpus --hostname -h"), x):
			v, _ := next()
			if x == "--mount" {
				o := map[string]string{}
				for _, kv := range strings.Split(v, ",") {
					k, w, _ := strings.Cut(kv, "=")
					o[k] = w
				}
				pick := func(ks ...string) string {
					for _, k := range ks {
						if w, ok := o[k]; ok {
							return w
						}
					}
					return ""
				}
				r.c.Volumes = append(r.c.Volumes, dkMount{pick("src", "source"), pick("dst", "target"), false, iif(o["type"] == "", "volume", o["type"])})
			}
		case rxBundle.MatchString(x):
			r.detach = r.detach || strings.Contains(x, "d")
		case strings.HasPrefix(x, "-"):
		default:
			r.image = x
			r.c.Command = append([]string{}, a[i+1:]...)
			i = len(a)
		}
	}
	if r.image == "" {
		fail(`"docker run" requires at least 1 argument (не указан образ)`)
	}
	return r
}

func (d *Docker) run(a []string) (string, int) {
	r := d.parseRun(a)
	img := d.image(r.image)
	if len(d.Containers.keys) >= maxObjects {
		fail("в тренажёре слишком много контейнеров — удали лишние: docker container prune")
	}
	if r.c.Name != "" {
		for _, c := range d.list() {
			if c.Name == r.c.Name {
				fail(`Conflict. The container name "`, r.c.Name, `" is already in use by container "`, c.ID,
					`". You have to remove (or rename) that container to be able to reuse that name.`)
			}
		}
	}
	for _, p := range r.c.Ports {
		if d.busy(p.Host) {
			fail("driver failed programming external connectivity on endpoint ", iif(r.c.Name == "", "container", r.c.Name),
				": Bind for 0.0.0.0:", strconv.Itoa(p.Host), " failed: port is already allocated")
		}
	}
	net := iif(r.net == "", "bridge", r.net)
	if net != "bridge" && !d.Networks.has(net) {
		fail("network ", net, " not found")
	}
	c := &r.c
	c.ID, c.Image = d.newID(), img.full()
	if c.Name == "" {
		c.Name = "ship_" + c.ID[:8]
	}
	for _, p := range c.Ports {
		if !d.busy(p.Host) {
			d.Used = append(d.Used, p.Host)
		}
	}
	if !d.Networks.has("bridge") {
		d.Networks.set("bridge", &dkNetwork{"bridge", "bridge", []string{}, "172.17.0.0/16", "172.17.0.1"})
	}
	c.Networks = append(c.Networks, net)
	d.Networks.m[net].Containers = append(d.Networks.m[net].Containers, c.ID)
	for _, v := range c.Volumes {
		if v.Type == "volume" && !d.Volumes.has(v.Source) {
			d.Volumes.set(v.Source, &dkVolume{v.Source, "local", "/var/lib/docker/volumes/" + v.Source + "/_data", newMap[string]()})
		}
	}
	d.Containers.set(c.ID, c)
	c.Logs = append(c.Logs, startupLogs(c)...)
	if r.detach {
		c.Status = "running"
		return c.ID + "\n", 0
	}
	c.Status = "stopped"
	out, code := strings.Join(c.Logs, "\n"), 0
	if len(c.Command) > 0 {
		if out, code = d.inside(c, c.Command); code != 0 {
			c.ExitCode = 127
		}
		c.Logs = append([]string{}, lines(out)...)
	}
	if r.rm {
		d.rm([]string{c.ID})
	}
	return out, code
}

func (c *dkContainer) short() string {
	n, _ := parseRef(c.Image)
	return n[strings.LastIndexByte(n, '/')+1:]
}

func startupLogs(c *dkContainer) []string {
	n := c.short()
	out := []string{"Starting module...", "Loading configuration...", "Initializing systems..."}
	out = append(out, map[string][]string{
		"radio":   {"Scanning frequencies...", "Found: Jazz, Swing, BBC World Service", "Receiver online at port 8080"},
		"orion":   {"Neural core initializing...", "Loading agent manifests...", "Agent 'Orion' ready on port 9000"},
		"lab":     {"Knowledge constellation loading...", "Entities: 1247, Connections: 8923", "Visualization ready on port 8888"},
		"scanner": {"Calibrating sensors...", "Frequency sweep complete", "Active on port 7777"},
		"base":    {"Pilot database connecting...", "Migrations up to date", "PostgreSQL ready on port 5432"},
	}[n]...)
	out = append(out, "Module ready ✓")
	for i := range out {
		out[i] = "[" + n + "] " + out[i]
	}
	return out
}

// ─── контейнеры ───

func (d *Docker) ps(a []string) (string, int) {
	all := d.list()
	var cs []*dkContainer
	for _, c := range all {
		if hasAny(a, "-a", "--all") || c.Status == "running" {
			cs = append(cs, c)
		}
	}
	flags := ""
	for i, x := range a {
		if strings.HasPrefix(x, "-") {
			flags += x
		}
		if (x == "--filter" || x == "-f") && i+1 < len(a) {
			key, val, _ := strings.Cut(a[i+1], "=")
			if val == "exited" {
				val = "stopped"
			}
			pool := cs
			if key == "status" {
				pool = all
			}
			cs = nil
			for _, c := range pool {
				if key == "status" && c.Status == val || key == "name" && strings.Contains(c.Name, val) || key == "network" && has(c.Networks, val) {
					cs = append(cs, c)
				}
			}
		}
	}
	if hasAny(a, "-q", "-aq", "-qa") {
		if strings.Contains(flags, "a") {
			cs = all
		}
		out := ""
		for _, c := range cs {
			out += c.ID + "\n"
		}
		return out, 0
	}
	if len(cs) == 0 {
		return "CONTAINER ID   IMAGE     COMMAND   CREATED   STATUS    PORTS     NAMES\n", 0
	}
	out := "CONTAINER ID   IMAGE                COMMAND                  CREATED         STATUS         PORTS                    NAMES\n"
	for _, c := range cs {
		var ports []string
		for _, p := range c.Ports {
			ports = append(ports, fmt.Sprintf("0.0.0.0:%d->%d/%s", p.Host, p.Container, p.Protocol))
		}
		cmd := strings.Join(c.Command, " ")
		if cmd == "" {
			cmd = "—"
			if img := d.Images.m[c.Image]; img != nil && len(img.Layers) > 0 {
				cmd = img.Layers[len(img.Layers)-1].Instruction
			}
		}
		if len([]rune(cmd)) > 40 {
			cmd = clip(cmd, 37) + "..."
		}
		st := c.Status
		if st == "stopped" {
			st = fmt.Sprintf("Exited (%d)", c.ExitCode)
		}
		out += c.ID + "   " + padR(c.Image, 20) + " " + padR(cmd, 24) + " 5 min ago      " + padR(st, 14) + " " +
			padR(iif(len(ports) == 0, "—", strings.Join(ports, ", ")), 22) + " " + c.Name + "\n"
	}
	return out, 0
}

func (d *Docker) logs(a []string) (string, int) {
	if len(a) == 0 {
		return "", 1
	}
	tail, name := -1, ""
	for i := 0; i < len(a); i++ {
		key, val, eq := strings.Cut(a[i], "=")
		if key == "--tail" || key == "-n" {
			if !eq {
				if i++; i < len(a) {
					val = a[i]
				}
			}
			if val != "all" {
				tail = max(0, pint(val))
			}
		} else if !strings.HasPrefix(a[i], "-") && name == "" {
			name = a[i]
		}
	}
	ls := d.must(name).Logs
	if tail >= 0 {
		ls = ls[max(0, len(ls)-tail):]
	}
	return strings.Join(ls, "\n") + "\n", 0
}

func (d *Docker) stop(a []string) (string, int) {
	if len(a) == 0 {
		fail(`"docker stop" requires at least 1 argument`)
	}
	for _, r := range a {
		c := d.lookup(r)
		if c == nil {
			fail("No such container: ", r)
		}
		if c.Status == "running" {
			c.Status, c.ExitCode = "stopped", 0
			d.release(c)
		}
	}
	return strings.Join(a, "\n") + "\n", 0
}

func (d *Docker) rm(a []string) (string, int) {
	t := plainArgs(a)
	if len(t) == 0 {
		return "", 1
	}
	for _, r := range t {
		c := d.lookup(r)
		if c == nil {
			fail("No such container: ", r)
		}
		if c.Status == "running" {
			if !hasAny(a, "-f", "--force") {
				fail("You cannot remove a running container ", c.ID, ". Stop the container before removing or use -f")
			}
			d.release(c)
		}
		for _, n := range d.Networks.m {
			n.Containers = without(n.Containers, c.ID)
		}
		d.Containers.del(c.ID)
	}
	return strings.Join(t, "\n") + "\n", 0
}

func (d *Docker) start(a []string) (string, int) {
	names := plainArgs(a)
	for _, r := range orEmpty(names) {
		c := d.must(r)
		if c.Status == "running" {
			continue
		}
		for _, p := range c.Ports {
			if d.busy(p.Host) {
				fail("Bind for 0.0.0.0:", strconv.Itoa(p.Host), " failed: port is already allocated")
			}
			d.Used = append(d.Used, p.Host)
		}
		c.Status, c.ExitCode = "running", 0
		c.Logs = append(c.Logs, startupLogs(c)...)
		c.Logs = c.Logs[max(0, len(c.Logs)-200):]
	}
	return strings.Join(names, "\n") + "\n", 0
}

func (d *Docker) inside(c *dkContainer, cmd []string) (string, int) {
	if len(cmd) > 0 && (cmd[0] == "sh" || cmd[0] == "bash") {
		for i, x := range cmd {
			if x == "-c" {
				if i+1 >= len(cmd) {
					fail("list index out of range")
				}
				cmd = shlex(cmd[i+1])
				break
			}
		}
	}
	head := first(cmd)
	switch head {
	case "sh", "bash":
		return "(оболочка внутри контейнера; в тренажёре выполняй команды сразу: docker exec " + c.Name + " ls /app)\n", 0
	case "env", "printenv":
		e := newMap[string]()
		e.set("PATH", "/usr/local/bin:/usr/bin:/bin")
		e.set("HOSTNAME", c.ID)
		for _, k := range c.Env.keys {
			e.set(k, c.Env.m[k])
		}
		if len(cmd) > 1 {
			if v, ok := e.m[cmd[1]]; ok {
				return v + "\n", 0
			}
			return "", 1
		}
		out := ""
		for _, k := range e.keys {
			out += k + "=" + e.m[k] + "\n"
		}
		return out, 0
	case "ls":
		path := "/"
		if p := plainArgs(cmd[1:]); len(p) > 0 {
			path = p[0]
		}
		t := map[string]string{"/": "app\nbin\netc\nusr\nvar\n", "/app": c.short() + "\nconfig.yml\nlog.txt\n"}
		for _, v := range c.Volumes {
			t[strings.TrimRight(v.Target, "/")] = "data.db\n"
		}
		p := strings.TrimRight(path, "/")
		if out, ok := t[iif(p == "", "/", p)]; ok {
			return out, 0
		}
		return "ls: " + path + ": No such file or directory\n", 0
	case "ping", "curl", "getent":
		host := ""
		for _, x := range cmd {
			if !strings.HasPrefix(x, "-") && x != "hosts" {
				host = x
			}
		}
		host = regexp.MustCompile(`^https?://|[:/].*$`).ReplaceAllString(host, "")
		host = regexp.MustCompile(`[:/].*$`).ReplaceAllString(host, "")
		found := host == "localhost"
		for _, x := range d.list() {
			if x == c || x.Status != "running" || x.Name != host {
				continue
			}
			for _, n := range x.Networks {
				found = found || n != "bridge" && has(c.Networks, n)
			}
		}
		if !found {
			return head + ": bad address '" + host + "' (контейнеры находят друг друга по имени только в общей своей сети)\n", 1
		}
		if head == "ping" {
			return "PING " + host + " (172.18.0.3): 56 data bytes\n64 bytes from 172.18.0.3: seq=0 ttl=64 time=0.08 ms\n", 0
		}
		return "hello from " + host + "\n", 0
	case "whoami":
		return "root\n", 0
	case "hostname":
		return c.ID + "\n", 0
	case "pwd":
		return "/app\n", 0
	case "date":
		return "Fri Nov 20 10:00:00 UTC 2026\n", 0
	case "ps":
		return "PID   USER     COMMAND\n1     root     ./" + c.short() + "\n", 0
	case "echo":
		return strings.Join(cmd[1:], " ") + "\n", 0
	case "cat":
		switch p := cmd[len(cmd)-1]; p {
		case "/app/config.yml":
			return "module: " + c.short() + "\n", 0
		case "/app/log.txt":
			return strings.Join(c.Logs, "\n") + "\n", 0
		case "/etc/os-release":
			return "NAME=\"Alpine Linux\"\n", 0
		default:
			return "cat: " + p + ": No such file or directory\n", 1
		}
	}
	return `OCI runtime exec failed: exec: "` + head + `": executable file not found in $PATH` + "\n", 127
}

func (d *Docker) exec(a []string) (string, int) {
	i := 0
	for i < len(a) && strings.HasPrefix(a[i], "-") {
		if has([]string{"-u", "--user", "-e", "-w"}, a[i]) {
			i++
		}
		i++
	}
	need := `"docker exec" requires at least 2 arguments: контейнер и команда`
	if i >= len(a) {
		fail(need)
	}
	c := d.must(a[i])
	if c.Status != "running" {
		fail("Container ", c.Name, " is not running")
	}
	if i+1 >= len(a) {
		fail(need)
	}
	return d.inside(c, a[i+1:])
}

// ─── inspect ───

func anys(xs []string) []any {
	out := []any{}
	for _, x := range xs {
		out = append(out, x)
	}
	return out
}

func (d *Docker) describe(c *dkContainer) *psObj {
	env, mounts := []any{}, []any{}
	labels, nets, ports := obj(""), obj(""), obj("")
	for _, k := range c.Env.keys {
		env = append(env, k+"="+c.Env.m[k])
	}
	for _, k := range c.Labels.keys {
		labels.set(k, c.Labels.m[k])
	}
	for _, v := range c.Volumes {
		mounts = append(mounts, obj("", "Type", v.Type, "Source", v.Source, "Destination", v.Target, "RW", !v.ReadOnly))
	}
	for _, n := range c.Networks {
		nets.set(n, obj("", "IPAddress", iif(n == "bridge", "172.17.0.2", "172.18.0.3")))
	}
	for _, p := range c.Ports {
		ports.set(fmt.Sprintf("%d/%s", p.Container, p.Protocol), []any{obj("", "HostPort", strconv.Itoa(p.Host))})
	}
	var mem any = int64(0)
	if c.Memory != "" {
		mem = c.Memory
	}
	return obj("", "Id", c.ID, "Name", "/"+c.Name, "Image", c.Image,
		"State", obj("", "Status", iif(c.Status == "stopped", "exited", c.Status), "Running", c.Status == "running", "ExitCode", int64(c.ExitCode)),
		"Config", obj("", "Env", env, "Cmd", anys(c.Command), "Labels", labels),
		"HostConfig", obj("", "RestartPolicy", obj("", "Name", c.Restart), "Memory", mem),
		"Mounts", mounts, "NetworkSettings", obj("", "Networks", nets, "Ports", ports))
}

func (d *Docker) net(name string) *dkNetwork {
	n := d.Networks.m[name]
	if n == nil {
		fail("network ", name, " not found")
	}
	return n
}

func (d *Docker) netInfo(name string) any {
	n := d.net(name)
	cs := obj("")
	for _, id := range n.Containers {
		if c := d.Containers.m[id]; c != nil {
			cs.set(id, obj("", "Name", c.Name))
		}
	}
	return obj("", "Name", name, "Driver", n.Driver, "Containers", cs)
}

func (d *Docker) volInfo(name string) any {
	v := d.Volumes.m[name]
	if v == nil {
		fail("No such volume: ", name)
	}
	return obj("", "Name", v.Name, "Driver", v.Driver, "Mountpoint", v.Mountpoint)
}

// dump4 — JSON с отступом в четыре пробела; ascii экранирует не-ASCII, как json.dumps.
func dump4(v any) string {
	s := toJSONText(v, "")
	ls := strings.Split(s, "\n")
	for i, l := range ls {
		n := len(l) - len(strings.TrimLeft(l, " "))
		ls[i] = strings.Repeat(" ", n) + l
	}
	return strings.Join(ls, "\n") + "\n"
}

func compactJSON(v any) string {
	var b bytes.Buffer
	if json.Compact(&b, []byte(toJSONText(v, ""))) != nil {
		return ""
	}
	var out strings.Builder
	in := false
	s := b.String()
	for i := 0; i < len(s); i++ {
		out.WriteByte(s[i])
		if s[i] == '"' && (i == 0 || s[i-1] != '\\') {
			in = !in
		} else if !in && (s[i] == ',' || s[i] == ':') {
			out.WriteByte(' ')
		}
	}
	return out.String()
}

var rxGoTpl = regexp.MustCompile(`\{\{\s*(?:json\s+)?(\.[\p{L}\p{N}_.]*)\s*\}\}`)

func (d *Docker) inspect(a []string) (string, int) {
	format := ""
	var names []string
	for i := 0; i < len(a); i++ {
		key, val, eq := strings.Cut(a[i], "=")
		if key != "-f" && key != "--format" {
			names = append(names, a[i])
			continue
		}
		if !eq {
			if i++; i < len(a) {
				val = a[i]
			}
		}
		format = val
	}
	out := []any{}
	for _, r := range orEmpty(names) {
		if c := d.lookup(r); r != "" && c != nil {
			out = append(out, d.describe(c))
		} else if d.Networks.has(r) {
			out = append(out, d.netInfo(r))
		} else if d.Volumes.has(r) {
			out = append(out, d.volInfo(r))
		} else {
			n, t := parseRef(r)
			img := d.Images.m[n+":"+t]
			if img == nil {
				fail("No such object: ", r)
			}
			ids := []any{}
			for _, l := range img.Layers {
				ids = append(ids, l.ID)
			}
			out = append(out, obj("", "RepoTags", []any{img.full()}, "Size", int64(img.Size), "RootFS", obj("", "Layers", ids),
				"Config", obj("", "Cmd", img.Layers[len(img.Layers)-1].Instruction)))
		}
	}
	if format == "" {
		return dump4(out), 0
	}
	text := ""
	for _, o := range out {
		text += rxGoTpl.ReplaceAllStringFunc(format, func(m string) string {
			cur := o
			for _, part := range strings.Split(rxGoTpl.FindStringSubmatch(m)[1], ".") {
				if part == "" {
					continue
				}
				x, ok := cur.(*psObj)
				if !ok || !x.has(part) {
					fail(`template parsing error: map has no entry for key "`, part, `"`)
				}
				cur = x.m[part]
			}
			if s, ok := cur.(string); ok {
				return s
			}
			return compactJSON(cur)
		}) + "\n"
	}
	return text, 0
}

// ─── образы, сборка ───

func (d *Docker) build(a []string) (string, int) {
	tag, ctx := "", false
	for i := 0; i < len(a); i++ {
		if a[i] == "-t" && i+1 < len(a) {
			tag = a[i+1]
		}
		if !strings.HasPrefix(a[i], "-") && (i == 0 || !has([]string{"-t", "--tag", "-f"}, a[i-1])) {
			ctx = true
		}
	}
	if tag == "" {
		fail("requires a tag with -t")
	}
	if !ctx {
		fail(`"docker build" requires exactly 1 argument: контекст сборки, обычно точка`)
	}
	n, v := parseRef(tag)
	cmd := `CMD ["python", "app.py"]`
	img := &dkImage{Name: n, Tag: v, Layers: []dkLayer{layer("FROM ship/base", 1536<<10), layer("COPY app.py /app", 2048), layer("EXPOSE 8080", 0), layer(cmd, 0)}}
	d.putImage(img.sum())
	return strings.Join([]string{"Sending build context to Docker daemon  2.56kB", "Step 1/4 : FROM ship/base", " ---> " + layerID("FROM ship/base"),
		"Step 2/4 : COPY app.py /app", " ---> Using cache", " ---> " + layerID("COPY app.py /app"), "Step 3/4 : EXPOSE 8080", " ---> Using cache",
		" ---> " + layerID("EXPOSE 8080"), "Step 4/4 : " + cmd, " ---> Running in abcdef123456", " ---> " + layerID(cmd),
		"Successfully built " + layerID("final")[:12], "Successfully tagged " + tag}, "\n") + "\n", 0
}

func (d *Docker) putImage(img *dkImage) {
	if !d.Images.has(img.full()) && len(d.Images.keys) >= maxObjects {
		fail("no space left on device")
	}
	d.Images.set(img.full(), img)
}

func (d *Docker) usedImages() map[string]bool {
	out := map[string]bool{}
	for _, c := range d.list() {
		out[c.Image] = true
	}
	return out
}

func (d *Docker) usedVolumes(all bool) map[string]bool {
	out := map[string]bool{}
	for _, c := range d.list() {
		for _, v := range c.Volumes {
			if all || v.Type == "volume" {
				out[v.Source] = true
			}
		}
	}
	return out
}

func (d *Docker) dropImages() int {
	used, n := d.usedImages(), 0
	for _, k := range append([]string{}, d.Images.keys...) {
		if !used[k] && !strings.HasPrefix(k, "ship/") {
			d.Images.del(k)
			n++
		}
	}
	return n
}

func (d *Docker) dropVolumes(all bool) int {
	used, n := d.usedVolumes(all), 0
	for _, k := range append([]string{}, d.Volumes.keys...) {
		if !used[k] {
			d.Volumes.del(k)
			n++
		}
	}
	return n
}

func (d *Docker) dropContainers() int {
	n := 0
	for _, c := range d.list() {
		if c.Status != "running" {
			d.rm([]string{c.ID})
			n++
		}
	}
	return n
}

func (d *Docker) compose() []*dkContainer {
	var out []*dkContainer
	for _, c := range d.list() {
		if strings.HasPrefix(c.Name, "compose_") {
			out = append(out, c)
		}
	}
	return out
}

var dkHost = [][2]string{
	{".dockerignore", ".git\nnode_modules\n*.log\n.env\n"},
	{"Dockerfile", "FROM ship/base\nWORKDIR /app\nCOPY app.py /app\nEXPOSE 8080\nCMD [\"python\", \"app.py\"]\n"},
	{"app.py", "print(\"ship app started\")\n"},
	{"compose.yml", "services:\n  orion:\n    image: ship/orion\n    ports: [\"9000:9000\"]\n    depends_on: [base]\n" +
		"  lab:\n    image: ship/lab\n  base:\n    image: ship/base\n    volumes: [db_data:/var/lib/data]\nvolumes:\n  db_data:\n"},
}

func (d *Docker) host(t []string) (string, int) {
	switch t[0] {
	case "pwd":
		return "/home/orion/app\n", 0
	case "ls":
		hidden, out := false, ""
		for _, x := range t[1:] {
			hidden = hidden || strings.HasPrefix(x, "-") && strings.Contains(x, "a")
		}
		for _, f := range dkHost {
			if hidden || f[0][0] != '.' {
				out += f[0] + "\n"
			}
		}
		return out, 0
	}
	out := ""
next:
	for _, n := range t[1:] {
		for _, f := range dkHost {
			if f[0] == strings.TrimPrefix(n, "./") {
				out += f[1]
				continue next
			}
		}
		return "cat: " + n + ": No such file or directory\n", 1
	}
	return out, 0
}

type dkCmd = func(d *Docker, a []string) (string, int)

var dkCmds map[string]dkCmd

func init() {
	two := func(a []string, what string) (string, string) {
		n := plainArgs(a)
		if len(n) != 2 {
			fail("вид команды: ", what)
		}
		return n[0], n[1]
	}
	dkCmds = map[string]dkCmd{
		"run": (*Docker).run, "ps": (*Docker).ps, "logs": (*Docker).logs, "stop": (*Docker).stop, "rm": (*Docker).rm,
		"start": (*Docker).start, "exec": (*Docker).exec, "inspect": (*Docker).inspect, "build": (*Docker).build,
		"images": func(d *Docker, _ []string) (string, int) {
			out := "REPOSITORY          TAG       IMAGE ID       CREATED       SIZE\n"
			for _, k := range d.Images.keys {
				i := d.Images.m[k]
				id := "sha256:0"
				if len(i.Layers) > 0 {
					id = i.Layers[0].ID
				}
				out += fmt.Sprintf("%s %s %s 5 min ago      %.1fMB\n", padR(i.Name, 18), padR(i.Tag, 9), padR(id, 14), float64(i.Size)/(1<<20))
			}
			return out, 0
		},
		"pull": func(d *Docker, a []string) (string, int) {
			if len(a) == 0 {
				return "", 1
			}
			n, t := parseRef(a[0])
			key := n + ":" + t
			if d.Images.has(key) {
				return "Status: Image is up to date for " + a[0] + "\n", 0
			}
			known := false
			for _, p := range strings.Fields("nginx redis postgres python alpine ubuntu node ship/") {
				known = known || strings.HasPrefix(n, p)
			}
			if !known {
				fail("pull access denied for ", n, ", repository does not exist or may require 'docker login'")
			}
			d.putImage((&dkImage{Name: n, Tag: t, Layers: []dkLayer{layer("PULL "+key, 48<<20)}}).sum())
			return "Pulling from " + n + "\nDigest: sha256:abcdef123456\nStatus: Downloaded newer image for " + a[0] + "\n", 0
		},
		"port": func(d *Docker, a []string) (string, int) {
			if len(a) == 0 {
				return "", 1
			}
			c := d.lookup(a[0])
			if c == nil {
				fail("No such container: ", a[0])
			}
			out := ""
			for _, p := range c.Ports {
				out += fmt.Sprintf("%d/%s -> 0.0.0.0:%d\n", p.Container, p.Protocol, p.Host)
			}
			return out, 0
		},
		"restart": func(d *Docker, a []string) (string, int) {
			n := plainArgs(a)
			for _, r := range orEmpty(n) {
				d.stop([]string{d.must(r).ID})
			}
			return d.start(n)
		},
		"kill": func(d *Docker, a []string) (string, int) {
			n := plainArgs(a)
			for _, r := range orEmpty(n) {
				d.must(r)
			}
			for _, r := range n {
				c := d.must(r)
				d.stop([]string{c.ID})
				c.ExitCode = 137
			}
			return strings.Join(n, "\n") + "\n", 0
		},
		"rename": func(d *Docker, a []string) (string, int) {
			if len(a) != 2 {
				fail(`"docker rename" requires exactly 2 arguments`)
			}
			d.must(a[0]).Name = a[1]
			return "", 0
		},
		"stats": func(d *Docker, _ []string) (string, int) {
			out, i := "CONTAINER ID   NAME            CPU %     MEM USAGE / LIMIT\n", 0
			for _, c := range d.list() {
				if c.Status == "running" {
					out += fmt.Sprintf("%s %s %.2f%%     %dMiB / %s\n", padR(c.ID, 14), padR(c.Name, 15), 0.4+float64(i), 38+11*i, iif(c.Memory == "", "7.6GiB", c.Memory))
					i++
				}
			}
			return out, 0
		},
		"top": func(d *Docker, a []string) (string, int) {
			return "UID    PID    CMD\nroot   4021   ./" + d.must(first(plainArgs(a))).short() + "\n", 0
		},
		"cp": func(d *Docker, a []string) (string, int) {
			n := plainArgs(a)
			if len(n) != 2 || strings.Contains(n[0], ":") == strings.Contains(n[1], ":") {
				fail("вид команды: docker cp КОНТЕЙНЕР:ПУТЬ ПУТЬ или docker cp ПУТЬ КОНТЕЙНЕР:ПУТЬ")
			}
			from := strings.Contains(n[0], ":")
			ref, _, _ := strings.Cut(iif(from, n[0], n[1]), ":")
			return "Successfully copied 2.05kB " + iif(from, "from", "to") + " " + d.must(ref).Name + "\n", 0
		},
		"tag": func(d *Docker, a []string) (string, int) {
			if len(a) != 2 {
				fail(`"docker tag" requires exactly 2 arguments: исходный образ и новое имя`)
			}
			src := d.image(a[0])
			n, t := parseRef(a[1])
			d.putImage(&dkImage{Name: n, Tag: t, Size: src.Size, Layers: append([]dkLayer{}, src.Layers...)})
			return "", 0
		},
		"rmi": func(d *Docker, a []string) (string, int) {
			out := ""
			for _, r := range plainArgs(a) {
				img := d.image(r)
				for _, c := range d.list() {
					if c.Image == img.full() && !has(a, "-f") {
						fail(`conflict: unable to remove repository reference "`, r, `" - container `, c.ID, " is using it")
					}
				}
				d.Images.del(img.full())
				out += "Untagged: " + img.full() + "\n"
			}
			return out, 0
		},
		"push": func(d *Docker, a []string) (string, int) {
			i := d.image(first(plainArgs(a)))
			return "The push refers to repository [docker.io/" + i.Name + "]\n" + i.Tag + ": digest: sha256:abcdef123456 size: 1573\n", 0
		},
		"history": func(d *Docker, a []string) (string, int) {
			i := d.image(first(plainArgs(a)))
			out := "IMAGE          CREATED BY                      SIZE\n"
			for k := len(i.Layers) - 1; k >= 0; k-- {
				l := i.Layers[k]
				out += padR(l.ID[min(7, len(l.ID)):min(19, len(l.ID))], 14) + " " + padR(l.Instruction, 31) + " " + strconv.Itoa(l.Size) + "B\n"
			}
			return out, 0
		},
		"image prune": func(d *Docker, a []string) (string, int) {
			n := 0
			if has(a, "-a") {
				n = d.dropImages()
			}
			return fmt.Sprintf("Deleted Images: %d\n", n), 0
		},
		"container prune": func(d *Docker, _ []string) (string, int) {
			return fmt.Sprintf("Deleted Containers: %d\n", d.dropContainers()), 0
		},
		"system prune": func(d *Docker, _ []string) (string, int) {
			c, i, v, n := d.dropContainers(), d.dropImages(), d.dropVolumes(false), 0
			for _, k := range append([]string{}, d.Networks.keys...) {
				if k != "bridge" && len(d.Networks.m[k].Containers) == 0 {
					d.Networks.del(k)
					n++
				}
			}
			return fmt.Sprintf("Deleted Containers: %d\nDeleted Images: %d\nDeleted Volumes: %d\nDeleted Networks: %d\nTotal reclaimed space: 0B\n", c, i, v, n), 0
		},
		"system df": func(d *Docker, _ []string) (string, int) {
			run, size := 0, 0
			for _, c := range d.list() {
				if c.Status == "running" {
					run++
				}
			}
			for _, i := range d.Images.m {
				size += i.Size
			}
			return fmt.Sprintf("TYPE            TOTAL     ACTIVE    SIZE\nImages          %-9d %-9d %.1fMB\nContainers      %-9d %-9d 0B\nLocal Volumes   %-9d 0         0B\n",
				len(d.Images.keys), len(d.usedImages()), float64(size)/(1<<20), len(d.Containers.keys), run, len(d.Volumes.keys)), 0
		},
		"volume ls": func(d *Docker, _ []string) (string, int) {
			out := "DRIVER    VOLUME NAME\n"
			for _, k := range d.Volumes.keys {
				out += padR(d.Volumes.m[k].Driver, 9) + " " + d.Volumes.m[k].Name + "\n"
			}
			return out, 0
		},
		"volume create": func(d *Docker, a []string) (string, int) {
			n := first(plainArgs(a))
			if n == "" {
				n = "vol_" + d.newID()[:8]
			}
			if d.Volumes.has(n) {
				fail("volume ", n, " already exists")
			}
			if len(d.Volumes.keys) >= maxObjects {
				fail("no space left on device")
			}
			d.Volumes.set(n, &dkVolume{n, "local", "/var/lib/docker/volumes/" + n + "/_data", newMap[string]()})
			return n + "\n", 0
		},
		"volume rm": func(d *Docker, a []string) (string, int) {
			for _, n := range a {
				if !d.Volumes.has(n) {
					fail("No such volume: ", n)
				}
				d.Volumes.del(n)
			}
			return strings.Join(a, "\n") + "\n", 0
		},
		"volume prune": func(d *Docker, _ []string) (string, int) {
			return fmt.Sprintf("Deleted Volumes: %d\n", d.dropVolumes(true)), 0
		},
		"volume inspect": func(d *Docker, a []string) (string, int) {
			out := []any{}
			for _, n := range plainArgs(a) {
				out = append(out, d.volInfo(n))
			}
			return dump4(out), 0
		},
		"network ls": func(d *Docker, _ []string) (string, int) {
			out := "NETWORK ID     NAME      DRIVER    SCOPE\n"
			for _, k := range d.Networks.keys {
				n := d.Networks.m[k]
				out += padR(clip(n.Name, 12), 14) + " " + padR(n.Name, 9) + " " + padR(n.Driver, 9) + " local\n"
			}
			return out, 0
		},
		"network create": func(d *Docker, a []string) (string, int) {
			n, driver := "", "bridge"
			for i := 0; i < len(a); i++ {
				if a[i] == "-d" && i+1 < len(a) {
					i++
					driver = a[i]
				} else if !strings.HasPrefix(a[i], "-") {
					n = a[i]
				}
			}
			if n == "" {
				fail("network name is required")
			}
			if d.Networks.has(n) {
				fail("network with name ", n, " already exists")
			}
			if len(d.Networks.keys) >= maxObjects {
				fail("no space left on device")
			}
			d.Networks.set(n, &dkNetwork{Name: n, Driver: driver, Containers: []string{}})
			return n + "\n", 0
		},
		"network rm": func(d *Docker, a []string) (string, int) {
			ns := plainArgs(a)
			for _, n := range ns {
				if len(d.net(n).Containers) > 0 {
					fail("error while removing network: network ", n, " has active endpoints")
				}
				d.Networks.del(n)
			}
			return strings.Join(ns, "\n") + "\n", 0
		},
		"network inspect": func(d *Docker, a []string) (string, int) {
			out := []any{}
			for _, n := range plainArgs(a) {
				out = append(out, d.netInfo(n))
			}
			return dump4(out), 0
		},
		"network connect": func(d *Docker, a []string) (string, int) {
			x, y := two(a, "docker network connect СЕТЬ КОНТЕЙНЕР")
			n, c := d.net(x), d.must(y)
			if !has(n.Containers, c.ID) {
				n.Containers = append(n.Containers, c.ID)
				c.Networks = append(c.Networks, n.Name)
			}
			return "", 0
		},
		"network disconnect": func(d *Docker, a []string) (string, int) {
			x, y := two(a, "docker network disconnect СЕТЬ КОНТЕЙНЕР")
			n, c := d.net(x), d.must(y)
			n.Containers, c.Networks = without(n.Containers, c.ID), without(c.Networks, n.Name)
			return "", 0
		},
		"compose up": func(d *Docker, a []string) (string, int) {
			svcs := plainArgs(a)
			if len(svcs) == 0 {
				svcs = []string{"orion", "lab", "base"}
			}
			var out []string
			for _, s := range svcs {
				ok := false
				for _, x := range dkShip {
					ok = ok || x[0] == s
				}
				if !ok {
					fail("Service ", s, " not defined in compose file")
				}
				name := "compose_" + s
				if c := d.lookup(name); c != nil && c.Name == name && c.Status == "running" {
					out = append(out, "Container "+name+"  Running")
					continue
				}
				d.run([]string{"--name", name, "-d", "ship/" + s + ":latest"})
				out = append(out, "Container "+name+"  Started")
			}
			return strings.Join(out, "\n") + "\n", 0
		},
		"compose down": func(d *Docker, a []string) (string, int) {
			out := ""
			for _, c := range d.compose() {
				d.rm([]string{"-f", c.ID})
				out += c.Name + "\n"
			}
			if hasAny(a, "-v", "--volumes") {
				for _, v := range append([]string{}, d.Volumes.keys...) {
					if strings.HasPrefix(v, "compose_") {
						d.Volumes.del(v)
						out += "volume " + v + "\n"
					}
				}
			}
			return iif(out == "", "Nothing to remove\n", out), 0
		},
		"compose ps": func(d *Docker, _ []string) (string, int) {
			out := "NAME                IMAGE                COMMAND                  SERVICE             CREATED         STATUS         PORTS\n"
			for _, c := range d.compose() {
				var ports []string
				for _, p := range c.Ports {
					ports = append(ports, fmt.Sprintf("%d:%d", p.Host, p.Container))
				}
				out += padR(c.Name, 18) + " " + padR(c.Image, 20) + " " + padR(clip(strings.Join(c.Command, " "), 24), 24) + " " +
					padR(strings.ReplaceAll(c.Name, "compose_", ""), 17) + " 5 min ago      " + padR(c.Status, 14) + " " + iif(len(ports) == 0, "—", strings.Join(ports, ", ")) + "\n"
			}
			return out, 0
		},
		"compose logs": func(d *Docker, a []string) (string, int) {
			want, out := plainArgs(a), ""
			for _, c := range d.compose() {
				if len(want) == 0 || has(want, c.Name[8:]) {
					for _, l := range c.Logs {
						out += c.Name[8:] + "  | " + l + "\n"
					}
				}
			}
			return out, 0
		},
		"compose exec": func(d *Docker, a []string) (string, int) {
			var n []string
			for _, x := range a {
				if !has([]string{"-it", "-T", "-i", "-t"}, x) {
					n = append(n, x)
				}
			}
			if len(n) == 0 {
				return "не указан сервис\n", 1
			}
			return d.exec(append([]string{"compose_" + n[0]}, n[1:]...))
		},
		"compose restart": func(d *Docker, a []string) (string, int) {
			out := ""
			for _, c := range d.compose() {
				if len(a) == 0 || has(a, c.Name[8:]) {
					d.stop([]string{c.ID})
					d.start([]string{c.ID})
					out += "Container " + c.Name + "  Started\n"
				}
			}
			return out, 0
		},
		"compose config": func(*Docker, []string) (string, int) { return dkHost[3][1], 0 },
	}
}

// shlex делит строку как POSIX-оболочка: кавычки и обратная косая черта.
func shlex(s string) []string {
	var out []string
	var b strings.Builder
	in := false
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case space(c):
			if in {
				out = append(out, b.String())
				b.Reset()
				in = false
			}
			i++
		case c == '\'':
			e := strings.IndexByte(s[i+1:], '\'')
			if e < 0 {
				fail("No closing quotation")
			}
			b.WriteString(s[i+1 : i+1+e])
			in = true
			i += e + 2
		case c == '"':
			in = true
			for i++; ; i++ {
				if i >= len(s) {
					fail("No closing quotation")
				}
				if s[i] == '"' {
					i++
					break
				}
				if s[i] == '\\' && i+1 < len(s) && (s[i+1] == '"' || s[i+1] == '\\') {
					i++
				}
				b.WriteByte(s[i])
			}
		case c == '\\':
			if i+1 >= len(s) {
				fail("No escaped character")
			}
			b.WriteByte(s[i+1])
			in = true
			i += 2
		default:
			b.WriteByte(c)
			in = true
			i++
		}
	}
	if in {
		out = append(out, b.String())
	}
	return out
}

var dkAliases = map[string]string{"container ls": "ps", "container rm": "rm", "container stop": "stop", "container start": "start",
	"container logs": "logs", "image ls": "images", "image rm": "rmi", "image pull": "pull", "image build": "build"}

// Execute выполняет строку и возвращает вывод и код.
func (d *Docker) Execute(line string) (out string, code int) {
	d.Calls = append(d.Calls, strings.TrimSpace(line))
	if e := catch(func() { out, code = d.execute(shlex(strings.TrimSpace(line))) }); e != nil {
		return "docker: " + e.text, 1
	}
	return clip(out, 20000), code
}

func (d *Docker) execute(t []string) (string, int) {
	if len(t) > 0 && has([]string{"cat", "ls", "pwd"}, t[0]) {
		return d.host(t)
	}
	if len(t) == 0 || t[0] != "docker" {
		return "docker: invalid command\n", 1
	}
	if len(t) < 2 {
		return "docker: \"docker\" requires a command\n", 1
	}
	sub, a := t[1], t[2:]
	if sub == "compose" {
		if len(a) == 0 {
			return "docker compose: \"compose\" requires a command\n", 1
		}
		f := dkCmds["compose "+a[0]]
		if f == nil {
			return "docker compose: '" + a[0] + "' is not a docker compose command.\n", 1
		}
		return f(d, a[1:])
	}
	if len(a) > 0 {
		if x := dkAliases[sub+" "+a[0]]; x != "" {
			sub, a = x, a[1:]
		}
	}
	if sub == "--version" || sub == "-v" || sub == "version" {
		return "Docker version 27.3.1, build ce12230\n", 0
	}
	if len(a) > 0 && has([]string{"volume", "network", "system", "image", "container"}, sub) {
		if f := dkCmds[sub+" "+a[0]]; f != nil {
			return f(d, a[1:])
		}
	}
	f := dkCmds[sub]
	if f == nil || strings.Contains(sub, " ") {
		return "docker: '" + sub + "' is not a docker command.\nSee 'docker --help'.\n", 1
	}
	return f(d, a)
}

func loadDocker(raw []byte) (*Docker, error) {
	d := NewDocker()
	fresh := *d
	if err := json.Unmarshal(raw, d); err != nil {
		return nil, err
	}
	if d.Images == nil || d.Containers == nil || d.Networks == nil || d.Volumes == nil {
		return &fresh, nil
	}
	for k, c := range d.Containers.m {
		if c == nil {
			return nil, fmt.Errorf("контейнер %s повреждён", k)
		}
		if c.Env == nil {
			c.Env = newMap[string]()
		}
		if c.Labels == nil {
			c.Labels = newMap[string]()
		}
		if c.Restart == "" {
			c.Restart = "no"
		}
	}
	d.newID = randomID
	return d, nil
}
