package api

import (
	"math"
	"regexp"
	"sort"
	"time"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/store"
)

func init() {
	on("POST", "/api/journal", s2JournalTake)
	on("GET", "/api/journal/days", s2JournalDays)
}

var s2DayRe = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2})?$`)

type s2Event struct {
	at float64
	e  store.StudyEvent
}

func s2Unix(ts float64) time.Time {
	sec, frac := math.Modf(ts)
	return time.Unix(int64(sec), int64(math.Round(frac*1e6))*1000).UTC()
}

func s2ParseEvent(raw any) (s2Event, bool) {
	m, ok := raw.(M)
	if !ok {
		return s2Event{}, false
	}
	f := &s2Form{m: m}
	f.need("id")
	f.need("at")
	f.need("section")
	id := f.str("id", "", 3, 80)
	at := f.float("at", 0)
	if !(at > 946_684_800 && at < 32_503_680_000) {
		f.bad("at")
	}
	day := f.str("day", "", 0, 0)
	if !s2DayRe.MatchString(day) {
		f.bad("day")
	}
	e := store.StudyEvent{
		EventID: id,
		Section: f.str("section", "", 1, 24),
		Lang:    f.str("lang", "", 0, 8),
		Ref:     f.str("ref", "", 0, 400),
	}
	if v := m["ok"]; v != nil {
		b, valid := s2Bool(v)
		if !valid {
			f.bad("ok")
		}
		e.OK = store.Bool(b)
	}
	if m["score"] != nil {
		e.Score = store.Int(f.intIn("score", 0, 0, 100))
	}
	if m["seconds"] != nil {
		s := f.float("seconds", 0)
		if !(s >= 0) {
			f.bad("seconds")
		}
		// Ограничиваем заранее, чтобы огромные значения не переполняли int.
		e.Seconds = store.Float(min(s, 1e9))
	}
	if v := m["run"]; v != nil {
		rm, isMap := v.(M)
		if !isMap {
			return s2Event{}, false
		}
		r := &s2Form{m: rm}
		e.EventID = store.RunID(r.str("mode", "", 0, 32), r.int("chars", 0), r.int("typed", 0), r.int("errors", 0),
			r.float("cpm", 0), r.float("elapsed", 0))
		if r.err != nil {
			return s2Event{}, false
		}
	}
	if f.err != nil {
		return s2Event{}, false
	}
	e.At = s2Unix(at)
	// День ученика может отличаться от UTC только на сутки.
	if day != "" {
		if d, err := time.Parse("2006-01-02", day); err == nil && d.Year() > 0 {
			near := e.At.Truncate(24 * time.Hour)
			if diff := d.Sub(near); diff >= -24*time.Hour && diff <= 24*time.Hour {
				e.Day = day
			}
		}
	}
	return s2Event{at, e}, true
}

func s2JournalTake(c *ctx) (any, error) {
	if _, err := c.me(); err != nil {
		return nil, err
	}
	f, err := s2Body(c)
	if err != nil {
		return nil, err
	}
	f.need("events")
	raws := f.list("events")
	if len(raws) > 500 {
		f.bad("events")
	}
	if f.err != nil {
		return nil, f.err
	}
	events := []s2Event{}
	for _, raw := range raws {
		if e, ok := s2ParseEvent(raw); ok {
			events = append(events, e)
		}
	}
	sort.SliceStable(events, func(i, j int) bool { return events[i].at < events[j].at })
	added := 0
	for _, e := range events {
		ok, err := c.log(e.e)
		if err != nil {
			return nil, err
		}
		added += b2i(ok)
	}
	return M{"taken": len(events), "added": added, "skipped": len(raws) - len(events)}, nil
}

type s2Sums struct{ items, good, seconds int }

func (s *s2Sums) out(k, v string) M {
	return M{k: v, "items": s.items, "good": s.good, "seconds": s.seconds}
}

func s2JournalDays(c *ctx) (any, error) {
	p, err := c.me()
	if err != nil {
		return nil, err
	}
	days, err := c.qr("days", 14, 1, 366)
	if err != nil {
		return nil, err
	}
	lang := c.q("lang")
	if rlen(lang) > 8 {
		return nil, herr(422, "invalid lang")
	}
	now := time.Now()
	since := now.AddDate(0, 0, -(days - 1)).Format("2006-01-02")
	filter, args := "", []any{p.ID, since}
	if lang != "" {
		filter, args = " AND lang=?", append(args, lang)
	}
	rows, err := c.rows(`SELECT day, section, items, good, seconds FROM study_days
		WHERE pilot_id=? AND day>=? AND items>0`+filter+` ORDER BY day, lang, section`, args...)
	if err != nil {
		return nil, err
	}
	var dayKeys, secKeys []string
	byDay, bySec := map[string]*s2Sums{}, map[string]*s2Sums{}
	add := func(box map[string]*s2Sums, keys *[]string, k string, r M) {
		s := box[k]
		if s == nil {
			s = &s2Sums{}
			box[k] = s
			*keys = append(*keys, k)
		}
		s.items += integer(r["items"])
		s.good += integer(r["good"])
		s.seconds += integer(r["seconds"])
	}
	for _, r := range rows {
		add(byDay, &dayKeys, str(r["day"]), r)
		add(bySec, &secKeys, str(r["section"]), r)
	}
	sort.SliceStable(secKeys, func(i, j int) bool { return bySec[secKeys[i]].items > bySec[secKeys[j]].items })
	outDays, outSecs := []M{}, []M{}
	for _, k := range dayKeys {
		outDays = append(outDays, byDay[k].out("day", k))
	}
	for _, k := range secKeys {
		outSecs = append(outSecs, bySec[k].out("section", k))
	}
	crows, err := c.rows(`SELECT client, COUNT(*) AS n FROM study_events WHERE pilot_id=? AND day>=?`+filter+` GROUP BY client`, args...)
	if err != nil {
		return nil, err
	}
	clients := M{}
	for _, r := range crows {
		clients[str(r["client"])] = integer(r["n"])
	}
	return M{"since": since, "today": now.Format("2006-01-02"), "days": outDays, "sections": outSecs, "clients": clients}, nil
}
