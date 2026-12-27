package term

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"strconv"
	"strings"
	"unicode"
)

// DockerSim — чистый симулятор Docker CLI без CGO.
type DockerSim struct {
	Images         map[string]*Image      // key: name:tag
	Containers     map[string]*Container  // key: container id
	Networks       map[string]*Network    `json:"networks"`
	Volumes        map[string]*Volume     `json:"volumes"`
	usedHostPorts  map[int]struct{}       `json:"-"`
	diskUsage      int                    `json:"disk_usage"`
	layerCache     map[string]ImageLayer  `json:"-"`
}

var shipImages = map[string]string{
	"radio":   "ship/radio:latest",
	"orion":   "ship/orion:latest",
	"lab":     "ship/lab:latest",
	"scanner": "ship/scanner:latest",
	"base":    "ship/base:latest",
}

func NewDockerSim() *DockerSim {
	d := &DockerSim{
		Images:        make(map[string]*Image),
		Containers:    make(map[string]*Container),
		Networks:      make(map[string]*Network),
		Volumes:       make(map[string]*Volume),
		usedHostPorts: make(map[int]struct{}),
		layerCache:    make(map[string]ImageLayer),
	}
	d.initBuiltinImages()
	return d
}

func (d *DockerSim) initBuiltinImages() {
	for short, full := range shipImages {
		idx := strings.LastIndex(full, ":")
		imgName, tag := full[:idx], full[idx+1:]
		img := &Image{Name: imgName, Tag: tag}
		img.Layers = []ImageLayer{
			{ID: layerID("FROM scratch"), Instruction: "FROM scratch", Size: 0, Cached: true},
			{ID: layerID("COPY " + short + " /app"), Instruction: "COPY " + short + " /app", Size: 1024 * 1024, Cached: true},
			{ID: layerID("EXPOSE " + strconv.Itoa(defaultShipPort(short))), Instruction: "EXPOSE " + strconv.Itoa(defaultShipPort(short)), Size: 0, Cached: true},
			{ID: layerID(fmt.Sprintf(`CMD ["./%s"]`, short)), Instruction: fmt.Sprintf(`CMD ["./%s"]`, short), Size: 512 * 1024, Cached: true},
		}
		for _, l := range img.Layers {
			img.Size += l.Size
		}
		d.Images[img.FullName()] = img
	}
}

func defaultShipPort(short string) int {
	switch short {
	case "radio":
		return 8080
	case "orion":
		return 9000
	case "lab":
		return 8888
	case "scanner":
		return 7777
	case "base":
		return 5432
	default:
		return 80
	}
}

func layerID(instruction string) string {
	h := fnv.New64a()
	_, _ = h.Write([]byte(instruction))
	// как в Python: "sha256:" + str(hash)[2:14] — детерминированный суррогат
	n := int64(h.Sum64())
	s := strconv.FormatInt(n, 10)
	if len(s) < 12 {
		s = s + "000000000000"
	}
	return "sha256:" + s[0:min(12, len(s))]
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func (d *DockerSim) containerID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func randHex(n int) string {
	b := make([]byte, (n+1)/2)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)[:n]
}

func (d *DockerSim) parseImageRef(ref string) (name, tag string) {
	if strings.Contains(ref, ":") && !strings.HasPrefix(ref, "sha256:") {
		parts := strings.SplitN(ref, ":", 2)
		second := parts[1]
		if strings.Contains(second, "/") || strings.Contains(second, ".") {
			return ref, "latest"
		}
		return parts[0], second
	}
	return ref, "latest"
}

func (d *DockerSim) getImage(ref string) (*Image, error) {
	name, tag := d.parseImageRef(ref)
	key := name + ":" + tag
	img, ok := d.Images[key]
	if !ok {
		return nil, dockerErr(fmt.Sprintf("pull access denied for %s, repository does not exist or may require 'docker login': image not found", ref))
	}
	return img, nil
}

func (d *DockerSim) findContainer(nameOrID string) *Container {
	if c, ok := d.Containers[nameOrID]; ok {
		return c
	}
	for _, c := range d.Containers {
		if c.Name == nameOrID {
			return c
		}
	}
	for id, c := range d.Containers {
		if strings.HasPrefix(id, nameOrID) {
			return c
		}
	}
	return nil
}

func copyImage(img *Image) Image {
	out := Image{Name: img.Name, Tag: img.Tag, Size: img.Size}
	if len(img.Layers) > 0 {
		out.Layers = append([]ImageLayer(nil), img.Layers...)
	}
	return out
}

