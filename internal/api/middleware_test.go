package api

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"2L1nk/internal/session"
	"2L1nk/internal/utils"

	"github.com/labstack/echo/v4"
)

// The middleware must accept a correctly signed request once, and reject a replay,
// a signature made for another path, and a changed body.
func TestAuthMiddleware(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	store := session.NewStore()
	store.Add(&session.User{SessionID: "s1", PublicKey: pub})

	e := echo.New()
	g := e.Group("/api", AuthMiddleware(store, utils.NewNonceStore(time.Minute)))
	ok := func(c echo.Context) error { return c.NoContent(http.StatusOK) }
	g.POST("/a", ok)
	g.POST("/b", ok)

	type signed struct{ ts, nonce, sig string }
	sign := func(path, body string) signed {
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		nonce := strconv.FormatInt(time.Now().UnixNano(), 10)
		canonical := utils.HTTPCanonical(http.MethodPost, path, ts, utils.HashBodyHex([]byte(body)), nonce)
		return signed{ts, nonce, base64.StdEncoding.EncodeToString(ed25519.Sign(priv, []byte(canonical)))}
	}
	send := func(path, body string, s signed) int {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req.Header.Set("Chat-Session-ID", "s1")
		req.Header.Set("Chat-Timestamp", s.ts)
		req.Header.Set("Chat-Nonce", s.nonce)
		req.Header.Set("Chat-Signature", s.sig)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		return rec.Code
	}

	good := sign("/api/a", `{"x":1}`)
	if code := send("/api/a", `{"x":1}`, good); code != http.StatusOK {
		t.Fatalf("signed request: got %d, want 200", code)
	}
	if code := send("/api/a", `{"x":1}`, good); code != http.StatusUnauthorized {
		t.Fatalf("replayed request: got %d, want 401", code)
	}
	if code := send("/api/b", `{"x":1}`, sign("/api/a", `{"x":1}`)); code != http.StatusUnauthorized {
		t.Fatalf("signature for another path: got %d, want 401", code)
	}
	if code := send("/api/a", `{"x":2}`, sign("/api/a", `{"x":1}`)); code != http.StatusUnauthorized {
		t.Fatalf("changed body: got %d, want 401", code)
	}
}
