// Package workers запускает несколько процессов Python и следит за ними.
package workers

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/config"
)

type Worker struct {
	ID    int
	Proxy *httputil.ReverseProxy
	// Python считает одним ядром: лишние запросы сразу только мешают друг другу и занимают все
	// соединения с базой. Поэтому они ждут здесь, а процесс ведёт немногие.
	Reads, Writes, Outside chan struct{}
	port                   int
	up                     atomic.Bool
}

func (w *Worker) Up() bool { return w.up.Load() }

type Pool struct {
	cfg  *config.Config
	list []*Worker
	wg   sync.WaitGroup
}

// transport: простаивающее соединение закрываем раньше, чем это сделает uvicorn (75 с), иначе запрос уйдёт в закрытое.
var transport = &http.Transport{MaxIdleConns: 512, MaxIdleConnsPerHost: 128, IdleConnTimeout: 30 * time.Second,
	DialContext: (&net.Dialer{Timeout: 5 * time.Second}).DialContext}

func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

func newWorker(id, port int) *Worker {
	w := &Worker{ID: id, port: port, Reads: make(chan struct{}, 6), Writes: make(chan struct{}, 2), Outside: make(chan struct{}, 24)}
	target := &url.URL{Scheme: "http", Host: fmt.Sprintf("127.0.0.1:%d", port)}
	w.Proxy = &httputil.ReverseProxy{
		Transport: transport,
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(target)
			r.Out.Host = r.In.Host
			r.SetXForwarded() // чужие X-Forwarded-* ReverseProxy уже убрал: адрес клиента подделать нельзя
		},
		ErrorHandler: func(rw http.ResponseWriter, r *http.Request, err error) {
			if r.Context().Err() != nil {
				return // клиент ушёл сам
			}
			slog.Error("процесс не ответил", "worker", id, "path", r.URL.Path, "err", err)
			rw.Header().Set("Retry-After", "2")
			http.Error(rw, `{"detail":"server restarting"}`, http.StatusBadGateway)
		},
	}
	return w
}

// Start поднимает первый процесс, ждёт его (он создаёт таблицы), затем остальные сразу.
func Start(ctx context.Context, cfg *config.Config) (*Pool, error) {
	p := &Pool{cfg: cfg}
	for i := range cfg.Workers {
		port, err := freePort()
		if err != nil {
			return nil, err
		}
		p.list = append(p.list, newWorker(i, port))
	}
	for i, w := range p.list {
		p.wg.Go(func() { p.keep(ctx, w) })
		if i > 0 {
			continue
		}
		for deadline := time.Now().Add(3 * time.Minute); !w.Up(); time.Sleep(100 * time.Millisecond) {
			if ctx.Err() != nil {
				return p, ctx.Err()
			}
			if time.Now().After(deadline) {
				return p, fmt.Errorf("Python не запустился за 3 минуты, смотрите сообщения выше")
			}
		}
	}
	return p, nil
}

