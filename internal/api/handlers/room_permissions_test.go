package handlers

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"2L1nk/internal/hub"
	infradb "2L1nk/internal/infrastructure/db"
	"2L1nk/internal/session"

	"github.com/labstack/echo/v4"
)

// Only the host may remove others, anyone may leave (a leaving host hands over
// to a remaining member), only the key creator may
// upload keys and only for the current epoch, and the last member leaving
// deletes the room.
func TestRoomPermissions(t *testing.T) {
	handler, userRepo, roomSvc := newTestHandler(t)
	for _, fp := range []string{"host", "m1", "m2"} {
		if err := userRepo.Create(&infradb.UserRecord{Fingerprint: fp, PublicKey: "pk", X25519PublicKey: "xk", Username: fp, Mode: 1}); err != nil {
			t.Fatal(err)
		}
	}
	if err := roomSvc.CreateRoom(hub.RoomCreatedPayload{RoomID: "r1", Name: "g", CreatorFP: "host", CreatorMode: 1}); err != nil {
		t.Fatal(err)
	}
	for _, fp := range []string{"m1", "m2"} {
		if err := roomSvc.AddMemberDirect("r1", fp, 0); err != nil {
			t.Fatal(err)
		}
	}

	e := echo.New()
	call := func(fn echo.HandlerFunc, callerFP, memberFP, body string) int {
		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
		rec := httptest.NewRecorder()
		c := e.NewContext(req, rec)
		c.SetParamNames("room_id", "user_fp")
		c.SetParamValues("r1", memberFP)
		c.Set("user", &session.User{PublicKeyFingerprint: callerFP})
		if err := fn(c); err != nil {
			t.Fatal(err)
		}
		return rec.Code
	}
	keys := func(epoch string) string {
		return `{"epoch":` + epoch + `,"keys":[{"recipient_fp":"m1","encrypted_key":"AA=="}]}`
	}

	type step struct {
		name     string
		fn       echo.HandlerFunc
		caller   string
		member   string
		body     string
		wantCode int
	}
	steps := []step{
		{"non-host removes other", handler.RemoveUserFromRoom, "m1", "m2", "", http.StatusForbidden},
		{"non-creator uploads keys", handler.SubmitEpochKeys, "m1", "", keys("0"), http.StatusForbidden},
		{"creator uploads wrong epoch", handler.SubmitEpochKeys, "host", "", keys("7"), http.StatusConflict},
		{"creator uploads current epoch", handler.SubmitEpochKeys, "host", "", keys("0"), http.StatusOK},
		{"creator uploads same epoch again", handler.SubmitEpochKeys, "host", "", keys("0"), http.StatusConflict},
		{"member leaves", handler.RemoveUserFromRoom, "m2", "m2", "", http.StatusOK},
		{"host leaves, m1 stays", handler.RemoveUserFromRoom, "host", "host", "", http.StatusOK},
	}
	run := func(steps []step) {
		for _, s := range steps {
			if got := call(s.fn, s.caller, s.member, s.body); got != s.wantCode {
				t.Fatalf("%s: code %d, want %d", s.name, got, s.wantCode)
			}
		}
	}
	run(steps)
	if room, err := roomSvc.GetRoomByID("r1"); err != nil || room == nil || room.HostFP != "m1" {
		t.Fatalf("m1 should be host after the host left, got %+v (err %v)", room, err)
	}
	run([]step{{"last member leaves", handler.RemoveUserFromRoom, "m1", "m1", "", http.StatusOK}})
	if room, err := roomSvc.GetRoomByID("r1"); err != nil || room != nil {
		t.Fatalf("room should be deleted after the last member left, got %+v (err %v)", room, err)
	}
}
