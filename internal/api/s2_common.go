package api

import (
	"database/sql"
	"encoding/json"
	"io"
	"math"
	"strconv"
	"strings"
)

// s2Form проверяет поля тела запроса в духе pydantic и запоминает первую ошибку.
type s2Form struct {
	m   M
	err error
}

func s2Body(c *ctx) (*s2Form, error) {
	defer c.r.Body.Close()
	var v any
	err := json.NewDecoder(c.r.Body).Decode(&v)
	if err == io.EOF {
		return nil, herr(422, "body required")
	}
	if err != nil {
		return nil, herr(422, "invalid json")
	}
	m, ok := v.(M)
	if !ok {
		return nil, herr(422, "invalid body")
	}
	return &s2Form{m: m}, nil
}

func (f *s2Form) bad(k string) {
	if f.err == nil {
		f.err = herr(422, "invalid "+k)
	}
}

func (f *s2Form) has(k string) bool {
	_, ok := f.m[k]
	return ok
}

func (f *s2Form) need(k string) {
	if !f.has(k) {
		f.bad(k)
	}
}

func (f *s2Form) str(k, def string, lo, hi int) string {
	v, ok := f.m[k]
	if !ok {
		return def
	}
	s, isStr := v.(string)
	if !isStr {
		f.bad(k)
		return def
	}
	if n := rlen(s); n < lo || hi > 0 && n > hi {
		f.bad(k)
	}
	return s
}

func s2Float(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case bool:
		return num(x), true
	case string:
		n, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return n, err == nil
	}
	return 0, false
}

func s2Int(v any) (int, bool) {
	if s, ok := v.(string); ok {
		s = strings.TrimSpace(s)
		if n, err := strconv.Atoi(s); err == nil {
			return n, true
		}
		v = s
	}
	n, ok := s2Float(v)
	if !ok || n != math.Trunc(n) || math.Abs(n) > 1<<53 {
		return 0, false
	}
	return int(n), true
}

func s2Bool(v any) (bool, bool) {
	switch x := v.(type) {
	case bool:
		return x, true
	case float64:
		if x == 0 || x == 1 {
			return x == 1, true
		}
	case string:
		switch strings.ToLower(x) {
		case "1", "true", "yes", "on", "t", "y":
			return true, true
		case "0", "false", "no", "off", "f", "n":
			return false, true
		}
	}
	return false, false
}

func (f *s2Form) float(k string, def float64) float64 {
	v, ok := f.m[k]
	if !ok {
		return def
	}
	n, valid := s2Float(v)
	if !valid {
		f.bad(k)
		return def
	}
	return n
}

func (f *s2Form) floatIn(k string, def, lo, hi float64) float64 {
	n := f.float(k, def)
	if !(n >= lo && n <= hi) {
		f.bad(k)
	}
	return n
}

func (f *s2Form) int(k string, def int) int {
	v, ok := f.m[k]
	if !ok {
		return def
	}
	n, valid := s2Int(v)
	if !valid {
		f.bad(k)
		return def
	}
	return n
}

func (f *s2Form) intIn(k string, def, lo, hi int) int {
	n := f.int(k, def)
	if n < lo || n > hi {
		f.bad(k)
	}
	return n
}

func (f *s2Form) dict(k string) M {
	v, ok := f.m[k]
	if !ok {
		return M{}
	}
	m, isMap := v.(M)
	if !isMap {
		f.bad(k)
		return M{}
	}
	return m
}

func (f *s2Form) list(k string) []any {
	v, ok := f.m[k]
	if !ok {
		return []any{}
	}
	l, isList := v.([]any)
	if !isList {
		f.bad(k)
		return []any{}
	}
	return l
}

func (f *s2Form) keyStats(k string) map[string][]int {
	out := map[string][]int{}
	for key, v := range f.dict(k) {
		l, ok := v.([]any)
		if !ok {
			f.bad(k)
			continue
		}
		pair := make([]int, 0, len(l))
		for _, x := range l {
			n, valid := s2Int(x)
			if !valid {
				f.bad(k)
			}
			pair = append(pair, n)
		}
		out[key] = pair
	}
	return out
}

func s2QueryBool(c *ctx, k string) (bool, error) {
	vs, ok := c.r.URL.Query()[k]
	if !ok || len(vs) == 0 {
		return false, nil
	}
	b, valid := s2Bool(vs[len(vs)-1])
	if !valid {
		return false, herr(422, "invalid "+k)
	}
	return b, nil
}

func s2QueryInt(c *ctx, k string, def int) (int, error) {
	vs, ok := c.r.URL.Query()[k]
	if !ok || len(vs) == 0 {
		return def, nil
	}
	n, err := strconv.Atoi(strings.TrimSpace(vs[len(vs)-1]))
	if err != nil {
		return 0, herr(422, "invalid "+k)
	}
	return n, nil
}

// s2Round округляет как round() в Python.
func s2Round(v float64, n int) float64 {
	if math.IsInf(v, 0) || math.IsNaN(v) {
		return v
	}
	r, _ := strconv.ParseFloat(strconv.FormatFloat(v, 'f', n, 64), 64)
	return r
}

func s2RoundInt(v float64) int { return int(math.RoundToEven(v)) }

func s2Tx(c *ctx, fn func(tx *sql.Tx) error) error {
	tx, err := c.db().BeginTx(c, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func s2AddXP(c *ctx, tx *sql.Tx, pid int64, n int) (int, error) {
	var xp int
	err := tx.QueryRowContext(c, `UPDATE pilots SET xp=COALESCE(xp,0)+? WHERE id=? RETURNING xp`, n, pid).Scan(&xp)
	return xp, err
}
