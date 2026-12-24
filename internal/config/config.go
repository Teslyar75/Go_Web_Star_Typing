// Package config читает startyping.env: KEY=VALUE по строке. Переменные окружения важнее файла.
package config

import (
	"bufio"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

type Config struct {
	WebDir     string // чистый клон Wed_Star_Typing_Version
	StaminaDir string // чистый клон My_Stamina: словари и движок языков
	Python     string
	DataDir    string
	Domain     string // задан — HTTPS и режим интернета; пусто — локальный режим
	Email      string // для Let's Encrypt
	Listen     string // адрес локального режима
	Workers    int
	QuotaMB    int64 // место на одного пилота
	BodyMB     int64 // предел одного запроса
	BackupDir  string
	BackupHour int
	BackupKeep int
	BackupCmd  string // запускается после копии, путь к файлу — последним аргументом
	NoLimits   bool   // только для нагрузочного теста; с DOMAIN не включается
	Secret     []byte
	Extra      map[string]string // остальное уходит в Python как есть: SMTP_HOST, GOOGLE_CLIENT_ID…
}

// Для Python эти значения задаёт сам сервер: из файла их не берём.
var own = map[string]bool{"DATABASE_URL": true, "SECRET_KEY_FILE": true, "PUBLIC_DOMAIN": true, "PUBLIC_SERVER": true,
	"STAMINA_REPO_ROOT": true, "CI": true, "ALLOW_DEV_SECRET": true}

func (c *Config) Database() string { return filepath.Join(c.DataDir, "star_typing.db") }
func (c *Config) Dist() string     { return filepath.Join(c.WebDir, "frontend", "dist") }
func (c *Config) Backend() string  { return filepath.Join(c.WebDir, "backend") }
func (c *Config) Public() bool     { return c.Domain != "" }

func readFile(path string) (map[string]string, error) {
	out := map[string]string{}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(strings.TrimPrefix(sc.Text(), "\ufeff"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			return nil, fmt.Errorf("%s, строка %d: нужно ИМЯ=значение", path, n)
		}
		out[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"`)
	}
	return out, sc.Err()
}

// Load собирает настройки. Относительные пути считаются от папки файла настроек.
func Load(path string) (*Config, error) {
	vals, err := readFile(path)
	if err != nil {
		return nil, err
	}
	base, err := filepath.Abs(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	get := func(key, def string) string {
		v, ok := vals[key]
		delete(vals, key)
		if e := os.Getenv(key); e != "" {
			return e
		}
		if ok && v != "" {
			return v
		}
		return def
	}
	dir := func(key, def string) string {
		p := get(key, def)
		if !filepath.IsAbs(p) {
			p = filepath.Join(base, p)
		}
		return filepath.Clean(p)
	}
	var bad error
	num := func(key string, def, low, high int) int {
		n, err := strconv.Atoi(get(key, strconv.Itoa(def)))
		if err != nil || n < low || n > high {
			bad = errors.Join(bad, fmt.Errorf("%s: нужно число от %d до %d", key, low, high))
		}
		return n
	}
	c := &Config{
		WebDir: dir("WEB_DIR", "web"), StaminaDir: dir("STAMINA_DIR", "stamina"), DataDir: dir("DATA_DIR", "data"),
		Domain: strings.ToLower(get("DOMAIN", "")), Email: get("ACME_EMAIL", ""), Listen: get("LISTEN", "127.0.0.1:8090"),
		Workers: num("WORKERS", min(4, max(2, runtime.NumCPU())), 1, 32),
		QuotaMB: int64(num("QUOTA_MB", 200, 1, 100_000)), BodyMB: int64(num("BODY_MB", 25, 1, 1000)),
		BackupHour: num("BACKUP_HOUR", 4, 0, 23), BackupKeep: num("BACKUP_KEEP", 14, 1, 1000),
		BackupCmd: get("BACKUP_COMMAND", ""),
	}
	if strings.ContainsAny(c.Domain, "/: ") {
		bad = errors.Join(bad, errors.New("DOMAIN: только имя, без https:// и порта, например star.example.com"))
	}
	c.NoLimits = get("NO_LIMITS", "") == "1" && !c.Public()
	c.BackupDir = dir("BACKUP_DIR", filepath.Join(c.DataDir, "backups"))
	py := filepath.Join(c.Backend(), ".venv", "bin", "python")
	if runtime.GOOS == "windows" {
		py = filepath.Join(c.Backend(), ".venv", "Scripts", "python.exe")
	}
	c.Python = dir("PYTHON", py)
	key := get("SECRET_KEY", "")
	for k := range own {
		delete(vals, k)
	}
	c.Extra = vals
	if bad != nil {
		return nil, bad
	}
	if err := os.MkdirAll(c.DataDir, 0o700); err != nil {
		return nil, err
	}
	c.Secret, err = secret(key, filepath.Join(c.DataDir, "jwt_secret"))
	return c, err
}

// secret — ключ подписи входов. Один на все процессы, поэтому создаётся здесь, до их запуска.
func secret(key, path string) ([]byte, error) {
	if key == "" {
		b, err := os.ReadFile(path)
		if err == nil {
			key = strings.TrimSpace(string(b))
		} else if errors.Is(err, os.ErrNotExist) {
			raw := make([]byte, 48)
			if _, err := rand.Read(raw); err != nil {
				return nil, err
			}
			key = base64.RawURLEncoding.EncodeToString(raw)
			if err := os.WriteFile(path, []byte(key), 0o600); err != nil {
				return nil, err
			}
		} else {
			return nil, err
		}
	}
	if len(key) < 32 {
		return nil, errors.New("SECRET_KEY: нужно не меньше 32 знаков")
	}
	return []byte(key), nil
}

// Check говорит понятными словами, чего не хватает для запуска.
func (c *Config) Check() error {
	var bad error
	for _, x := range []struct{ path, what string }{
		{filepath.Join(c.Backend(), "app", "main.py"), "WEB_DIR: нет кода сайта"},
		{filepath.Join(c.StaminaDir, "stamina", "languages", "core"), "STAMINA_DIR: нет движка языков"},
		{c.Python, "PYTHON: нет Python с зависимостями сайта"},
		{filepath.Join(c.Dist(), "index.html"), "сайт не собран: выполните npm ci и npm run build в папке frontend"},
	} {
		if _, err := os.Stat(x.path); err != nil {
			bad = errors.Join(bad, fmt.Errorf("%s (%s)", x.what, x.path))
		}
	}
	return bad
}
