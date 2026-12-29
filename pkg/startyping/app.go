package startyping

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/api"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/gate"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/mylingo"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/quota"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/site"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/store"
)

// App is an opened pure-Go Star Typing core: SQLite, API, static UI and MyLingoStar.
type App struct {
	opts    Options
	db      *store.DB
	handler http.Handler
	secret  []byte

	closeOnce sync.Once
	closeErr  error
}

// Open opens star_typing.db, applies additive migrations and builds the HTTP handler.
func Open(opts Options) (*App, error) {
	opts = opts.withDefaults()
	if err := os.MkdirAll(opts.DataDir, 0o700); err != nil {
		return nil, err
	}
	if dir := filepath.Dir(opts.Database); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
	}
	if opts.TTSCacheDir != "" {
		if err := os.MkdirAll(opts.TTSCacheDir, 0o700); err != nil {
			return nil, err
		}
	}
	opts.applyProcessEnv()

	secret, err := resolveSecret(opts)
	if err != nil {
		return nil, err
	}
	core, err := store.Open(opts.Database)
	if err != nil {
		return nil, err
	}

	native := api.New(core, secret, false)
	native.Desktop = opts.DesktopDir
	if opts.DevPilots != "" {
		native.DevPilots = opts.DevPilots
	}

	module := mylingo.Handler(mylingo.Locate(opts.MobileDir, opts.WebDir))

	meter := quota.New(core.SQL, opts.QuotaMB<<20)
	g := gate.New(&gate.Gate{
		Quota:      meter,
		Secret:     secret,
		Public:     false,
		MaxBody:    opts.BodyMB << 20,
		NoLimits:   opts.NoLimits,
		Native:     native,
		NoPython:   true,
		Module:     module,
		Models:     modelsDir(opts),
		Problems:   dbProblems(core),
		AppOrigins: gate.Origins(""),
	}, site.Files(opts.DistDir))

	return &App{opts: opts, db: core, handler: g, secret: secret}, nil
}

// modelsDir — где лежит vosk-model-small-en-us.tar.gz: MODELS_DIR или папка models рядом с данными.
func modelsDir(opts Options) string {
	if d := os.Getenv("MODELS_DIR"); d != "" {
		return d
	}
	if opts.DataDir == "" {
		return ""
	}
	return filepath.Join(opts.DataDir, "models")
}

func dbProblems(core *store.DB) func() []string {
	return func() (bad []string) {
		c, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		var one int
		if err := core.SQL.QueryRowContext(c, "SELECT 1 FROM pilots LIMIT 1").Scan(&one); err != nil && !errors.Is(err, sql.ErrNoRows) {
			bad = append(bad, "база не отвечает")
		}
		return bad
	}
}

// Handler returns the HTTP handler for API, static UI and /mobile-module/.
func (a *App) Handler() http.Handler {
	if a == nil {
		return http.NotFoundHandler()
	}
	return a.handler
}

// Options returns the resolved options used to open the app.
func (a *App) Options() Options {
	if a == nil {
		return Options{}
	}
	return a.opts
}

// Database is the SQLite file path.
func (a *App) Database() string {
	if a == nil {
		return ""
	}
	return a.opts.Database
}

// Close releases the SQLite connection. It is safe to call more than once.
func (a *App) Close() error {
	if a == nil {
		return nil
	}
	a.closeOnce.Do(func() {
		if a.db != nil {
			a.closeErr = a.db.Close()
		}
	})
	return a.closeErr
}
