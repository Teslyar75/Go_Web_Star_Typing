// Package desktop — локальный офлайн-режим: тот же Go-бэкенд + окно/браузер.
package desktop

import (
	"fmt"
	"os/exec"
	"runtime"
)

// OpenUI открывает интерфейс. На Stage 1 — системный браузер к локальному серверу
// (собирается без CGO на Windows и Linux). Нативное окно (WebView/Wails) — следующий шаг.
func OpenUI(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("cmd", "/c", "start", "", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("не удалось открыть интерфейс: %w", err)
	}
	return nil
}

// Addr — адрес локального режима по умолчанию.
const Addr = "127.0.0.1:8090"
