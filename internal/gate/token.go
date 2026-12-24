package gate

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// pilotOf — номер пилота из подписанного токена (cookie сайта или Bearer), 0 — гость.
// Отозван ли токен, решает Python; здесь он нужен, чтобы выбрать процесс, очередь и счётчики.
func pilotOf(r *http.Request, secret []byte, now time.Time) int64 {
	if c, err := r.Cookie("st_token"); err == nil {
		if id := verify(c.Value, secret, now); id != 0 {
			return id
		}
	}
	if t, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
		return verify(strings.TrimSpace(t), secret, now)
	}
	return 0
}

func verify(token string, secret []byte, now time.Time) int64 {
	body, sign, ok := cutLast(token, ".")
	if !ok || len(token) > 4096 {
		return 0
	}
	head, claims, ok := strings.Cut(body, ".")
	if !ok {
		return 0
	}
	got, err := base64.RawURLEncoding.DecodeString(sign)
	if err != nil {
		return 0
	}
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(body))
	if !hmac.Equal(got, mac.Sum(nil)) {
		return 0
	}
	var h struct{ Alg string }
	var c struct {
		Sub string
		Exp float64
	}
	if !decode(head, &h) || h.Alg != "HS256" || !decode(claims, &c) || float64(now.Unix()) >= c.Exp {
		return 0
	}
	id, err := strconv.ParseInt(c.Sub, 10, 64)
	if err != nil || id < 1 {
		return 0
	}
	return id
}

func decode(part string, to any) bool {
	b, err := base64.RawURLEncoding.DecodeString(part)
	return err == nil && json.Unmarshal(b, to) == nil
}

func cutLast(s, sep string) (string, string, bool) {
	i := strings.LastIndex(s, sep)
	if i < 0 {
		return "", "", false
	}
	return s[:i], s[i+len(sep):], true
}
