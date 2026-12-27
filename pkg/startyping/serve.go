package startyping

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"time"
)

// ServeWeb starts the pure-Go web HTTP server and shuts it down when ctx is cancelled.
// Intended for Web_Star_Typing_GO_Version.
func ServeWeb(ctx context.Context, opts Options) error {
	opts = opts.withDefaults()
	app, err := Open(opts)
	if err != nil {
		return err
	}
	defer app.Close()

	ln, err := net.Listen("tcp", opts.Listen)
	if err != nil {
		return err
	}
	srv := newHTTPServer(app.Handler())
	errc := make(chan error, 1)
	go func() {
		err := srv.Serve(ln)
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		errc <- err
	}()
	slog.Info("startyping web", "address", "http://"+ln.Addr().String(), "db", opts.Database)

	select {
	case <-ctx.Done():
	case err = <-errc:
		_ = shutdownHTTP(srv)
		return err
	}
	if err := shutdownHTTP(srv); err != nil {
		return err
	}
	return <-errc
}

func newHTTPServer(h http.Handler) *http.Server {
	return &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       5 * time.Minute,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    64 << 10,
		ErrorLog:          slog.NewLogLogger(slog.Default().Handler(), slog.LevelDebug),
	}
}

func shutdownHTTP(srv *http.Server) error {
	quiet, done := context.WithTimeout(context.Background(), 15*time.Second)
	defer done()
	return srv.Shutdown(quiet)
}
