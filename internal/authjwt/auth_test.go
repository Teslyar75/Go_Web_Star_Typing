package authjwt

import (
	"testing"
	"time"
)

func TestTokenRoundTrip(t *testing.T) {
	secret := []byte("01234567890123456789012345678901")
	now := time.Now()
	tok, err := MakeToken(secret, 42, 3, "", now)
	if err != nil {
		t.Fatal(err)
	}
	c, ok := Parse(tok, secret, now)
	if !ok || c.PilotID != 42 || c.Epoch != 3 {
		t.Fatalf("%+v %v", c, ok)
	}
	if _, ok := Parse(tok, secret, now.Add(100*time.Hour)); ok {
		t.Fatal("expired accepted")
	}
}

func TestPINBcryptAndDesktop(t *testing.T) {
	h, err := HashPIN("secret1")
	if err != nil || !VerifyPIN("secret1", h) || VerifyPIN("nope", h) {
		t.Fatal(h, err)
	}
	dh, err := MakeDesktopHash("1984", 1000)
	if err != nil || !VerifyPIN("1984", dh) || VerifyPIN("0000", dh) {
		t.Fatal(dh, err)
	}
	if !VerifyPIN("", "") || VerifyPIN("x", "") {
		t.Fatal("empty pin rules")
	}
}
