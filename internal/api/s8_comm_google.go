package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// commGoogle возвращает перевод и язык оригинала.
var commGoogle = func(cx context.Context, text, dst string) (string, string, error) {
	body := strings.NewReader(url.Values{"q": {text}}.Encode())
	req, err := http.NewRequestWithContext(cx, "POST", "https://translate.googleapis.com/translate_a/single?client=gtx&dt=t&sl=auto&tl="+dst, body)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "Mozilla/5.0")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", errors.New(resp.Status)
	}
	var data []any
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&data); err != nil {
		return "", "", err
	}
	out, lang := "", ""
	if len(data) > 0 {
		for _, p := range arr(data[0]) {
			if x := arr(p); len(x) > 0 {
				out += str(x[0])
			}
		}
	}
	if len(data) > 2 {
		lang = strings.ToLower(cut(str(data[2]), 2))
	}
	if out = strings.TrimSpace(out); out == "" {
		return "", "", errors.New("empty")
	}
	return out, lang, nil
}
