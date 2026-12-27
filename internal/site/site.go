// Package site — собранный интерфейс Star Typing внутри программы: сайт и «Мобильный модуль» MyLingoStar.
//
// Папка dist собирается из Wed_Star_Typing_Version и New_MyLingoStar: scripts/update-site.sh.
package site

import (
	"embed"
	"io/fs"
	"os"
	"path/filepath"
)

//go:embed all:dist
var embedded embed.FS

// Files — интерфейс из папки dir, если он там собран, иначе встроенный.
func Files(dir string) fs.FS {
	if dir != "" {
		if _, err := os.Stat(filepath.Join(dir, "index.html")); err == nil {
			return os.DirFS(dir)
		}
	}
	return sub("dist")
}

// Module — встроенная сборка MyLingoStar.
func Module() fs.FS { return sub("dist/mobile-module") }

func sub(dir string) fs.FS {
	f, err := fs.Sub(embedded, dir)
	if err != nil {
		panic(err) // пути заданы здесь же
	}
	return f
}