// Execute разбирает строку вида `docker ...`.
func (d *DockerSim) Execute(commandLine string) (string, int) {
	tokens, err := shlexSplit(strings.TrimSpace(commandLine))
	if err != nil {
		return "docker: " + err.Error() + "\n", 1
	}
	if len(tokens) == 0 || tokens[0] != "docker" {
		return "docker: invalid command\n", 1
	}
	if len(tokens) < 2 {
		return "docker: \"docker\" requires a command\n", 1
	}
	sub := tokens[1]
	args := tokens[2:]

	if sub == "compose" {
		if len(args) == 0 {
			return "docker compose: \"compose\" requires a command\n", 1
		}
		cc := args[0]
		cargs := args[1:]
		switch cc {
		case "up":
			return d.wrapErr(func() (string, int, error) { return d.cmdComposeUp(cargs) })
		case "down":
			return d.wrapErr(func() (string, int, error) { return d.cmdComposeDown(cargs) })
		case "ps":
			return d.wrap(func() (string, int) { return d.cmdComposePs(cargs) })
		default:
			return fmt.Sprintf("docker compose: '%s' is not a docker compose command.\n", cc), 1
		}
	}

	if (sub == "volume" || sub == "network" || sub == "system" || sub == "image" || sub == "container") && len(args) > 0 {
		subsub := args[0]
		subargs := args[1:]
		switch sub + " " + subsub {
		case "volume ls":
			return d.wrap(func() (string, int) { return d.cmdVolumeLs(subargs) })
		case "volume create":
			return d.wrapErr(func() (string, int, error) { return d.cmdVolumeCreate(subargs) })
		case "volume rm":
			return d.wrapErr(func() (string, int, error) { return d.cmdVolumeRm(subargs) })
		case "network ls":
			return d.wrap(func() (string, int) { return d.cmdNetworkLs(subargs) })
		case "network create":
			return d.wrapErr(func() (string, int, error) { return d.cmdNetworkCreate(subargs) })
		case "system prune":
			return d.wrap(func() (string, int) { return d.cmdSystemPrune(subargs) })
		}
	}

	switch sub {
	case "run":
		return d.wrapErr(func() (string, int, error) { return d.cmdRun(args) })
	case "ps":
		return d.wrap(func() (string, int) { return d.cmdPs(args) })
	case "logs":
		return d.wrapErr(func() (string, int, error) { return d.cmdLogs(args) })
	case "stop":
		return d.wrapErr(func() (string, int, error) { return d.cmdStop(args) })
	case "rm":
		return d.wrapErr(func() (string, int, error) { return d.cmdRm(args) })
	case "images":
		return d.wrap(func() (string, int) { return d.cmdImages(args) })
	case "pull":
		return d.wrap(func() (string, int) { return d.cmdPull(args) })
	case "build":
		return d.wrapErr(func() (string, int, error) { return d.cmdBuild(args) })
	case "port":
		return d.wrapErr(func() (string, int, error) { return d.cmdPort(args) })
	default:
		return fmt.Sprintf("docker: '%s' is not a docker command.\nSee 'docker --help'.\n", sub), 1
	}
}

func (d *DockerSim) wrap(fn func() (string, int)) (string, int) {
	out, code := fn()
	return out, code
}

func (d *DockerSim) wrapErr(fn func() (string, int, error)) (string, int) {
	out, code, err := fn()
	if err != nil {
		if de, ok := err.(*dockerError); ok {
			return "docker: " + de.msg + "\n", 1
		}
		return "docker: " + err.Error() + "\n", 1
	}
	return out, code
}

func (d *DockerSim) cmdRun(args []string) (string, int, error) {
	p := parseRunArgs(args)
	img, err := d.getImage(p.image)
	if err != nil {
		return "", 1, err
	}
	if p.name != "" {
		for _, c := range d.Containers {
			if c.Name == p.name {
				return "", 1, dockerErr(fmt.Sprintf("Conflict. The container name \"%s\" is already in use by container \"%s\". You have to remove (or rename) that container to be able to reuse that name.", p.name, c.ID))
			}
		}
	}
	for _, pb := range p.ports {
		if _, used := d.usedHostPorts[pb.HostPort]; used {
			nm := p.name
			if nm == "" {
				nm = "container"
			}
			return "", 1, dockerErr(fmt.Sprintf("driver failed programming external connectivity on endpoint %s: Bind for 0.0.0.0:%d failed: port is already allocated", nm, pb.HostPort))
		}
	}

	cid := d.containerID()
	c := &Container{
		ID:       cid,
		Name:     p.name,
		Image:    copyImage(img),
		ImageRef: img.FullName(),
		Command:  append([]string(nil), p.command...),
		Status:   "created",
		Ports:    append([]PortBinding(nil), p.ports...),
		Volumes:  append([]VolumeMount(nil), p.volumes...),
		Env:      copyStringMap(p.env),
		Labels:   copyStringMap(p.labels),
	}
	if c.Name == "" {
		c.Name = "ship_" + cid[:8]
	}
	for _, pb := range c.Ports {
		d.usedHostPorts[pb.HostPort] = struct{}{}
	}
	if _, ok := d.Networks["bridge"]; !ok {
		d.Networks["bridge"] = &Network{Name: "bridge", Driver: "bridge", Subnet: "172.17.0.0/16", Gateway: "172.17.0.1"}
	}
	c.Networks = []string{"bridge"}
	d.Networks["bridge"].Containers = append(d.Networks["bridge"].Containers, cid)
	d.Containers[cid] = c

	if p.detach {
		c.Status = "running"
		c.StartedAt = "2026-11-20T10:00:00Z"
		for _, line := range d.generateStartupLogs(c) {
			c.addLog(line)
		}
		return cid + "\n", 0, nil
	}
	out, code, err := d.runForeground(cid)
	return out, code, err
}

