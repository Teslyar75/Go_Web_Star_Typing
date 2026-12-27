// Package authjwt — JWT и PIN, совместимые с Python-бэкендом Wed_Star_Typing_Version.
package authjwt

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
	"golang.org/x/crypto/pbkdf2"
)

const (
	Alg           = "HS256"
	TTLHours      = 72
	Cookie        = "st_token"
	BcryptCost    = 10
	DesktopPrefix = "pbkdf2_sha256$"
)

type Claims struct {
	PilotID int64
	Epoch   int
	SID     string
	Exp     time.Time
}

func MakeToken(secret []byte, pilotID int64, epoch int, sid string, now time.Time) (string, error) {
	ttl := time.Duration(TTLHours) * time.Hour
	if sid != "" {
		ttl = 90 * 24 * time.Hour
	}
	exp := now.Add(ttl).Unix()
	head := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	payload := map[string]any{"sub": strconv.FormatInt(pilotID, 10), "ep": epoch, "exp": exp}
	if sid != "" {
		payload["sid"] = sid
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	body := head + "." + base64.RawURLEncoding.EncodeToString(raw)
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(body))
	return body + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil)), nil
}

func Parse(token string, secret []byte, now time.Time) (Claims, bool) {
	body, sign, ok := cutLast(token, ".")
	if !ok || len(token) > 4096 {
		return Claims{}, false
	}
	head, claimsPart, ok := strings.Cut(body, ".")
	if !ok {
		return Claims{}, false
	}
	got, err := base64.RawURLEncoding.DecodeString(sign)
	if err != nil {
		return Claims{}, false
	}
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(body))
	if !hmac.Equal(got, mac.Sum(nil)) {
		return Claims{}, false
	}
	var h struct{ Alg string }
	var c struct {
		Sub string  `json:"sub"`
		Exp float64 `json:"exp"`
		Ep  int     `json:"ep"`
		SID string  `json:"sid"`
	}
	if !decode(head, &h) || h.Alg != Alg || !decode(claimsPart, &c) || float64(now.Unix()) >= c.Exp {
		return Claims{}, false
	}
	id, err := strconv.ParseInt(c.Sub, 10, 64)
	if err != nil || id < 1 {
		return Claims{}, false
	}
	return Claims{PilotID: id, Epoch: c.Ep, SID: c.SID, Exp: time.Unix(int64(c.Exp), 0)}, true
}

func HashPIN(pin string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(pin), BcryptCost)
	return string(b), err
}

func VerifyPIN(pin, hashed string) bool {
	if hashed == "" {
		return pin == ""
	}
	if strings.HasPrefix(hashed, DesktopPrefix) {
		return verifyDesktop(pin, hashed)
	}
	return bcrypt.CompareHashAndPassword([]byte(hashed), []byte(pin)) == nil
}

func DesktopHash(iter int, saltHex, hashHex string) string {
	return fmt.Sprintf("%s%d$%s$%s", DesktopPrefix, iter, saltHex, hashHex)
}

func MakeDesktopHash(pin string, iterations int) (string, error) {
	if iterations <= 0 {
		iterations = 200_000
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	dk := pbkdf2.Key([]byte(pin), salt, iterations, 32, sha256.New)
	return DesktopHash(iterations, hex.EncodeToString(salt), hex.EncodeToString(dk)), nil
}

func verifyDesktop(pin, hashed string) bool {
	parts := strings.Split(hashed, "$")
	if len(parts) != 4 {
		return false
	}
	iter, err := strconv.Atoi(parts[1])
	if err != nil || iter <= 0 {
		return false
	}
	salt, err := hex.DecodeString(parts[2])
	if err != nil {
		return false
	}
	want, err := hex.DecodeString(parts[3])
	if err != nil {
		return false
	}
	got := pbkdf2.Key([]byte(pin), salt, iter, len(want), sha256.New)
	return hmac.Equal(got, want)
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
