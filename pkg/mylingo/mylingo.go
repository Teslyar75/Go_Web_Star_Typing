// Package mylingo is the public facade for the MyLingoStar Go application.
//
// GO_New_MyLingoStar- imports this package to serve the module frontend
// (/, /mobile-module/) and the same pure-Go /api contract against star_typing.db.
package mylingo

import (
	"context"
	"net/http"

	internal "github.com/Teslyar75/Go_Web_Star_Typing/internal/mylingo"
	"github.com/Teslyar75/Go_Web_Star_Typing/pkg/startyping"
)

const (
	// ProtocolVersion is the module ↔ host message protocol.
	ProtocolVersion = internal.ProtocolVersion
	// MountPath is the URL prefix of the embedded MyLingoStar build.
	MountPath = internal.MountPath
)

// Options configures a MyLingoStar handler or standalone server.
type Options struct {
	Database    string
	DataDir     string
	WebDir      string
	DistDir     string
	MobileDir   string
	DesktopDir  string
	TTSCacheDir string
	Listen      string
	Secret      []byte
	SecretKey   string
	DevPilots   string
	QuotaMB     int64
	BodyMB      int64
	NoLimits    bool
}

func (o Options) core() startyping.Options {
	return startyping.Options{
		Database:    o.Database,
		DataDir:     o.DataDir,
		WebDir:      o.WebDir,
		DistDir:     o.DistDir,
		MobileDir:   o.MobileDir,
		DesktopDir:  o.DesktopDir,
		TTSCacheDir: o.TTSCacheDir,
		Listen:      o.Listen,
		Secret:      o.Secret,
		SecretKey:   o.SecretKey,
		DevPilots:   o.DevPilots,
		QuotaMB:     o.QuotaMB,
		BodyMB:      o.BodyMB,
		NoLimits:    o.NoLimits,
		PureGo:      true,
	}
}

// Routes returns the MyLingoStar client routes as "METHOD /path" strings.
func Routes() []string {
	out := make([]string, 0, len(internal.Routes))
	for _, r := range internal.Routes {
		out = append(out, r.Method+" "+r.Path)
	}
	return out
}

// NewHandler opens the shared SQLite core and returns an HTTP handler that serves
// the MyLingoStar frontend, /mobile-module/ and the required /api routes.
// The returned close function releases the database.
func NewHandler(opts Options) (http.Handler, func() error, error) {
	app, err := startyping.Open(opts.core())
	if err != nil {
		return nil, nil, err
	}
	return app.Handler(), app.Close, nil
}

// Serve starts a standalone MyLingoStar HTTP server and shuts it down when ctx is cancelled.
func Serve(ctx context.Context, opts Options) error {
	return startyping.ServeWeb(ctx, opts.core())
}