func (d *DockerSim) runForeground(cid string) (string, int, error) {
	c := d.Containers[cid]
	c.Status = "running"
	c.StartedAt = "2026-11-20T10:00:00Z"
	logs := d.generateStartupLogs(c)
	for _, line := range logs {
		c.addLog(line)
	}
	out := strings.Join(logs, "\n")
	c.Status = "stopped"
	c.FinishedAt = "2026-11-20T10:00:05Z"
	c.ExitCode = 0
	return out, 0, nil
}

func (d *DockerSim) generateStartupLogs(c *Container) []string {
	name := c.Image.Name
	logs := []string{
		fmt.Sprintf("[%s] Starting module...", name),
		fmt.Sprintf("[%s] Loading configuration...", name),
		fmt.Sprintf("[%s] Initializing systems...", name),
	}
	switch name {
	case "radio":
		logs = append(logs,
			"[radio] Scanning frequencies...",
			"[radio] Found: Jazz, Swing, BBC World Service",
			"[radio] Receiver online at port 8080",
		)
	case "orion":
		logs = append(logs,
			"[orion] Neural core initializing...",
			"[orion] Loading agent manifests...",
			"[orion] Agent 'Orion' ready on port 9000",
		)
	case "lab":
		logs = append(logs,
			"[lab] Knowledge constellation loading...",
			"[lab] Entities: 1247, Connections: 8923",
			"[lab] Visualization ready on port 8888",
		)
	case "scanner":
		logs = append(logs,
			"[scanner] Calibrating sensors...",
			"[scanner] Frequency sweep complete",
			"[scanner] Active on port 7777",
		)
	case "base":
		logs = append(logs,
			"[base] Pilot database connecting...",
			"[base] Migrations up to date",
			"[base] PostgreSQL ready on port 5432",
		)
	}
	logs = append(logs, fmt.Sprintf("[%s] Module ready ✓", name))
	return logs
}

func (d *DockerSim) cmdPs(args []string) (string, int) {
	showAll := false
	for _, a := range args {
		if a == "-a" || a == "--all" {
			showAll = true
			break
		}
	}
	var list []*Container
	for _, c := range d.Containers {
		if showAll || c.Status == "running" {
			list = append(list, c)
		}
	}
	if len(list) == 0 {
		return "CONTAINER ID   IMAGE     COMMAND   CREATED   STATUS    PORTS     NAMES\n", 0
	}
	lines := []string{"CONTAINER ID   IMAGE                COMMAND                  CREATED         STATUS         PORTS                    NAMES"}
	for _, c := range list {
		var ports []string
		for _, pb := range c.Ports {
			ports = append(ports, fmt.Sprintf("0.0.0.0:%d->%d/%s", pb.HostPort, pb.ContainerPort, pb.Protocol))
		}
		portsStr := strings.Join(ports, ", ")
		if portsStr == "" {
			portsStr = "—"
		}
		cmdStr := strings.Join(c.Command, " ")
		if cmdStr == "" && len(c.Image.Layers) > 0 {
			cmdStr = c.Image.Layers[len(c.Image.Layers)-1].Instruction
		}
		if cmdStr == "" {
			cmdStr = "—"
		}
		if len(cmdStr) > 40 {
			cmdStr = cmdStr[:37] + "..."
		}
		status := c.Status
		if c.Status == "stopped" {
			status = fmt.Sprintf("Exited (%d)", c.ExitCode)
		}
		lines = append(lines, fmt.Sprintf("%s   %-20s %-24s 5 min ago      %-14s %-22s %s",
			c.ID, c.Image.FullName(), cmdStr, status, portsStr, c.Name))
	}
	return strings.Join(lines, "\n") + "\n", 0
}

func (d *DockerSim) cmdLogs(args []string) (string, int, error) {
	if len(args) == 0 {
		return "", 1, nil
	}
	c := d.findContainer(args[0])
	if c == nil {
		return "", 1, dockerErr("No such container: "+args[0])
	}
	return strings.Join(c.Logs, "\n") + "\n", 0, nil
}

