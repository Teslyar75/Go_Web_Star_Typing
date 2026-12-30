package courses

import (
	"archive/zip"
	"bytes"
	"embed"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"strconv"
	"strings"
)

// Большой проект «Мастерской». Порт project.py: уроки не повторяют код, а вырезают его из образцов.

//go:embed all:projects
var projects embed.FS

// Source — файл проекта и его образец.
type Source struct{ Path, sample string }

// Image — картинка: текста у неё нет.
func (s Source) Image() bool {
	switch path.Ext(s.Path) {
	case ".png", ".jpg", ".webp":
		return true
	}
	return false
}

// Read возвращает образец.
func (s Source) Read() []byte {
	b, err := projects.ReadFile(s.sample)
	if err != nil {
		panic(err) // состав проверяет тест
	}
	return b
}

// Sources — файлы шага: «путь», «путь @ stages/1» или маска со звёздочкой.
func Sources(course, ref string) []Source {
	name, base, _ := strings.Cut(ref, "@")
	name, base = strings.TrimSpace(name), strings.TrimSpace(base)
	if base == "" {
		base = "files"
	}
	root := path.Join("projects", course, base)
	if !strings.Contains(name, "*") {
		return []Source{{name, path.Join(root, name)}}
	}
	dir, mask := path.Split(name)
	dir = strings.TrimSuffix(dir, "/")
	deep := strings.HasSuffix(dir, "**")
	dir = strings.TrimSuffix(strings.TrimSuffix(dir, "**"), "/")
	var out []Source
	_ = fs.WalkDir(projects, path.Join(root, dir), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel := strings.TrimPrefix(p, root+"/")
		if ok, _ := path.Match(mask, path.Base(p)); ok && (deep || path.Dir(rel) == dir) {
			out = append(out, Source{rel, p})
		}
		return nil
	})
	return out
}

// Files — все файлы шага.
func (it *Item) Files(course string) []Source {
	var out []Source
	for _, ref := range it.Paths {
		out = append(out, Sources(course, ref)...)
	}
	return out
}

// Zip — файлы шага архивом.
func (it *Item) Zip(course string) ([]byte, error) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for _, s := range it.Files(course) {
		w, err := z.Create(s.Path)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(s.Read()); err != nil {
			return nil, err
		}
	}
	err := z.Close()
	return buf.Bytes(), err
}

var slice = regexp.MustCompile(`(?m)^\{\{([^}:]+?)(?::(\d+)-(\d+))?\}\}$`)

func expand(course, text string) string {
	return slice.ReplaceAllStringFunc(text, func(all string) string {
		m := slice.FindStringSubmatch(all)
		src := Sources(course, m[1])[0]
		lines := strings.Split(strings.TrimSuffix(string(src.Read()), "\n"), "\n")
		note := src.Path
		if m[2] != "" {
			a, _ := strconv.Atoi(m[2])
			b, _ := strconv.Atoi(m[3])
			if a < 1 || a > b || b > len(lines) {
				panic(fmt.Sprintf("%s: нет строк %d–%d в %s", course, a, b, src.Path))
			}
			lines, note = lines[a-1:b], fmt.Sprintf("%s, строки %d–%d", src.Path, a, b)
		}
		return "```\n// " + note + "\n" + strings.Join(lines, "\n") + "\n```"
	})
}

func plain(text string) []string {
	var out []string
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line = strings.Join(strings.Fields(line), " ")
		if line == "" || strings.HasPrefix(line, "//") || strings.HasPrefix(line, "/*") ||
			strings.HasPrefix(line, "*") || strings.HasPrefix(line, "#") {
			continue
		}
		out = append(out, line)
	}
	return out
}

// Compare сверяет файл ученика с образцом: отступы, пустые строки и комментарии не важны.
func Compare(mine, sample string) (bool, string) {
	a, b := plain(mine), plain(sample)
	solid := func(x []string) string { return strings.ReplaceAll(strings.Join(x, ""), " ", "") }
	if solid(a) == solid(b) {
		return true, ""
	}
	n := 0
	for n < len(a) && n < len(b) && a[n] == b[n] {
		n++
	}
	switch {
	case n >= len(a):
		return false, "Не хватает продолжения. Дальше в образце: " + b[n]
	case n >= len(b):
		return false, "Лишнее в конце файла: " + a[n]
	}
	return false, "Первое отличие.\nУ вас:      " + a[n] + "\nВ образце:  " + b[n]
}
