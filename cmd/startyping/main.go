// startyping — сервер Star Typing: HTTPS, пределы и копии на Go;
// перенесённое API — чистый Go; остальное пока может идти в Python (strangler fig).
package main

import (
	"context"
	"crypto/tls"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/crypto/acme/autocert"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/api"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/backup"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/config"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/desktop"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/gate"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/mylingo"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/quota"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/store"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/workers"
)

const usage = `startyping [-config startyping.env] команда
  serve            запустить веб-сервер (по умолчанию)
  desktop          локальный офлайн-режим без Python (тот же Go API + UI)
  check            проверить настройки, ничего не запуская
  backup           сделать копию базы сейчас; сервер можно не останавливать
  verify  ФАЙЛ     проверить файл базы .db
  restore ФАЙЛ     поставить базу из копии .db.gz или файла .db; сервер должен быть остановлен
`

func main() {
	file := flag.String("config", "startyping.env", "файл настроек")
	flag.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, *file, flag.Arg(0), flag.Arg(1)); err != nil {
		fmt.Fprintln(os.Stderr, "Ошибка:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, file, cmd, arg string) error {
	if cmd == "verify" {
		n, err := backup.Verify(ctx, arg)
		if err == nil {
			fmt.Println("База в порядке, пилотов:", n)
		}
		return err
	}
	cfg, err := config.Load(file)
	if err != nil {
		return err
	}
	keeper := &backup.Keeper{DB: cfg.Database, Dir: cfg.BackupDir, Keep: cfg.BackupKeep, Hour: cfg.BackupHour, Command: cfg.BackupCmd}
	switch cmd {
	case "", "serve":
		return serve(ctx, cfg, keeper, false)
	case "desktop":
		cfg.PureGo = true
		cfg.Workers = 0
		if err := cfg.CheckDesktop(); err != nil {
			return err
		}
		return serve(ctx, cfg, keeper, true)
	case "check":
		if cfg.PureGo {
			if err := cfg.CheckDesktop(); err != nil {
				return err
			}
		} else if err := cfg.Check(); err != nil {
			return err
		}
		fmt.Println("Всё на месте.")
		return nil
	case "backup":
		_, err := keeper.Make(ctx)
		return err
	case "restore":
		l, err := lock(cfg.DataDir)
		if err != nil {
			return err
		}
		defer l.Close()
		n, old, err := backup.Restore(ctx, arg, cfg.Database)
		if err != nil {
			return err
		}
		fmt.Println("База восстановлена, пилотов:", n)
		if old != "" {
			fmt.Println("Прежняя сохранена:", old)
		}
		return nil
	}
	fmt.Fprint(os.Stderr, usage)
	return fmt.Errorf("нет команды %q", cmd)
}

// lock не даёт двум серверам работать с одной базой, а восстановлению — идти при работающем сервере.
func lock(dir string) (net.Listener, error) {
	file := filepath.Join(dir, "server.lock")
	if b, err := os.ReadFile(file); err == nil {
		addr, token, _ := strings.Cut(strings.TrimSpace(string(b)), " ")
		if c, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
			_ = c.SetReadDeadline(time.Now().Add(time.Second))
			got := make([]byte, len(token))
			n, _ := c.Read(got)
			c.Close()
			if token != "" && string(got[:n]) == token {
				return nil, errors.New("с этой папкой данных уже работает сервер, сначала остановите его")
			}
		}
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	token := fmt.Sprintf("startyping-%d-%d", os.Getpid(), time.Now().UnixNano())
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			_, _ = c.Write([]byte(token))
			c.Close()
		}
	}()
	return l, os.WriteFile(file, []byte(l.Addr().String()+" "+token), 0o600)
}