func (d *DockerSim) cmdStop(args []string) (string, int, error) {
	if len(args) == 0 {
		return "", 1, nil
	}
	for _, id := range args {
		c := d.findContainer(id)
		if c == nil {
			return "", 1, dockerErr("No such container: "+id)
		}
		if c.Status == "running" {
			c.Status = "stopped"
			c.FinishedAt = "2026-11-20T10:05:00Z"
			c.ExitCode = 0
			for _, pb := range c.Ports {
				delete(d.usedHostPorts, pb.HostPort)
			}
		}
	}
	return strings.Join(args, "\n") + "\n", 0, nil
}

func (d *DockerSim) cmdRm(args []string) (string, int, error) {
	force := false
	for _, a := range args {
		if a == "-f" || a == "--force" {
			force = true
			break
		}
	}
	var targets []string
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			targets = append(targets, a)
		}
	}
	if len(targets) == 0 {
		return "", 1, nil
	}
	for _, id := range targets {
		c := d.findContainer(id)
		if c == nil {
			return "", 1, dockerErr("No such container: "+id)
		}
		if c.Status == "running" && !force {
			return "", 1, dockerErr(fmt.Sprintf("You cannot remove a running container %s. Stop the container before removing or use -f", c.ID))
		}
		for _, pb := range c.Ports {
			delete(d.usedHostPorts, pb.HostPort)
		}
		for _, net := range d.Networks {
			net.Containers = removeString(net.Containers, c.ID)
		}
		delete(d.Containers, c.ID)
	}
	return strings.Join(targets, "\n") + "\n", 0, nil
}

func (d *DockerSim) cmdImages(args []string) (string, int) {
	_ = args
	lines := []string{"REPOSITORY          TAG       IMAGE ID       CREATED       SIZE"}
	for _, img := range d.Images {
		lid := "sha256:0"
		if len(img.Layers) > 0 {
			lid = img.Layers[0].ID
			if len(lid) > 14 {
				lid = lid[:14]
			}
		}
		sizeMB := float64(img.Size) / (1024 * 1024)
		lines = append(lines, fmt.Sprintf("%-18s %-9s %-14s 5 min ago      %.1fMB", img.Name, img.Tag, lid, sizeMB))
	}
	return strings.Join(lines, "\n") + "\n", 0
}

func (d *DockerSim) cmdPull(args []string) (string, int) {
	if len(args) == 0 {
		return "", 1
	}
	ref := args[0]
	name, tag := d.parseImageRef(ref)
	key := name + ":" + tag
	if _, ok := d.Images[key]; ok {
		return fmt.Sprintf("Status: Image is up to date for %s\n", ref), 0
	}
	return fmt.Sprintf("Pulling from %s\nDigest: sha256:abcdef123456\nStatus: Downloaded newer image for %s\n", name, ref), 0
}

func (d *DockerSim) cmdBuild(args []string) (string, int, error) {
	var tag string
	for i := 0; i < len(args); i++ {
		if args[i] == "-t" && i+1 < len(args) {
			tag = args[i+1]
			i++
		}
	}
	if tag == "" {
		return "", 1, dockerErr("requires a tag with -t")
	}
	lid := layerID("final")
	lines := []string{
		"Sending build context to Docker daemon  2.56kB",
		"Step 1/4 : FROM ship/base",
		" ---> " + layerID("FROM ship/base"),
		"Step 2/4 : COPY app.py /app",
		" ---> Using cache",
		" ---> " + layerID("COPY app.py /app"),
		"Step 3/4 : EXPOSE 8080",
		" ---> Using cache",
		" ---> " + layerID("EXPOSE 8080"),
		"Step 4/4 : CMD [\"python\", \"app.py\"]",
		" ---> Running in abcdef123456",
		" ---> " + layerID(`CMD ["python", "app.py"]`),
		"Successfully built " + lid[:12],
		"Successfully tagged " + tag,
	}
	return strings.Join(lines, "\n") + "\n", 0, nil
}

func (d *DockerSim) cmdPort(args []string) (string, int, error) {
	if len(args) == 0 {
		return "", 1, nil
	}
	c := d.findContainer(args[0])
	if c == nil {
		return "", 1, dockerErr("No such container: "+args[0])
	}
	if len(c.Ports) == 0 {
		return "", 0, nil
	}
	var lines []string
	for _, pb := range c.Ports {
		lines = append(lines, fmt.Sprintf("%d/%s -> 0.0.0.0:%d", pb.ContainerPort, pb.Protocol, pb.HostPort))
	}
	return strings.Join(lines, "\n") + "\n", 0, nil
}

func (d *DockerSim) cmdVolumeLs(args []string) (string, int) {
	_ = args
	lines := []string{"DRIVER    VOLUME NAME"}
	for _, v := range d.Volumes {
		lines = append(lines, fmt.Sprintf("%-9s %s", v.Driver, v.Name))
	}
	return strings.Join(lines, "\n") + "\n", 0
}

