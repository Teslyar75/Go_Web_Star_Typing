package term

// Ошибки симулятора (сообщения как у Docker CLI).
type dockerError struct {
	msg string
}

func (e *dockerError) Error() string { return e.msg }

func dockerErr(msg string) error { return &dockerError{msg: msg} }

type ImageLayer struct {
	ID          string `json:"id"`
	Instruction string `json:"instruction"`
	Size        int    `json:"size"`
	Cached      bool   `json:"cached"`
}

// Image: Name — repository (например ship/radio), Tag отдельно.
type Image struct {
	Name   string       `json:"name"`
	Tag    string       `json:"tag"`
	Layers []ImageLayer `json:"layers"`
	Size   int          `json:"size"`
}

func (img Image) FullName() string {
	if img.Tag == "" {
		return img.Name + ":latest"
	}
	return img.Name + ":" + img.Tag
}

type PortBinding struct {
	HostPort      int    `json:"host_port"`
	ContainerPort int    `json:"container_port"`
	Protocol      string `json:"protocol"`
}

type VolumeMount struct {
	Source   string `json:"source"`
	Target   string `json:"target"`
	ReadOnly bool   `json:"read_only"`
	Type     string `json:"type"`
}

type Container struct {
	ID         string            `json:"id"`
	Name       string            `json:"name"`
	Image      Image             `json:"-"`
	ImageRef   string            `json:"image"`
	Command    []string          `json:"command"`
	Status     string            `json:"status"`
	Ports      []PortBinding     `json:"ports"`
	Volumes    []VolumeMount     `json:"volumes"`
	Networks   []string          `json:"networks"`
	Env        map[string]string `json:"env"`
	Labels     map[string]string `json:"labels"`
	Logs       []string          `json:"logs"`
	ExitCode   int               `json:"exit_code"`
	CreatedAt  string            `json:"created_at,omitempty"`
	StartedAt  string            `json:"started_at,omitempty"`
	FinishedAt string            `json:"finished_at,omitempty"`
}

func (c *Container) addLog(line string) {
	c.Logs = append(c.Logs, line)
}

type Network struct {
	Name       string   `json:"name"`
	Driver     string   `json:"driver"`
	Containers []string `json:"containers"`
	Subnet     string   `json:"subnet"`
	Gateway    string   `json:"gateway"`
}

type Volume struct {
	Name       string            `json:"name"`
	Driver     string            `json:"driver"`
	Mountpoint string            `json:"mountpoint"`
	Labels     map[string]string `json:"labels"`
}
