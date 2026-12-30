package gate

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"

	dist "github.com/Teslyar75/Go_Web_Star_Typing/internal/site"
)

// Мобильное радио, проигрыватель, читалка и справочник встроены в программу целиком: страница и её файлы.
func TestRadioModules(t *testing.T) {
	g := New(&Gate{}, dist.Files(""))
	for _, name := range []string{"radio-module", "player-module", "reader-module", "courses-module"} {
		if w := call(g, "GET", "/"+name, ""); w.Code != 301 || w.Header().Get("Location") != "/"+name+"/" {
			t.Fatalf("/%s: %d %s", name, w.Code, w.Header().Get("Location"))
		}
		page := call(g, "GET", "/"+name+"/", "").Body.String()
		files := regexp.MustCompile(`src="(/[^"]+\.js)"`).FindAllStringSubmatch(page, -1)
		if len(files) == 0 {
			t.Fatalf("%s: страница без скриптов", name)
		}
		fonts := 0
		for _, f := range files {
			w := call(g, "GET", f[1], "")
			if w.Code != 200 || !strings.Contains(w.Header().Get("Content-Type"), "javascript") || !strings.HasPrefix(f[1], "/"+name+"/") {
				t.Fatalf("%s: %d %s", f[1], w.Code, w.Header().Get("Content-Type"))
			}
			// Без шрифта вместо значков стоят пустые квадратики.
			for _, font := range regexp.MustCompile(`/`+name+`/assets/[^"']+\.ttf`).FindAllString(w.Body.String(), -1) {
				fonts++
				if w := call(g, "GET", font, ""); w.Code != 200 || w.Header().Get("Content-Type") != "font/ttf" {
					t.Fatalf("%s: %d %s", font, w.Code, w.Header().Get("Content-Type"))
				}
			}
		}
		if fonts == 0 {
			t.Fatalf("%s: в скриптах нет шрифта значков", name)
		}
	}
}

// Папки vendor Go выбрасывает, когда скачивает ядро как модуль: в готовой программе таких файлов не будет.
func TestNoVendorFolders(t *testing.T) {
	err := fs.WalkDir(dist.Files(""), ".", func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() && d.Name() == "vendor" {
			t.Errorf("папка %s не попадёт в программу", path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}