func (d *DockerSim) cmdVolumeCreate(args []string) (string, int, error) {
	var name string
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			name = a
			break
		}
	}
	if name == "" {
		name = "vol_" + randHex(8)
	}
	if _, ok := d.Volumes[name]; ok {
		return "", 1, dockerErr("volume " + name + " already exists")
	}
	d.Volumes[name] = &Volume{Name: name, Driver: "local", Mountpoint: "/var/lib/docker/volumes/" + name + "/_data", Labels: map[string]string{}}
	return name + "\n", 0, nil
}

func (d *DockerSim) cmdVolumeRm(args []string) (string, int, error) {
	for _, name := range args {
		if strings.HasPrefix(name, "-") {
			continue
		}
		if _, ok := d.Volumes[name]; !ok {
			return "", 1, dockerErr("No such volume: " + name)
		}
		delete(d.Volumes, name)
	}
	return strings.Join(args, "\n") + "\n", 0, nil
}

func (d *DockerSim) cmdNetworkLs(args []string) (string, int) {
	_ = args
	lines := []string{"NETWORK ID     NAME      DRIVER    SCOPE"}
	for _, n := range d.Networks {
		id := n.Name
		if len(id) > 12 {
			id = id[:12]
		}
		lines = append(lines, fmt.Sprintf("%-14s %-9s %-9s local", id, n.Name, n.Driver))
	}
	return strings.Join(lines, "\n") + "\n", 0
}

func (d *DockerSim) cmdNetworkCreate(args []string) (string, int, error) {
	var name, driver string
	driver = "bridge"
	for i := 0; i < len(args); i++ {
		if args[i] == "-d" && i+1 < len(args) {
			driver = args[i+1]
			i++
		} else if !strings.HasPrefix(args[i], "-") {
			name = args[i]
		}
	}
	if name == "" {
		return "", 1, dockerErr("network name is required")
	}
	if _, ok := d.Networks[name]; ok {
		return "", 1, dockerErr("network with name " + name + " already exists")
	}
	d.Networks[name] = &Network{Name: name, Driver: driver}
	return name + "\n", 0, nil
}

func (d *DockerSim) cmdComposeUp(args []string) (string, int, error) {
	detached := false
	for _, a := range args {
		if a == "-d" || a == "--detach" {
			detached = true
			break
		}
	}
	_ = detached
	var services []string
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			services = append(services, a)
		}
	}
	if len(services) == 0 {
		services = []string{"orion", "lab", "base"}
	}
	var outputs []string
	for _, svc := range services {
		if _, ok := shipImages[svc]; !ok {
			return "", 1, dockerErr("Service " + svc + " not defined in compose file")
		}
		ref := shipImages[svc]
		name := "compose_" + svc
		var existing *Container
		for _, c := range d.Containers {
			if c.Name == name && c.Status == "running" {
				existing = c
				break
			}
		}
		if existing != nil {
			outputs = append(outputs, "Container "+name+"  Running")
			continue
		}
		_, code, err := d.cmdRun([]string{"--name", name, "-d", ref})
		if err != nil {
			return "", 1, dockerErr(err.Error())
		}
		if code != 0 {
			return "", code, nil
		}
		outputs = append(outputs, "Container "+name+"  Started")
	}
	return strings.Join(outputs, "\n") + "\n", 0, nil
}

func (d *DockerSim) cmdComposeDown(args []string) (string, int, error) {
	volumes := false
	for _, a := range args {
		if a == "-v" || a == "--volumes" {
			volumes = true
			break
		}
	}
	var removed []string
	for cid, c := range d.Containers {
		if !strings.HasPrefix(c.Name, "compose_") {
			continue
		}
		if c.Status == "running" {
			_, _, _ = d.cmdStop([]string{cid})
		}
		_, _, _ = d.cmdRm([]string{cid})
		removed = append(removed, c.Name)
	}
	if volumes {
		for name := range d.Volumes {
			if strings.HasPrefix(name, "compose_") {
				delete(d.Volumes, name)
				removed = append(removed, "volume "+name)
			}
		}
	}
	if len(removed) == 0 {
		return "Nothing to remove\n", 0, nil
	}
	return strings.Join(removed, "\n") + "\n", 0, nil
}

func (d *DockerSim) cmdComposePs(args []string) (string, int) {
	_ = args
	lines := []string{"NAME                IMAGE                COMMAND                  SERVICE             CREATED         STATUS         PORTS"}
	for _, c := range d.Containers {
		if !strings.HasPrefix(c.Name, "compose_") {
			continue
		}
		svc := strings.TrimPrefix(c.Name, "compose_")
		var ports []string
		for _, pb := range c.Ports {
			ports = append(ports, fmt.Sprintf("%d:%d", pb.HostPort, pb.ContainerPort))
		}
		portsStr := strings.Join(ports, ", ")
		if portsStr == "" {
			portsStr = "—"
		}
		cmd := strings.Join(c.Command, " ")
		if len(cmd) > 24 {
			cmd = cmd[:24]
		}
		lines = append(lines, fmt.Sprintf("%-18s %-20s %-24s %-17s 5 min ago      %-14s %s",
			c.Name, c.Image.FullName(), cmd, svc, c.Status, portsStr))
	}
	return strings.Join(lines, "\n") + "\n", 0
}

