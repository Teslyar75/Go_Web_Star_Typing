package courses

import (
	"strings"
	"testing"
)

func TestProjectGuide(t *testing.T) {
	ls := Lessons("player")
	if len(ls) != 24 {
		t.Fatalf("уроков %d", len(ls))
	}
	given := map[string]int{}
	for _, l := range ls {
		if slice.MatchString(l.Theory) {
			t.Errorf("%s: код не подставлен", l.ID)
		}
		for _, it := range l.Items {
			for _, s := range it.Files("player") {
				if len(s.Read()) == 0 {
					t.Errorf("%s пуст", s.Path)
				}
				given[s.Path]++
			}
		}
	}
	for _, p := range []string{"app/_layout.tsx", "app/(tabs)/index.tsx", "app/album/[id].tsx", ".gitignore", "assets/icon.png",
		"assets/bundled/skins/neon/home.webp", "src/star/parts.tsx"} {
		if given[p] != 1 {
			t.Errorf("%s выдан %d раз", p, given[p])
		}
	}
}

func TestCompare(t *testing.T) {
	sample := "const a = 1;\n\n// заметка\nreturn a;\n"
	if ok, _ := Compare("const a = 1;\r\n    return a;", sample); !ok {
		t.Error("отступы и комментарии не важны")
	}
	if ok, why := Compare("const a = 2;\nreturn a;", sample); ok || !strings.Contains(why, "const a = 2;") {
		t.Error(why)
	}
	if ok, _ := Compare("const a = 1;", sample); ok {
		t.Error("файл не дописан")
	}
}
