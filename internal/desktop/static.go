package desktop

import (
	"embed"
	"io/fs"
)

//go:embed fallback
var fallback embed.FS

// Fallback — минимальный UI, если frontend/dist ещё не собран.
func Fallback() fs.FS {
	sub, err := fs.Sub(fallback, "fallback")
	if err != nil {
		return fallback
	}
	return sub
}
