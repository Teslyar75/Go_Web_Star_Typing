// Package startyping is the public facade of the pure-Go Star Typing core.
//
// Product repositories import this package as a normal Go module dependency:
//
//	github.com/Teslyar75/Go_Web_Star_Typing/pkg/startyping
//
// Internal packages stay behind Go's internal/ rule; this facade opens the same
// SQLite file star_typing.db, runs additive migrations, and serves the Stage 1–9
// HTTP API plus static UI and /mobile-module/.
package startyping

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	defaultListen  = "127.0.0.1:8090"
	defaultQuotaMB = 200
	defaultBodyMB  = 25
)

// Options configures a pure-Go Star Typing application.
// Empty fields are filled from the same environment variables as internal/config.
type Options struct {
	Database    string // DATABASE; default DATA_DIR/star_typing.db
	DataDir     string // DATA_DIR; default "data"
	WebDir      string // WEB_DIR; used to locate frontend/dist and mobile-module
	DistDir     string // explicit frontend/dist; empty — WebDir/frontend/dist
	MobileDir   string // MOBILE_MODULE_DIR
	DesktopDir  string // DESKTOP_DATA_DIR
	TTSCacheDir string // TTS_CACHE_DIR; default DATA_DIR/tts
	Listen      string // LISTEN; default 127.0.0.1:8090 (first address if comma-separated)
	Secret      []byte // JWT secret; empty — SECRET_KEY / SECRET_KEY_FILE / DATA_DIR/jwt_secret
	SecretKey   string // SECRET_KEY as text; ignored when Secret is set
	DevPilots   string // DEV_PILOTS
	QuotaMB     int64  // QUOTA_MB; default 200
	BodyMB      int64  // BODY_MB; default 25
	NoLimits    bool   // NO_LIMITS=1
	PureGo      bool   // always treated as true by this facade
}

// DefaultOptions returns Options filled from the process environment.
func DefaultOptions() Options {
	return Options{}.withDefaults()
}

func (o Options) withDefaults() Options {
	o.PureGo = true
	if o.DataDir == "" {
		o.DataDir = envOr("DATA_DIR", "data")
	}
	o.DataDir = filepath.Clean(o.DataDir)
	if o.Database == "" {
		o.Database = envOr("DATABASE", filepath.Join(o.DataDir, "star_typing.db"))
	}
	o.Database = filepath.Clean(o.Database)
	if o.WebDir == "" {
		o.WebDir = envOr("WEB_DIR", "web")
	}
	if o.DistDir == "" {
		if d := envOr("DIST_DIR", ""); d != "" {
			o.DistDir = d
		} else {
			o.DistDir = filepath.Join(o.WebDir, "frontend", "dist")
		}
	}
	if o.MobileDir == "" {
		o.MobileDir = os.Getenv("MOBILE_MODULE_DIR")
	}
	if o.DesktopDir == "" {
		o.DesktopDir = os.Getenv("DESKTOP_DATA_DIR")
	}
	if o.TTSCacheDir == "" {
		o.TTSCacheDir = envOr("TTS_CACHE_DIR", filepath.Join(o.DataDir, "tts"))
	}
	if o.Listen == "" {
		o.Listen = firstListen(envOr("LISTEN", defaultListen))
	} else {
		o.Listen = firstListen(o.Listen)
	}
	if o.DevPilots == "" {
		o.DevPilots = os.Getenv("DEV_PILOTS")
	}
	if o.QuotaMB <= 0 {
		o.QuotaMB = int64(envInt("QUOTA_MB", defaultQuotaMB))
	}
	if o.BodyMB <= 0 {
		o.BodyMB = int64(envInt("BODY_MB", defaultBodyMB))
	}
	if !o.NoLimits && os.Getenv("NO_LIMITS") == "1" {
		o.NoLimits = true
	}
	if len(o.Secret) == 0 && o.SecretKey == "" {
		o.SecretKey = os.Getenv("SECRET_KEY")
	}
	return o
}

func firstListen(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, ','); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	if s == "" {
		return defaultListen
	}
	return s
}

func envOr(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func envInt(key string, def int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		return def
	}
	return n
}

func (o Options) applyProcessEnv() {
	if o.DataDir != "" {
		_ = os.Setenv("DATA_DIR", o.DataDir)
	}
	if o.TTSCacheDir != "" {
		_ = os.Setenv("TTS_CACHE_DIR", o.TTSCacheDir)
	}
	if o.DevPilots != "" {
		_ = os.Setenv("DEV_PILOTS", o.DevPilots)
	}
}

func resolveSecret(o Options) ([]byte, error) {
	if len(o.Secret) > 0 {
		if len(o.Secret) < 32 {
			return nil, errors.New("SECRET_KEY: нужно не меньше 32 знаков")
		}
		return o.Secret, nil
	}
	key := strings.TrimSpace(o.SecretKey)
	path := envOr("SECRET_KEY_FILE", filepath.Join(o.DataDir, "jwt_secret"))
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
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				return nil, err
			}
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