func (d *DockerSim) cmdSystemPrune(args []string) (string, int) {
	_ = args
	var removedC, removedI, removedV, removedN int
	for cid, c := range d.Containers {
		if c.Status != "running" {
			_, _, _ = d.cmdRm([]string{cid})
			removedC++
		}
	}
	used := make(map[string]struct{})
	for _, c := range d.Containers {
		used[c.Image.FullName()] = struct{}{}
	}
	for key, img := range d.Images {
		if _, ok := used[key]; !ok && !strings.HasPrefix(key, "ship/") {
			delete(d.Images, img.FullName())
			removedI++
		}
	}
	usedVol := make(map[string]struct{})
	for _, c := range d.Containers {
		for _, vm := range c.Volumes {
			if vm.Type == "volume" {
				usedVol[vm.Source] = struct{}{}
			}
		}
	}
	for name := range d.Volumes {
		if _, ok := usedVol[name]; !ok {
			delete(d.Volumes, name)
			removedV++
		}
	}
	for name, net := range d.Networks {
		if name != "bridge" && len(net.Containers) == 0 {
			delete(d.Networks, name)
			removedN++
		}
	}
	return fmt.Sprintf("Deleted Containers: %d\nDeleted Images: %d\nDeleted Volumes: %d\nDeleted Networks: %d\nTotal reclaimed space: 0B\n",
		removedC, removedI, removedV, removedN), 0
}

// ToMap — сериализация как docker_sim.to_dict.
func (d *DockerSim) ToMap() map[string]any {
	images := make(map[string]any, len(d.Images))
	for k, img := range d.Images {
		layers := make([]map[string]any, len(img.Layers))
		for i, l := range img.Layers {
			layers[i] = map[string]any{"id": l.ID, "instruction": l.Instruction, "size": l.Size, "cached": l.Cached}
		}
		images[k] = map[string]any{"name": img.Name, "tag": img.Tag, "size": img.Size, "layers": layers}
	}
	containers := make(map[string]any, len(d.Containers))
	for k, c := range d.Containers {
		ports := make([]map[string]any, len(c.Ports))
		for i, p := range c.Ports {
			ports[i] = map[string]any{"host_port": p.HostPort, "container_port": p.ContainerPort, "protocol": p.Protocol}
		}
		vols := make([]map[string]any, len(c.Volumes))
		for i, vm := range c.Volumes {
			vols[i] = map[string]any{"source": vm.Source, "target": vm.Target, "read_only": vm.ReadOnly, "type": vm.Type}
		}
		if c.ImageRef == "" {
			c.ImageRef = c.Image.FullName()
		}
		env := c.Env
		if env == nil {
			env = map[string]string{}
		}
		labels := c.Labels
		if labels == nil {
			labels = map[string]string{}
		}
		containers[k] = map[string]any{
			"id": c.ID, "name": c.Name, "image": c.ImageRef, "command": c.Command,
			"status": c.Status, "ports": ports, "volumes": vols, "networks": c.Networks,
			"env": env, "labels": labels, "logs": c.Logs, "exit_code": c.ExitCode,
		}
	}
	networks := make(map[string]any, len(d.Networks))
	for k, n := range d.Networks {
		networks[k] = map[string]any{
			"name": n.Name, "driver": n.Driver, "containers": n.Containers,
			"subnet": n.Subnet, "gateway": n.Gateway,
		}
	}
	volumes := make(map[string]any, len(d.Volumes))
	for k, v := range d.Volumes {
		labels := v.Labels
		if labels == nil {
			labels = map[string]string{}
		}
		volumes[k] = map[string]any{
			"name": v.Name, "driver": v.Driver, "mountpoint": v.Mountpoint, "labels": labels,
		}
	}
	ports := make([]int, 0, len(d.usedHostPorts))
	for p := range d.usedHostPorts {
		ports = append(ports, p)
	}
	return map[string]any{
		"images": images, "containers": containers, "networks": networks, "volumes": volumes,
		"used_host_ports": ports, "disk_usage": d.diskUsage,
	}
}

