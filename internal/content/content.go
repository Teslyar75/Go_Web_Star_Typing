// Package content — встроенные учебные данные (словари, грамматика, переводы интерфейса).
// Пакеты data/*.json.gz сняты с эталонов My_Stamina и Wed_Star_Typing_Version.
package content

import (
	"compress/gzip"
	"embed"
	"encoding/json"
	"fmt"
	"sync"
)

//go:embed data/*.json.gz
var files embed.FS

var (
	mu    sync.Mutex
	cache = map[string]any{}
)

// Has сообщает, есть ли пакет.
func Has(name string) bool {
	_, err := files.Open("data/" + name + ".json.gz")
	return err == nil
}

// Load разбирает пакет в dst.
func Load(name string, dst any) error {
	f, err := files.Open("data/" + name + ".json.gz")
	if err != nil {
		return fmt.Errorf("content %s: %w", name, err)
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer z.Close()
	return json.NewDecoder(z).Decode(dst)
}

// Cached разбирает пакет один раз. Результат только для чтения.
func Cached[T any](name string) T {
	mu.Lock()
	defer mu.Unlock()
	if v, ok := cache[name]; ok {
		return v.(T)
	}
	var v T
	if err := Load(name, &v); err != nil {
		panic(err)
	}
	cache[name] = v
	return v
}

// JSON — пакет как произвольное JSON-значение.
func JSON(name string) any { return Cached[any](name) }
