package gate

import (
	"regexp"
	"strings"
	"testing"

	dist "github.com/Teslyar75/Go_Web_Star_Typing/internal/site"
)

// Мобильное радио, проигрыватель и читалка встроены в программу целиком: страница и её файлы.
func TestRadioModules(t *testing.T) {
	g := New(&Gate{}, dist.Files(""))
	for _, name := range []string{"radio-module", "player-module", "reader-module"} {
		if w := call(g, "GET", "/"+name, ""); w.Code != 301 || w.Header().Get("Location") != "/"+name+"/" {
			t.Fatalf("/%s: %d %s", name, w.Code, w.Header().Get("Location"))
		}
		page := call(g, "GET", "/"+name+"/", "").Body.String()
		files := regexp.MustCompile(`src="(/[^"]+\.js)"`).FindAllStringSubmatch(page, -1)
		if len(files) == 0 {
			t.Fatalf("%s: страница без скриптов", name)
		}
		for _, f := range files {
			w := call(g, "GET", f[1], "")
			if w.Code != 200 || !strings.Contains(w.Header().Get("Content-Type"), "javascript") || !strings.HasPrefix(f[1], "/"+name+"/") {
				t.Fatalf("%s: %d %s", f[1], w.Code, w.Header().Get("Content-Type"))
			}
		}
	}
}
