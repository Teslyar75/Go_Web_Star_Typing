// Package desktop is the public facade for the offline Star Typing desktop shell.
//
// Star_Typing_GO_Version can embed Start inside a native WebView2 / Wails window
// (Listen: "127.0.0.1:0") or call Run for a standalone localhost server.
// The package stays CGO-free; the native window lives in the product repository.
package desktop

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sync"
	"time"

	internaldesktop "github.com/Teslyar75/Go_Web_Star_Typing/internal/desktop"
	"github.com/Teslyar75/Go_Web_Star_Typing/pkg/startyping"
)

const defaultListen = "127.0.0.1:8090"

// Options configures a local desktop server.
type Options struct {
	Database    string
	DataDir     string
	WebDir      string
	DistDir     string
	MobileDir   string
	DesktopDir  string
	TTSCacheDir string
	Listen      string // default 127.0.0.1:8090; use 127.0.0.1:0 for an ephemeral port
	Secret      []byte
	SecretKey   string
	DevPilots   string
	QuotaMB     int64
	BodyMB      int64
	NoLimits    bool
	OpenBrowser bool // Run opens the system browser when true
}

func (o Options) core() startyping.Options {
	listen := o.Listen
	if listen == "" {
		listen = defaultListen
	}
	return startyping.Options{
		Database:    o.Database,
		DataDir:     o.DataDir,
		WebDir:      o.WebDir,
		DistDir:     o.DistDir,
		MobileDir:   o.MobileDir,
		DesktopDir:  o.DesktopDir,
		TTSCacheDir: o.TTSCacheDir,
		Listen:      listen,
		Secret:      o.Secret,
		SecretKey:   o.SecretKey,
		DevPilots:   o.DevPilots,
		QuotaMB:     o.QuotaMB,
		BodyMB:      o.BodyMB,
		NoLimits:    o.NoLimits,
		PureGo:      true,
	}
}

// Server is a running local Star Typing HTTP server.
type Server struct {
	app    *startyping.App
	srv    *http.Server
	ln     net.Listener
	url    string
	errc   chan error
	cancel context.CancelFunc

	stopOnce sync.Once
	stopErr  error
}

// Start binds to opts.Listen (including 127.0.0.1:0) and serves in the background.
// If ctx is cancelled, the server shuts down.
func Start(ctx context.Context, opts Options) (*Server, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	core := opts.core()
	app, err := startyping.Open(core)
	if err != nil {
		return nil, err
	}
	listen := app.Options().Listen
	ln, err := net.Listen("tcp", listen)
	if err != nil {
		_ = app.Close()
		return nil, err
	}
	runCtx, cancel := context.WithCancel(ctx)
	s := &Server{
		app:    app,
		srv:    newDesktopServer(app.Handler()),
		ln:     ln,
		url:    "http://" + ln.Addr().String(),
		errc:   make(chan error, 1),
		cancel: cancel,
	}
	go func() {
		err := s.srv.Serve(ln)
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		s.errc <- err
	}()
	go func() {
		<-runCtx.Done()
		quiet, done := context.WithTimeout(context.Background(), 15*time.Second)
		defer done()
		_ = s.Shutdown(quiet)
	}()
	return s, nil
}

func newDesktopServer(h http.Handler) *http.Server {
	return &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       5 * time.Minute,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    64 << 10,
	}
}

// URL is the base address of the running server, for example http://127.0.0.1:54321.
func (s *Server) URL() string {
	if s == nil {
		return ""
	}
	return s.url
}

// Handler is the same HTTP handler served by the desktop process.
func (s *Server) Handler() http.Handler {
	if s == nil || s.app == nil {
		return http.NotFoundHandler()
	}
	return s.app.Handler()
}

// Shutdown stops the HTTP server and closes the database.
func (s *Server) Shutdown(ctx context.Context) error {
	if s == nil {
		return nil
	}
	s.stopOnce.Do(func() {
		if s.cancel != nil {
			s.cancel()
		}
		if ctx == nil {
			var done context.CancelFunc
			ctx, done = context.WithTimeout(context.Background(), 15*time.Second)
			defer done()
		}
		var errs []error
		if s.srv != nil {
			if err := s.srv.Shutdown(ctx); err != nil {
				errs = append(errs, err)
			}
		}
		if s.app != nil {
			if err := s.app.Close(); err != nil {
				errs = append(errs, err)
			}
		}
		s.stopErr = errors.Join(errs...)
	})
	return s.stopErr
}

// Run starts the desktop server, optionally opens the system browser, and waits until ctx is cancelled.
func Run(ctx context.Context, opts Options) error {
	if ctx == nil {
		ctx = context.Background()
	}
	srv, err := Start(ctx, opts)
	if err != nil {
		return err
	}
	if opts.OpenBrowser {
		if err := internaldesktop.OpenUI(srv.URL()); err != nil {
			_ = srv.Shutdown(context.Background())
			return fmt.Errorf("open UI: %w", err)
		}
	}
	select {
	case <-ctx.Done():
		quiet, done := context.WithTimeout(context.Background(), 15*time.Second)
		defer done()
		return srv.Shutdown(quiet)
	case err := <-srv.errc:
		_ = srv.Shutdown(context.Background())
		return err
	}
}

// OpenUI opens the system browser at url. CGO-free on Windows, Linux and macOS.
func OpenUI(url string) error {
	return internaldesktop.OpenUI(url)
}
