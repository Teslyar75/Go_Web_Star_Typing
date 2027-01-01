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
	DistDir    string // DIST_DIR: готовый интерфейс отдельно от кода сайта; пусто — WEB_DIR/frontend/dist
	StaminaDir string // чистый клон My_Stamina: словари и движок языков
	Python     string
	DataDir    string
	Domain     string   // задан — HTTPS и режим интернета; пусто — локальный режим
	Email      string   // для Let's Encrypt
	Listen     []string // адреса локального режима: сайт отвечает на каждом
	Apps       []App    // мобильные приложения, собранные для браузера
	Database   string   // файл базы
	Workers    int
	QuotaMB    int64 // место на одного пилота
	BodyMB     int64 // предел одного запроса
	BackupDir  string
	BackupHour int
	BackupKeep int
	BackupCmd  string // запускается после копии, путь к файлу — последним аргументом
	NoLimits   bool   // только для нагрузочного теста; с DOMAIN не включается
	PureGo     bool   // без Python: Stage 1 на чистом Go, остальное — 501
	DesktopDir string // DESKTOP_DATA_DIR: профили My_Stamina для login-desktop
	MobileDir  string // MOBILE_MODULE_DIR: веб-сборка MyLingoStar для /mobile-module/
	Secret     []byte
	Extra      map[string]string // остальное уходит в Python как есть: SMTP_HOST, GOOGLE_CLIENT_ID…
}

// App — готовая сборка приложения на своём адресе; /api там тот же, что у сайта.
type App struct{ Addr, Dir string }

// Для Python эти значения задаёт сам сервер: из файла их не берём.
var own = map[string]bool{"DATABASE_URL": true, "PUBLIC_DOMAIN": true, "PUBLIC_SERVER": true,
	"STAMINA_REPO_ROOT": true, "CI": true, "ALLOW_DEV_SECRET": true}

// Dist — собранный интерфейс: своя папка DIST_DIR, иначе сборка внутри WEB_DIR.
func (c *Config) Dist() string {
	if c.DistDir != "" {
		return c.DistDir
	}
	return filepath.Join(c.WebDir, "frontend", "dist")
}
func (c *Config) Backend() string { return filepath.Join(c.WebDir, "backend") }
func (c *Config) Public() bool    { return c.Domain != "" }

func split(s, sep string) (out []string) {
	for x := range strings.SplitSeq(s, sep) {
		if x = strings.TrimSpace(x); x != "" {
			out = append(out, x)
		}
	}
	return out
}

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
	pure := get("PURE_GO", "") == "1"
	workerDef, workerLow := min(4, max(2, runtime.NumCPU())), 1
	if pure {
		workerDef, workerLow = 0, 0
	}
	c := &Config{
		WebDir: dir("WEB_DIR", "web"), StaminaDir: dir("STAMINA_DIR", "stamina"), DataDir: dir("DATA_DIR", "data"),
		Domain: strings.ToLower(get("DOMAIN", "")), Email: get("ACME_EMAIL", ""), Listen: split(get("LISTEN", "127.0.0.1:8090"), ","),
		Workers: num("WORKERS", workerDef, workerLow, 32),
		QuotaMB: int64(num("QUOTA_MB", 200, 1, 100_000)), BodyMB: int64(num("BODY_MB", 25, 1, 1000)),
		BackupHour: num("BACKUP_HOUR", 4, 0, 23), BackupKeep: num("BACKUP_KEEP", 14, 1, 1000),
		BackupCmd: get("BACKUP_COMMAND", ""), PureGo: pure,
	}
	if strings.ContainsAny(c.Domain, "/: ") {
		bad = errors.Join(bad, errors.New("DOMAIN: только имя, без https:// и порта, например star.example.com"))
	}
	c.NoLimits = get("NO_LIMITS", "") == "1" && !c.Public()
	if c.Workers == 0 {
		c.PureGo = true
	}
	c.BackupDir = dir("BACKUP_DIR", filepath.Join(c.DataDir, "backups"))
	py := filepath.Join(c.Backend(), ".venv", "bin", "python")
	if runtime.GOOS == "windows" {
		py = filepath.Join(c.Backend(), ".venv", "Scripts", "python.exe")
	}
	c.Python = dir("PYTHON", py)
	c.Database = dir("DATABASE", filepath.Join(c.DataDir, "star_typing.db"))
	if d := get("DIST_DIR", ""); d != "" {
		if !filepath.IsAbs(d) {
			d = filepath.Join(base, d)
		}
		c.DistDir = filepath.Clean(d)
	}
	if d := get("DESKTOP_DATA_DIR", ""); d != "" {
		if !filepath.IsAbs(d) {
			d = filepath.Join(base, d)
		}
		c.DesktopDir = filepath.Clean(d)
	}
	if d := get("MOBILE_MODULE_DIR", ""); d != "" {
		if !filepath.IsAbs(d) {
			d = filepath.Join(base, d)
		}
		c.MobileDir = filepath.Clean(d)
	}
	for _, x := range split(get("APPS", ""), ";") {
		addr, path, ok := strings.Cut(x, "=")
		if !ok {
			bad = errors.Join(bad, errors.New("APPS: нужно адрес=папка;адрес=папка"))
			continue
		}
		path = strings.TrimSpace(path)
		if !filepath.IsAbs(path) {
			path = filepath.Join(base, path)
		}
		c.Apps = append(c.Apps, App{strings.TrimSpace(addr), path})
	}
	key, keyFile := get("SECRET_KEY", ""), dir("SECRET_KEY_FILE", filepath.Join(c.DataDir, "jwt_secret"))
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
	c.Secret, err = secret(key, keyFile)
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
	need := []struct{ path, what string }{
		{filepath.Join(c.Dist(), "index.html"), "сайт не собран: выполните npm ci и npm run build в папке frontend"},
	}
	if !c.PureGo {
		need = append(need,
			struct{ path, what string }{filepath.Join(c.Backend(), "app", "main.py"), "WEB_DIR: нет кода сайта"},
			struct{ path, what string }{filepath.Join(c.StaminaDir, "stamina", "languages", "core"), "STAMINA_DIR: нет движка языков"},
			struct{ path, what string }{c.Python, "PYTHON: нет Python с зависимостями сайта"},
		)
	}
	for _, a := range c.Apps {
		need = append(need, struct{ path, what string }{filepath.Join(a.Dir, "index.html"), "APPS: нет сборки приложения"})
	}
	for _, x := range need {
		if _, err := os.Stat(x.path); err != nil {
			bad = errors.Join(bad, fmt.Errorf("%s (%s)", x.what, x.path))
		}
	}
	return bad
}

// CheckDesktop — для офлайн-режима: база и ключ есть; фронт желателен, но не обязателен,
// если раздаём встроенную заглушку.
func (c *Config) CheckDesktop() error {
	if err := os.MkdirAll(c.DataDir, 0o700); err != nil {
		return err
	}
	return nil
}
