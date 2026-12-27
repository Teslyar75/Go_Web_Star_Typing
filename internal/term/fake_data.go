package term

// DirEntry is one row for simulated ls -la output.
type DirEntry struct {
	Mode  string
	Owner string
	Size  int
	Name  string
}

// FileContents holds mission-readable file bodies (mutated by touch/mkdir/rm in the simulator).
var FileContents = map[string][]string{
	"/var/log/syslog": {
		"[2026-11-21 10:00:00] Module boot ok",
		"[2026-11-21 10:00:02] orion.service: started",
		"[2026-11-21 10:00:12] ERROR radio: handshake timeout",
		"[2026-11-21 10:00:15] lab: constellation loaded (1247 entities)",
		"[2026-11-21 10:00:20] WARNING disk: /var/lib/docker 78% used",
		"[2026-11-21 10:01:00] backup: snapshot ship-2026-11-21 taken",
	},
	"/var/log/auth.log": {
		"Nov 21 10:00:01 ship sshd[812]: Accepted publickey for orion from 10.0.0.5",
		"Nov 21 10:02:11 ship sudo[913]: orion : TTY=pts/0 ; PWD=/home/orion ; COMMAND=/bin/systemctl restart orion",
		"Nov 21 10:05:44 ship sshd[1201]: Failed password for invalid user admin from 10.0.0.9",
	},
	"/var/log/app.log": {
		"2026-11-21T10:00:00 INFO  app started",
		"2026-11-21T10:00:04 INFO  connected to db: base:5432",
		"2026-11-21T10:00:09 ERROR request /health timeout",
		"2026-11-21T10:00:10 INFO  listening on 0.0.0.0:8080",
	},
	"/etc/os-release": {
		`PRETTY_NAME="StaminaOS 3.9 (orbital)"`,
		`NAME="StaminaOS"`,
		"VERSION_ID=3.9",
		`HOME_URL="https://stamina.local"`,
	},
	"/etc/hostname": {"ship"},
	"/home/orion/.bashrc": {
		"# ~/.bashrc — настройки оболочки",
		"export EDITOR=vim",
		"alias ll='ls -la'",
	},
}

// DirContents lists directory children for ls (mutated by mkdir/rm in the simulator).
var DirContents = map[string][]DirEntry{
	"/var/log": {
		{"-rw-r-----", "root:adm", 18432, "syslog"},
		{"-rw-r-----", "root:adm", 2048, "auth.log"},
		{"-rw-r--r--", "orion:ship", 8192, "app.log"},
		{"-rw-r--r--", "root:root", 0, "bootstrap.log"},
	},
	"/home/orion": {
		{"drwxr-xr-x", "orion:ship", 4096, "ship"},
		{"-rw-r--r--", "orion:ship", 256, ".bashrc"},
		{"-rw-r--r--", "orion:ship", 512, "notes.md"},
	},
	"/tmp": {
		{"-rw-r--r--", "orion:ship", 4096, "logs.tar.gz"},
	},
	"/etc": {
		{"-rw-r--r--", "root:root", 512, "os-release"},
		{"-rw-r--r--", "root:root", 12, "hostname"},
		{"drwxr-xr-x", "root:root", 4096, "systemd"},
	},
}