func serve(ctx context.Context, cfg *config.Config, keeper *backup.Keeper, openUI bool) error {
	if !cfg.PureGo {
		if err := cfg.Check(); err != nil {
			return err
		}
	} else if _, err := os.Stat(filepath.Join(cfg.Dist(), "index.html")); err != nil {
		slog.Info("frontend/dist нет — раздаю встроенную заглушку")
	}
	l, err := lock(cfg.DataDir)
	if err != nil {
		return err
	}
	defer l.Close()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	core, err := store.Open(cfg.Database)
	if err != nil {
		return err
	}
	defer core.Close()

	var pool *workers.Pool
	if !cfg.PureGo {
		keeper.Mark()
		slog.Info("запускаю процессы Python", "count", cfg.Workers)
		pool, err = workers.Start(ctx, cfg)
		if err != nil {
			cancel()
			if pool != nil {
				pool.Wait()
			}
			if errors.Is(err, context.Canceled) {
				return nil
			}
			return err
		}
	} else {
		keeper.Mark()
		slog.Info("режим чистого Go (без Python)", "db", cfg.Database)
	}
	go keeper.Run(ctx)

	native := api.New(core, cfg.Secret, cfg.Public())
	native.Desktop = cfg.DesktopDir
	if native.DevPilots == "" {
		native.DevPilots = cfg.Extra["DEV_PILOTS"]
	}
	var module http.Handler
	if files := mylingo.Locate(cfg.MobileDir, cfg.WebDir); files != nil {
		module = mylingo.Handler(files)
	}

	problems := func() (bad []string) {
		c, done := context.WithTimeout(ctx, 5*time.Second)
		defer done()
		var one int
		if err := core.SQL.QueryRowContext(c, "SELECT 1 FROM pilots LIMIT 1").Scan(&one); err != nil && !errors.Is(err, sql.ErrNoRows) {
			bad = append(bad, "база не отвечает")
		}
		if keeper.Age() > 50 {
			bad = append(bad, "копии базы не было больше двух суток")
		}
		if free, err := freeSpace(cfg.DataDir); err == nil && free < 0.1 {
			bad = append(bad, "на диске меньше 10% места")
		}
		return bad
	}
	meter := quota.New(core.SQL, cfg.QuotaMB<<20)
	siteFS := func(dir string) fs.FS {
		if _, err := os.Stat(filepath.Join(dir, "index.html")); err == nil {
			return os.DirFS(dir)
		}
		return desktop.Fallback()
	}
	site := func(dir string) http.Handler {
		g := &gate.Gate{
			Quota: meter, Secret: cfg.Secret, Public: cfg.Public(),
			MaxBody: cfg.BodyMB << 20, NoLimits: cfg.NoLimits, Native: native,
			NoPython: cfg.PureGo, Problems: problems,
		}
		if dir == cfg.Dist() {
			g.Module = module
		}
		if pool != nil {
			g.Pool = pool // не кладём typed-nil в интерфейс
		}
		return gate.New(g, siteFS(dir))
	}
	if openUI && len(cfg.Listen) > 0 {
		go func() {
			time.Sleep(300 * time.Millisecond)
			url := "http://" + cfg.Listen[0]
			if err := desktop.OpenUI(url); err != nil {
				slog.Warn("не открыл окно", "err", err, "open", url)
			} else {
				slog.Info("открыт интерфейс", "url", url)
			}
		}()
	}
	err = listen(ctx, cfg, site)
	cancel()
	if pool != nil {
		pool.Wait()
	}
	return err
}

func listen(ctx context.Context, cfg *config.Config, site func(dir string) http.Handler) error {
	h := site(cfg.Dist())
	mk := func(addr string, h http.Handler) *http.Server {
		return &http.Server{Addr: addr, Handler: h, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 5 * time.Minute,
			IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 64 << 10, ErrorLog: slog.NewLogLogger(slog.Default().Handler(), slog.LevelDebug)}
	}
	var all []*http.Server
	fails := make(chan error, 2+len(cfg.Listen)+len(cfg.Apps))
	start := func(s *http.Server, run func() error) {
		all = append(all, s)
		go func() {
			if err := run(); !errors.Is(err, http.ErrServerClosed) {
				fails <- err
			}
		}()
	}
	if cfg.Public() {
		m := &autocert.Manager{Prompt: autocert.AcceptTOS, HostPolicy: autocert.HostWhitelist(cfg.Domain), Email: cfg.Email,
			Cache: autocert.DirCache(filepath.Join(cfg.DataDir, "certs"))}
		plain, safe := mk(":80", m.HTTPHandler(nil)), mk(":443", h)
		safe.TLSConfig = m.TLSConfig()
		safe.TLSConfig.MinVersion = tls.VersionTLS12
		start(plain, plain.ListenAndServe)
		start(safe, func() error { return safe.ListenAndServeTLS("", "") })
		slog.Info("сервер работает", "address", "https://"+cfg.Domain)
	} else {
		for _, addr := range cfg.Listen {
			s := mk(addr, h)
			start(s, s.ListenAndServe)
			slog.Info("сервер работает", "address", "http://"+addr)
		}
		for _, a := range cfg.Apps {
			app := site(a.Dir)
			s := mk(a.Addr, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				r.Header.Del("Cookie")
				app.ServeHTTP(w, r)
			}))
			start(s, s.ListenAndServe)
			if port, ok := strings.CutPrefix(a.Addr, "localhost:"); ok {
				if l, err := net.Listen("tcp6", "[::1]:"+port); err == nil {
					start(s, func() error { return s.Serve(l) })
				}
			}
			slog.Info("приложение работает", "address", "http://"+a.Addr, "dir", a.Dir)
		}
	}
	var err error
	select {
	case <-ctx.Done():
	case err = <-fails:
	}
	slog.Info("останавливаюсь")
	quiet, done := context.WithTimeout(context.Background(), 15*time.Second)
	defer done()
	for _, s := range all {
		_ = s.Shutdown(quiet)
	}
	return err
}