func (p *Pool) env(w *Worker) []string {
	c := p.cfg
	env := os.Environ()
	add := func(k, v string) { env = append(env, k+"="+v) }
	for k, v := range c.Extra {
		if os.Getenv(k) == "" {
			add(k, v)
		}
	}
	public := "0"
	if c.Public() {
		public = "1"
	}
	add("DATABASE_URL", "sqlite:///"+strings.ReplaceAll(c.Database, `\`, "/"))
	add("SECRET_KEY", string(c.Secret)) // уже прочитан: файл ключа процессам не нужен
	add("PUBLIC_SERVER", public)
	add("PUBLIC_DOMAIN", c.Domain)
	add("STAMINA_REPO_ROOT", c.StaminaDir)
	add("TTS_CACHE_DIR", filepath.Join(c.DataDir, "tts")) // озвученные фразы: общие для всех процессов
	add("PYTHONUNBUFFERED", "1")
	add("PYTHONUTF8", "1")
	add("ALLOW_DEV_SECRET", "0")
	if w.ID == 0 {
		add("CI", "")
	} else {
		add("CI", "1") // словарь досеивает только первый процесс, остальные не спорят за базу
	}
	return env
}

func (p *Pool) keep(ctx context.Context, w *Worker) {
	pause := time.Second
	for ctx.Err() == nil {
		started := time.Now()
		cmd := exec.CommandContext(ctx, p.cfg.Python, "-m", "uvicorn", "app.main:app", "--host", "127.0.0.1",
			"--port", fmt.Sprint(w.port), "--no-access-log", "--log-level", "warning", "--timeout-keep-alive", "75")
		cmd.Dir, cmd.Env = p.cfg.Backend(), p.env(w)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		cmd.Cancel = func() error { return stop(cmd) }
		cmd.WaitDelay = 10 * time.Second
		prepare(cmd)
		if err := cmd.Start(); err != nil {
			slog.Error("не запустился Python", "worker", w.ID, "err", err)
		} else {
			adopt(cmd)
			done, dead := context.WithCancel(ctx)
			go p.watch(done, w, cmd)
			err := cmd.Wait()
			dead()
			w.up.Store(false)
			if ctx.Err() == nil {
				slog.Error("процесс остановился, запускаю снова", "worker", w.ID, "err", err)
			}
		}
		if time.Since(started) > time.Minute {
			pause = time.Second
		}
		select {
		case <-ctx.Done():
		case <-time.After(pause):
			pause = min(pause*2, 30*time.Second)
		}
	}
}

// watch отмечает, готов ли процесс. Завис на полминуты и дольше — останавливаем, keep запустит заново.
func (p *Pool) watch(ctx context.Context, w *Worker, cmd *exec.Cmd) {
	client := http.Client{Timeout: 10 * time.Second, Transport: transport}
	misses := 0
	for ctx.Err() == nil {
		res, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/api/health", w.port))
		ok := err == nil && res.StatusCode == http.StatusOK
		if err == nil {
			res.Body.Close()
		}
		if ok && !w.Up() {
			warm(ctx, w)
		}
		wait := 5 * time.Second
		switch {
		case ok:
			if !w.up.Swap(true) {
				slog.Info("процесс готов", "worker", w.ID)
			}
			misses = 0
		case !w.Up():
			wait = 200 * time.Millisecond // ещё запускается
		default:
			if misses++; misses >= 4 {
				slog.Error("процесс завис", "worker", w.ID)
				w.up.Store(false)
				_ = cmd.Process.Kill()
				return
			}
		}
		select {
		case <-ctx.Done():
		case <-time.After(wait):
		}
	}
}

// warm строит учебные наборы до первого ученика. Важно, что по одному: движок языков при первом
// обращении из нескольких потоков может запомнить «языка нет» до перезапуска процесса.
func warm(ctx context.Context, w *Worker) {
	client := http.Client{Timeout: time.Minute, Transport: transport}
	for _, code := range []string{"en", "de", "fr", "es", "it"} {
		r, err := http.NewRequestWithContext(ctx, http.MethodGet,
			fmt.Sprintf("http://127.0.0.1:%d/api/languages/%s/drills/dictation?level=A1", w.port, code), nil)
		if err != nil {
			return
		}
		res, err := client.Do(r)
		if err != nil {
			slog.Warn("прогрев не удался", "worker", w.ID, "language", code, "err", err)
			continue
		}
		res.Body.Close()
		if res.StatusCode != http.StatusOK {
			slog.Warn("прогрев не удался", "worker", w.ID, "language", code, "code", res.StatusCode)
		}
	}
}

// Pick: один и тот же ключ — один и тот же процесс, пока он жив. Иначе — следующий живой.
func (p *Pool) Pick(key uint64) *Worker {
	n := uint64(len(p.list))
	for i := range n {
		if w := p.list[(key+i)%n]; w.Up() {
			return w
		}
	}
	return nil
}

func (p *Pool) Alive() (up, all int) {
	for _, w := range p.list {
		if w.Up() {
			up++
		}
	}
	return up, len(p.list)
}

func (p *Pool) Wait() { p.wg.Wait() }
