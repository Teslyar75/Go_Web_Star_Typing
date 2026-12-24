// loadtest — толпа учеников: читают задание, думают, отвечают, сохраняют полёт. Создаёт гостей,
// поэтому запускать только против сервера с пробной базой и NO_LIMITS=1.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

type step struct{ name, method, path, body string }

func main() {
	base := flag.String("url", "http://127.0.0.1:8090", "адрес сервера")
	users := flag.Int("users", 300, "сколько человек занимается одновременно")
	dur := flag.Duration("time", 30*time.Second, "сколько длится замер")
	think := flag.Duration("think", 4*time.Second, "сколько человек думает между действиями")
	flag.Parse()
	c := &http.Client{Timeout: time.Minute, Transport: &http.Transport{MaxIdleConnsPerHost: *users, MaxConnsPerHost: 0}}

	send := func(cookie string, s step) (int, []byte, http.Header, error) {
		r, err := http.NewRequest(s.method, *base+s.path, strings.NewReader(s.body))
		if err != nil {
			return 0, nil, nil, err
		}
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Cookie", cookie)
		res, err := c.Do(r)
		if err != nil {
			return 0, nil, nil, err
		}
		defer res.Body.Close()
		b, err := io.ReadAll(res.Body)
		return res.StatusCode, b, res.Header, err
	}

	cookies := make([]string, *users)
	var wg sync.WaitGroup
	slots := make(chan struct{}, 8)
	for i := range cookies {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			code, b, h, err := send("", step{method: "POST", path: "/api/pilots/guest"})
			if err != nil || code != 200 {
				fmt.Fprintln(os.Stderr, "гость не создан:", code, err, string(bytes.TrimSpace(b)))
				os.Exit(1)
			}
			cookies[i], _, _ = strings.Cut(h.Get("Set-Cookie"), ";")
		})
	}
	wg.Wait()
	const cards = "/api/languages/de/drills/dictation?level=A1"
	_, b, _, err := send(cookies[0], step{method: "GET", path: cards})
	var deck struct {
		Cards []struct{ ID string }
	}
	if err != nil || json.Unmarshal(b, &deck) != nil || len(deck.Cards) == 0 {
		fmt.Fprintln(os.Stderr, "нет карточек диктанта:", err, string(b[:min(len(b), 200)]))
		os.Exit(1)
	}

	var mu sync.Mutex
	times, bad := map[string][]time.Duration{}, map[string]int{}
	end := time.Now().Add(*dur)
	for _, cookie := range cookies {
		wg.Go(func() {
			time.Sleep(rand.N(*think))
			for time.Now().Before(end) {
				id := deck.Cards[rand.IntN(len(deck.Cards))].ID
				for _, s := range []step{
					{"задание", "GET", cards, ""},
					{"ответ", "POST", "/api/languages/de/drills/dictation/answer", fmt.Sprintf(`{"level":"A1","id":%q,"text":"der Hund"}`, id)},
					{"ответ", "POST", "/api/languages/de/drills/dictation/answer", fmt.Sprintf(`{"level":"A1","id":%q,"text":"das Haus"}`, id)},
					{"полёт", "POST", "/api/sessions", `{"mode":"cargo","lang":"en","chars":120,"typed":125,"errors":5,"elapsed":40,"cpm":180,"acc":96,"key_stats":{"a":[10,1]}}`},
					{"журнал", "GET", "/api/journal/days", ""},
				} {
					if time.Now().After(end) {
						return
					}
					t := time.Now()
					code, _, _, err := send(cookie, s)
					took := time.Since(t)
					mu.Lock()
					times[s.name] = append(times[s.name], took)
					if err != nil || code != 200 {
						bad[fmt.Sprintf("%s: %d %v", s.name, code, err)]++
					}
					mu.Unlock()
					time.Sleep(*think/2 + rand.N(*think))
				}
			}
		})
	}
	wg.Wait()
	total := 0
	for _, name := range []string{"задание", "ответ", "полёт", "журнал"} {
		v := times[name]
		if len(v) == 0 {
			continue
		}
		slices.Sort(v)
		total += len(v)
		fmt.Printf("%-8s %6d  обычно %4d мс, у 95%% быстрее %5d мс, худший %5d мс\n", name, len(v),
			v[len(v)/2].Milliseconds(), v[len(v)*95/100].Milliseconds(), v[len(v)-1].Milliseconds())
	}
	fmt.Printf("людей %d, запросов в секунду %.0f, ошибок %d %v\n", *users, float64(total)/dur.Seconds(), len(bad), bad)
	if len(bad) > 0 {
		os.Exit(1)
	}
}