// FromMap — восстановление состояния (не пересоздаёт builtin-образы).
func FromMap(data map[string]any) *DockerSim {
	d := &DockerSim{
		Images:        make(map[string]*Image),
		Containers:    make(map[string]*Container),
		Networks:      make(map[string]*Network),
		Volumes:       make(map[string]*Volume),
		usedHostPorts: make(map[int]struct{}),
		layerCache:    make(map[string]ImageLayer),
	}
	if imgs, ok := data["images"].(map[string]any); ok {
		for k, raw := range imgs {
			m, _ := raw.(map[string]any)
			img := &Image{Name: mapStr(m, "name"), Tag: mapStr(m, "tag"), Size: mapInt(m, "size")}
			if layers, ok := m["layers"].([]any); ok {
				for _, lr := range layers {
					lm, _ := lr.(map[string]any)
					img.Layers = append(img.Layers, ImageLayer{
						ID: mapStr(lm, "id"), Instruction: mapStr(lm, "instruction"),
						Size: mapInt(lm, "size"), Cached: mapBool(lm, "cached"),
					})
				}
			}
			d.Images[k] = img
		}
	}
	if cons, ok := data["containers"].(map[string]any); ok {
		for k, raw := range cons {
			m, _ := raw.(map[string]any)
			ref := mapStr(m, "image")
			img := d.Images[ref]
			if img == nil {
				n, t := d.parseImageRef(ref)
				img = &Image{Name: n, Tag: t}
			} else {
				cp := *img
				img = &cp
			}
			c := &Container{
				ID: mapStr(m, "id"), Name: mapStr(m, "name"), Image: *img, ImageRef: ref,
				Command: mapStrSlice(m, "command"), Status: mapStr(m, "status"),
				Networks: mapStrSlice(m, "networks"), Logs: mapStrSlice(m, "logs"),
				ExitCode: mapInt(m, "exit_code"),
				Env:      mapStringMap(m, "env"), Labels: mapStringMap(m, "labels"),
			}
			if ports, ok := m["ports"].([]any); ok {
				for _, pr := range ports {
					pm, _ := pr.(map[string]any)
					c.Ports = append(c.Ports, PortBinding{
						HostPort: mapInt(pm, "host_port"), ContainerPort: mapInt(pm, "container_port"),
						Protocol: mapStr(pm, "protocol"),
					})
				}
			}
			if vols, ok := m["volumes"].([]any); ok {
				for _, vr := range vols {
					vm, _ := vr.(map[string]any)
					c.Volumes = append(c.Volumes, VolumeMount{
						Source: mapStr(vm, "source"), Target: mapStr(vm, "target"),
						ReadOnly: mapBool(vm, "read_only"), Type: mapStr(vm, "type"),
					})
				}
			}
			d.Containers[k] = c
		}
	}
	if nets, ok := data["networks"].(map[string]any); ok {
		for k, raw := range nets {
			m, _ := raw.(map[string]any)
			d.Networks[k] = &Network{
				Name: mapStr(m, "name"), Driver: mapStr(m, "driver"),
				Containers: mapStrSlice(m, "containers"),
				Subnet: mapStr(m, "subnet"), Gateway: mapStr(m, "gateway"),
			}
		}
	}
	if vols, ok := data["volumes"].(map[string]any); ok {
		for k, raw := range vols {
			m, _ := raw.(map[string]any)
			d.Volumes[k] = &Volume{
				Name: mapStr(m, "name"), Driver: mapStr(m, "driver"),
				Mountpoint: mapStr(m, "mountpoint"), Labels: mapStringMap(m, "labels"),
			}
		}
	}
	if ports, ok := data["used_host_ports"].([]any); ok {
		for _, p := range ports {
			d.usedHostPorts[int(mapFloat(p))] = struct{}{}
		}
	}
	d.diskUsage = mapInt(data, "disk_usage")
	return d
}

// Round-trip через JSON как в engine _dump_sim / _load_sim.
func (d *DockerSim) MarshalJSON() ([]byte, error) {
	return json.Marshal(d.ToMap())
}

func (d *DockerSim) UnmarshalJSON(b []byte) error {
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	*d = *FromMap(m)
	return nil
}

// --- run parser ---

type runParsed struct {
	detach  bool
	name    string
	ports   []PortBinding
	volumes []VolumeMount
	env     map[string]string
	labels  map[string]string
	command []string
	image   string
}

func parseRunArgs(args []string) runParsed {
	var p runParsed
	p.env = make(map[string]string)
	p.labels = make(map[string]string)
	i := 0
	for i < len(args) {
		arg := args[i]
		switch arg {
		case "-d", "--detach":
			p.detach = true
			i++
		case "--name", "-n":
			i++
			if i < len(args) {
				p.name = args[i]
			}
			i++
		case "-p", "--publish":
			i++
			if i < len(args) {
				pb, err := parsePortSpec(args[i])
				if err == nil {
					p.ports = append(p.ports, pb)
				}
			}
			i++
		case "-v", "--volume":
			i++
			if i < len(args) {
				p.volumes = append(p.volumes, parseVolumeSpec(args[i]))
			}
			i++
		case "-e", "--env":
			i++
			if i < len(args) {
				k, v, _ := strings.Cut(args[i], "=")
				p.env[k] = v
			}
			i++
		case "--label":
			i++
			if i < len(args) {
				k, v, _ := strings.Cut(args[i], "=")
				p.labels[k] = v
			}
			i++
		default:
			if strings.HasPrefix(arg, "-") {
				i++
				continue
			}
			p.image = arg
			i++
			p.command = append([]string(nil), args[i:]...)
			return p
		}
	}
	return p
}

