package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// MonkeytypeURL — адрес API Monkeytype; в тестах подменяется.
var MonkeytypeURL = "https://api.monkeytype.com"

const (
	s2SyncInterval = 300
	s2SyncBackoff  = 900
)

var s2MTClient = &http.Client{Timeout: 10 * time.Second}

var s2PBSlots = []struct {
	mode string
	keys []int
}{{"time", []int{15, 30, 60, 120}}, {"words", []int{10, 25, 50, 100}}}

// s2Quote кодирует как urllib.parse.quote(s, safe="").
func s2Quote(s string) string {
	return strings.ReplaceAll(url.QueryEscape(s), "+", "%20")
}

func s2FetchProfile(cx context.Context, username string) (any, error) {
	username = strings.TrimSpace(username)
	if username == "" {
		return nil, errors.New("no_username")
	}
	data, err := s2MTGet(cx, "/users/"+s2Quote(username)+"/profile", "")
	if err != nil {
		return nil, err
	}
	if !truthy(data) {
		return M{}, nil
	}
	return data, nil
}

// s2MTGet — поле data ответа Monkeytype; ключ нужен только подробным результатам.
func s2MTGet(cx context.Context, path, apeKey string) (any, error) {
	req, err := http.NewRequestWithContext(cx, http.MethodGet, strings.TrimRight(MonkeytypeURL, "/")+path, nil)
	if err != nil {
		return nil, errors.New("offline")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "StarTyping/web")
	if apeKey != "" {
		req.Header.Set("Authorization", "ApeKey "+apeKey)
	}
	res, err := s2MTClient.Do(req)
	if err != nil {
		return nil, errors.New("offline")
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	if err != nil {
		return nil, errors.New("offline")
	}
	switch res.StatusCode {
	case 200:
	case 429, 479:
		return nil, errors.New("rate_limit")
	case 404:
		return nil, errors.New("not_found")
	default:
		return nil, errors.New("http_" + strconv.Itoa(res.StatusCode))
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, nil
	}
	var body any
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, errors.New("offline")
	}
	return obj(body)["data"], nil
}

func s2Level(xp int) (lv, have, need int) {
	x := float64(xp)
	lv = int(1 + (math.Sqrt(392*max(0, x)+22801)-151)/98)
	base := func(n int) float64 {
		k := float64(n - 1)
		return 24.5*k*k + 75.5*k
	}
	return lv, int(x - base(lv)), int(base(lv+1) - base(lv))
}

