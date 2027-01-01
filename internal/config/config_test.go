package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "s.env")
	_ = os.WriteFile(file, []byte("\ufeff# настройки\nWEB_DIR=сайт\nWORKERS=3\nSMTP_HOST=\"mail.example.com\"\nDATABASE_URL=чужая\nLISTEN=127.0.0.1:1, 127.0.0.1:2\nAPPS=localhost:3=моб\n"), 0o600)
	c, err := Load(file)
	if err != nil {
		t.Fatal(err)
	}
	if c.WebDir != filepath.Join(dir, "сайт") || c.Workers != 3 || c.Public() || len(c.Extra) != 1 || c.Extra["SMTP_HOST"] != "mail.example.com" {
		t.Errorf("%+v", c)
	}
	if c.Dist() != filepath.Join(dir, "сайт", "frontend", "dist") {
		t.Errorf("интерфейс по умолчанию: %s", c.Dist())
	}
	own := filepath.Join(dir, "own.env")
	_ = os.WriteFile(own, []byte("WEB_DIR=сайт\nDIST_DIR=site\n"), 0o600)
	if o, err := Load(own); err != nil || o.Dist() != filepath.Join(dir, "site") || o.WebDir != filepath.Join(dir, "сайт") || len(o.Extra) != 0 {
		t.Errorf("DIST_DIR: %+v %v", o, err)
	}
	if len(c.Listen) != 2 || len(c.Apps) != 1 || c.Apps[0] != (App{"localhost:3", filepath.Join(dir, "моб")}) {
		t.Errorf("%+v", c)
	}
	again, err := Load(file)
	if err != nil || string(again.Secret) != string(c.Secret) || len(c.Secret) < 32 {
		t.Error("ключ подписи должен сохраниться", err)
	}
	_ = os.WriteFile(file, []byte("DOMAIN=https://star.example.com\nWORKERS=0\n"), 0o600)
	if _, err := Load(file); err == nil {
		t.Error("неверные настройки приняты")
	}
}
