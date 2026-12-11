package utils

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestVerifySignedRequest(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(nil)
	otherPub, _, _ := ed25519.GenerateKey(nil)
	now := strconv.FormatInt(time.Now().Unix(), 10)
	old := strconv.FormatInt(time.Now().Add(-time.Minute).Unix(), 10)
	canon := HTTPCanonical("POST", "/api/rooms", now, HashBodyHex([]byte("{}")), "n1")
	sign := func(c string) string { return base64.StdEncoding.EncodeToString(ed25519.Sign(priv, []byte(c))) }
	sig := sign(canon)
	// reencode flips the unused low bits of the last data character: same bytes, different string.
	reencode := func(s string) string {
		const alpha = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
		b := []byte(s)
		i := len(b) - 3 // 64-byte signature ends in "X=="
		b[i] = alpha[strings.IndexByte(alpha, b[i])^1]
		return string(b)
	}
	ns := NewNonceStore(time.Minute)
	const w = 30 * time.Second

	if err := VerifySignedRequest(pub, canon, now, sig, sig, w, ns); err != nil {
		t.Fatalf("valid request rejected: %v", err)
	}
	cases := []struct {
		name           string
		pub            ed25519.PublicKey
		canon, ts, sig string
		want           error
	}{
		{"replay", pub, canon, now, sig, ErrAuthReplay},
		{"replay with re-encoded signature", pub, canon, now, reencode(sig), ErrAuthSignature},
		{"replay with newline in signature", pub, canon, now, sig[:10] + "\n" + sig[10:], ErrAuthSignature},
		{"expired", pub, HTTPCanonical("POST", "/api/rooms", old, "", "n2"), old, sign(HTTPCanonical("POST", "/api/rooms", old, "", "n2")), ErrAuthWindow},
		{"bad timestamp", pub, canon, "abc", sign(canon + "x"), ErrAuthTimestamp},
		{"wrong key", otherPub, canon, now, sign(canon + "1"), ErrAuthSignature},
		{"tampered path", pub, HTTPCanonical("POST", "/api/users", now, "", "n3"), now, sign(HTTPCanonical("POST", "/api/rooms", now, "", "n3")), ErrAuthSignature},
		{"missing signature", pub, canon, now, "", ErrAuthMissing},
	}
	for _, c := range cases {
		if err := VerifySignedRequest(c.pub, c.canon, c.ts, c.sig, c.sig, w, ns); !errors.Is(err, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, err, c.want)
		}
	}
}