func parsePortSpec(spec string) (PortBinding, error) {
	parts := strings.Split(spec, ":")
	var hostPort int
	var containerPart string
	switch len(parts) {
	case 2:
		hostPort, _ = strconv.Atoi(parts[0])
		containerPart = parts[1]
	case 3:
		hostPort, _ = strconv.Atoi(parts[1])
		containerPart = parts[2]
	default:
		return PortBinding{}, fmt.Errorf("Invalid port spec: %s", spec)
	}
	proto := "tcp"
	cp := containerPart
	if idx := strings.Index(containerPart, "/"); idx >= 0 {
		cp = containerPart[:idx]
		proto = containerPart[idx+1:]
	}
	cport, _ := strconv.Atoi(cp)
	return PortBinding{HostPort: hostPort, ContainerPort: cport, Protocol: proto}, nil
}

func parseVolumeSpec(spec string) VolumeMount {
	parts := strings.Split(spec, ":")
	if len(parts) == 1 {
		return VolumeMount{Source: "vol_" + randHex(8), Target: parts[0], Type: "volume"}
	}
	if len(parts) == 2 {
		source, target := parts[0], parts[1]
		if bindSource(source) {
			return VolumeMount{Source: source, Target: target, Type: "bind"}
		}
		return VolumeMount{Source: source, Target: target, Type: "volume"}
	}
	source, target, mode := parts[0], parts[1], parts[2]
	ro := strings.Contains(mode, "ro")
	if bindSource(source) {
		return VolumeMount{Source: source, Target: target, ReadOnly: ro, Type: "bind"}
	}
	return VolumeMount{Source: source, Target: target, ReadOnly: ro, Type: "volume"}
}

func bindSource(s string) bool {
	return strings.HasPrefix(s, "/") || strings.HasPrefix(s, ".") || strings.HasPrefix(s, "~")
}

// shlexSplit — упрощённый аналог shlex.split для docker-команд.
func shlexSplit(s string) ([]string, error) {
	var tokens []string
	var cur strings.Builder
	inQuote := rune(0)
	esc := false
	for _, r := range s {
		if esc {
			cur.WriteRune(r)
			esc = false
			continue
		}
		if r == '\\' && inQuote != 0 {
			esc = true
			continue
		}
		if inQuote != 0 {
			if r == inQuote {
				inQuote = 0
				continue
			}
			cur.WriteRune(r)
			continue
		}
		if r == '\'' || r == '"' {
			inQuote = r
			continue
		}
		if unicode.IsSpace(r) {
			if cur.Len() > 0 {
				tokens = append(tokens, cur.String())
				cur.Reset()
			}
			continue
		}
		cur.WriteRune(r)
	}
	if inQuote != 0 {
		return nil, fmt.Errorf("no closing quotation")
	}
	if cur.Len() > 0 {
		tokens = append(tokens, cur.String())
	}
	return tokens, nil
}

func copyStringMap(m map[string]string) map[string]string {
	if m == nil {
		return map[string]string{}
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func removeString(slice []string, s string) []string {
	var out []string
	for _, x := range slice {
		if x != s {
			out = append(out, x)
		}
	}
	return out
}

func mapStr(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	v, _ := m[key].(string)
	return v
}

func mapInt(m map[string]any, key string) int {
	if m == nil {
		return 0
	}
	switch v := m[key].(type) {
	case int:
		return v
	case float64:
		return int(v)
	case json.Number:
		i, _ := v.Int64()
		return int(i)
	default:
		return 0
	}
}

func mapFloat(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case int:
		return float64(n)
	case json.Number:
		f, _ := n.Float64()
		return f
	default:
		return 0
	}
}

func mapBool(m map[string]any, key string) bool {
	if m == nil {
		return false
	}
	v, _ := m[key].(bool)
	return v
}

func mapStrSlice(m map[string]any, key string) []string {
	raw, ok := m[key].([]any)
	if !ok {
		if ss, ok := m[key].([]string); ok {
			return ss
		}
		return nil
	}
	out := make([]string, len(raw))
	for i, v := range raw {
		out[i], _ = v.(string)
	}
	return out
}

func mapStringMap(m map[string]any, key string) map[string]string {
	raw, ok := m[key].(map[string]any)
	if !ok {
		return map[string]string{}
	}
	out := make(map[string]string, len(raw))
	for k, v := range raw {
		out[k], _ = v.(string)
	}
	return out
}