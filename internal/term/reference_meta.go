package term

type RefMeta struct {
	PanelTitle string
	SimHint    string
	RealHint   string
}

var RefByKind = map[string]RefMeta{
	"linux": {
		PanelTitle: "УЧЕБНИК LINUX · КОМАНДЫ",
		SimHint:    "✓ выполняется в тренажёре",
		RealHint:   "· только в настоящем Linux",
	},
	"docker": {
		PanelTitle: "УЧЕБНИК DOCKER · КОМАНДЫ",
		SimHint:    "✓ выполняется в тренажёре",
		RealHint:   "· только в настоящем Docker",
	},
	"powershell": {
		PanelTitle: "УЧЕБНИК POWERSHELL · КОМАНДЫ",
		SimHint:    "✓ выполняется в тренажёре",
		RealHint:   "· только в настоящем PowerShell",
	},
}

var TitleByKind = map[string]string{
	"linux":      "Linux Terminal",
	"docker":     "Docker CLI",
	"powershell": "PowerShell",
}

var ValidKinds = map[string]bool{"linux": true, "docker": true, "powershell": true}