func s2UTCDay(ts float64) time.Time {
	if math.IsNaN(ts) || math.Abs(ts) > 1e12 {
		ts = 0
	}
	t := time.Unix(int64(math.Floor(ts)), 0).UTC()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func s2DayKey(t time.Time) string { return t.Format("2006-01-02") }

func s2Streak(days map[string]int, today time.Time) int {
	d := today
	if days[s2DayKey(d)] == 0 {
		d = d.AddDate(0, 0, -1)
	}
	n := 0
	for days[s2DayKey(d)] != 0 {
		n++
		d = d.AddDate(0, 0, -1)
	}
	return n
}

func s2Get(m M, k string, def any) any {
	if v, ok := m[k]; ok {
		return v
	}
	return def
}

func s2MTActivity(ta M) [][2]any {
	out := [][2]any{}
	if !truthy(ta["testsByDays"]) || !truthy(ta["lastDay"]) {
		return out
	}
	last := s2UTCDay(float64(int64(num(ta["lastDay"]))) / 1000)
	vals := arr(ta["testsByDays"])
	if len(vals) > 365 {
		vals = vals[len(vals)-365:]
	}
	for i, v := range vals {
		out = append(out, [2]any{s2DayKey(last.AddDate(0, 0, i-(len(vals)-1))), integer(v)})
	}
	return out
}

func s2SummarizeMT(profile M) M {
	ts := obj(profile["typingStats"])
	pbsIn := obj(profile["personalBests"])
	pbs := []M{}
	for _, slot := range s2PBSlots {
		byMode := obj(pbsIn[slot.mode])
		for _, k := range slot.keys {
			key := strconv.Itoa(k)
			var best M
			for _, e := range arr(byMode[key]) {
				em, ok := e.(M)
				if !ok {
					continue
				}
				if _, has := em["wpm"]; has && (best == nil || num(em["wpm"]) > num(best["wpm"])) {
					best = em
				}
			}
			pb := M{"mode": slot.mode, "mode2": key, "wpm": nil, "acc": nil, "language": ""}
			if best != nil {
				pb["wpm"] = s2Round(num(best["wpm"]), 1)
				pb["acc"] = s2Round(num(best["acc"]), 1)
				pb["language"] = s2Get(best, "language", "")
			}
			pbs = append(pbs, pb)
		}
	}
	xp := integer(profile["xp"])
	lv, have, need := s2Level(xp)
	secs := num(ts["timeTyping"])
	var joined any
	if j := num(profile["addedAt"]) / 1000; j != 0 {
		joined = j
	}
	return M{"name": s2Get(profile, "name", ""), "joined": joined,
		"xp": xp, "level": lv, "level_have": have, "level_need": need,
		"tests": integer(ts["completedTests"]), "started": integer(ts["startedTests"]),
		"seconds": secs, "hours": s2Round(secs/3600, 1),
		"streak": integer(profile["streak"]), "max_streak": integer(profile["maxStreak"]),
		"pbs": pbs, "activity": s2MTActivity(obj(profile["testActivity"])), "recent": []float64{}}
}

type s2Result struct {
	ts, wpm, acc, time float64
	mode               string
	mode2              int
}

func s2SummarizeOurs(res []s2Result, started int, name string, joined any, today time.Time) M {
	pbs := []M{}
	for _, slot := range s2PBSlots {
		for _, k := range slot.keys {
			pb := M{"mode": slot.mode, "mode2": strconv.Itoa(k), "wpm": nil, "acc": nil, "language": ""}
			var best *s2Result
			for i := range res {
				r := &res[i]
				if r.mode == slot.mode && r.mode2 == k && (best == nil || r.wpm > best.wpm) {
					best = r
				}
			}
			if best != nil {
				pb["wpm"], pb["acc"] = s2Round(best.wpm, 1), s2Round(best.acc, 1)
			}
			pbs = append(pbs, pb)
		}
	}
	byDay := map[string]int{}
	xp, secs := 0, 0.0
	for _, r := range res {
		byDay[s2DayKey(s2UTCDay(r.ts))]++
		xp += max(1, s2RoundInt(r.time*r.acc/100))
		secs += r.time
	}
	act := make([][2]any, 365)
	for i := range act {
		k := s2DayKey(today.AddDate(0, 0, i-364))
		act[i] = [2]any{k, byDay[k]}
	}
	lv, have, need := s2Level(xp)
	last := res[max(0, len(res)-10):]
	recent := []float64{}
	accSum := 0.0
	for _, r := range last {
		recent = append(recent, s2Round(r.wpm, 1))
		accSum += r.acc
	}
	var avg any
	if len(last) > 0 {
		avg = s2Round(accSum/float64(len(last)), 1)
	}
	return M{"name": name, "joined": joined, "tests": len(res), "started": max(started, len(res)),
		"seconds": secs, "hours": s2Round(secs/3600, 4), "streak": s2Streak(byDay, today),
		"max_streak": 0, "pbs": pbs, "activity": act, "xp": xp, "level": lv,
		"level_have": have, "level_need": need, "recent": recent, "avg_acc": avg}
}

func s2ActMap(v any) map[string]int {
	out := map[string]int{}
	act, _ := v.([][2]any)
	for _, a := range act {
		out[str(a[0])] = integer(a[1])
	}
	return out
}

func s2Merge(ours, mt M, today time.Time) M {
	mtPBs, _ := mt["pbs"].([]M)
	byKey := map[string]M{}
	for _, p := range mtPBs {
		byKey[str(p["mode"])+"/"+str(p["mode2"])] = p
	}
	pbs := []M{}
	for _, p := range ours["pbs"].([]M) {
		var out M
		other := byKey[str(p["mode"])+"/"+str(p["mode2"])]
		switch {
		case p["wpm"] != nil:
			out = clone(p)
			out["src"] = "ST"
		case other != nil && other["wpm"] != nil:
			out = clone(other)
			out["src"] = "MT"
		default:
			out = clone(p)
			out["src"] = ""
		}
		pbs = append(pbs, out)
	}
	oAct, mAct := s2ActMap(ours["activity"]), s2ActMap(mt["activity"])
	act := make([][2]any, 365)
	both := M{}
	days := map[string]int{}
	for i := range act {
		k := s2DayKey(today.AddDate(0, 0, i-364))
		o, m := oAct[k], mAct[k]
		v := o
		if v == 0 {
			v = m
		}
		act[i] = [2]any{k, v}
		if o != 0 || m != 0 {
			both[k] = []int{o, m}
		}
		if v != 0 {
			days[k] = v
		}
	}
	secs := num(ours["seconds"]) + num(mt["seconds"])
	xp := integer(ours["xp"]) + integer(mt["xp"])
	lv, have, need := s2Level(xp)
	name := mt["name"]
	if !truthy(name) {
		name = ours["name"]
	}
	joined := ours["joined"]
	if !truthy(joined) {
		joined = mt["joined"]
	}
	recent, _ := ours["recent"].([]float64)
	if len(recent) == 0 {
		recent, _ = mt["recent"].([]float64)
	}
	if recent == nil {
		recent = []float64{}
	}
	return M{"name": name, "joined": joined,
		"tests":   integer(ours["tests"]) + integer(mt["tests"]),
		"started": integer(ours["started"]) + integer(mt["started"]),
		"seconds": secs, "hours": s2Round(secs/3600, 4), "streak": s2Streak(days, today),
		"max_streak": integer(mt["max_streak"]), "pbs": pbs, "activity": act, "both": both,
		"xp": xp, "level": lv, "level_have": have, "level_need": need, "recent": recent}
}
