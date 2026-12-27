package api_test

import (
	"encoding/json"
	"net/http"
	"testing"
)

type client struct {
	t   *testing.T
	h   http.Handler
	tok string
	id  int
}

func pilot(t *testing.T, h http.Handler, name string) *client {
	tok, id := register(t, h, name, "1234")
	return &client{t, h, tok, int(id)}
}

func anon(t *testing.T, h http.Handler) *client { return &client{t: t, h: h} }

func (c *client) raw(method, url string, body any) (int, []byte) {
	s := ""
	switch b := body.(type) {
	case nil:
	case string:
		s = b
	default:
		j, _ := json.Marshal(b)
		s = string(j)
	}
	var hdr []string
	if c.tok != "" {
		hdr = []string{"Authorization", "Bearer " + c.tok}
	}
	w := call(c.h, method, url, s, hdr...)
	return w.Code, w.Body.Bytes()
}

// do выполняет запрос и ждёт код want.
func (c *client) do(want int, method, url string, body any) any {
	c.t.Helper()
	code, b := c.raw(method, url, body)
	if code != want {
		c.t.Fatalf("%s %s: %d, want %d: %s", method, url, code, want, b)
	}
	var v any
	_ = json.Unmarshal(b, &v)
	return v
}

func (c *client) obj(method, url string, body any) map[string]any {
	c.t.Helper()
	v, ok := c.do(200, method, url, body).(map[string]any)
	if !ok {
		c.t.Fatalf("%s %s: not an object", method, url)
	}
	return v
}

func (c *client) list(method, url string, body any) []any {
	c.t.Helper()
	v, ok := c.do(200, method, url, body).([]any)
	if !ok {
		c.t.Fatalf("%s %s: not a list", method, url)
	}
	return v
}

type J = map[string]any
