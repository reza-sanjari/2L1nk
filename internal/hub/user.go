package hub

import (
	"2L1nk/internal/logger"
	"2L1nk/internal/models"
	"crypto/ed25519"
	"encoding/json"
	"time"

	"github.com/gorilla/websocket"
	"go.uber.org/zap"
	"golang.org/x/time/rate"
)

type User struct {
	logg             *logger.Logger
	Fingerprint      string            `json:"fingerprint"`
	Username         string            `json:"username"`
	X25519PublicKey  string            // base64-encoded X25519 public key
	Ed25519PublicKey ed25519.PublicKey // raw 32-byte Ed25519 public key (used for per-message signature verification)
	OutGoingMessages chan []byte
	Websocket        *websocket.Conn
	Mode             models.UserMode
	msgLimiter       *rate.Limiter // chat messages
	sigLimiter       *rate.Limiter // WebRTC signals and voice join/leave
}

// Keepalive: the server pings every pingPeriod; a client that sends nothing
// (not even a pong) for pongWait is treated as gone. Writes give up after writeWait.
const (
	writeWait  = 10 * time.Second
	pongWait   = 60 * time.Second
	pingPeriod = 50 * time.Second
)

func (u *User) ReadPump(inbound chan<- WSMessageEnvelope) error {
	_ = u.Websocket.SetReadDeadline(time.Now().Add(pongWait))
	u.Websocket.SetPongHandler(func(string) error {
		return u.Websocket.SetReadDeadline(time.Now().Add(pongWait))
	})
	for {
		//u.logg.Debug("read pump called for user", zap.String("username", u.Username), zap.String("fingerprint", u.Fingerprint))
		_, message, err := u.Websocket.ReadMessage()
		if err != nil {
			if websocket.IsCloseError(err, websocket.CloseNormalClosure, websocket.CloseGoingAway) {
				u.logg.Debug("websocket closed gracefully", zap.String("username", u.Username), zap.String("fingerprint", u.Fingerprint))
				return nil
			}
			u.logg.Warn("websocket closed unexpectedly", zap.Error(err))
			return err
		}

		var envelope WSMessageEnvelope
		if err := json.Unmarshal(message, &envelope); err != nil {
			u.logg.Error(
				"failed to unmarshal websocket message",
				zap.Error(err),
				zap.Int("messageBytes", len(message)),
			)
			return err
		}

		envelope.Sender = u
		inbound <- envelope
	}
}

// WritePump is the only writer on the connection (gorilla allows one).
func (u *User) WritePump() error {
	ticker := time.NewTicker(pingPeriod)
	defer ticker.Stop()
	for {
		select {
		case msg, ok := <-u.OutGoingMessages:
			if !ok {
				return nil
			}
			_ = u.Websocket.SetWriteDeadline(time.Now().Add(writeWait))
			if err := u.Websocket.WriteMessage(websocket.TextMessage, msg); err != nil {
				return err
			}
		case <-ticker.C:
			if err := u.Websocket.WriteControl(websocket.PingMessage, nil, time.Now().Add(writeWait)); err != nil {
				return err
			}
		}
	}
}

func NewUser(fingerprint string, username string, x25519PublicKey string, ed25519PublicKey ed25519.PublicKey, websocket *websocket.Conn, mode models.UserMode, logg *logger.Logger) *User {
	return &User{
		logg:             logg,
		Fingerprint:      fingerprint,
		Username:         username,
		X25519PublicKey:  x25519PublicKey,
		Ed25519PublicKey: ed25519PublicKey,
		OutGoingMessages: make(chan []byte, 256),
		Websocket:        websocket,
		Mode:             mode,
		msgLimiter:       rate.NewLimiter(1, 5),    // 1 message/second sustained, burst of 5
		sigLimiter:       rate.NewLimiter(20, 100), // ICE candidates come in bursts when a call starts
	}
}
