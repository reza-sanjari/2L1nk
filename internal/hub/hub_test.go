package hub

import (
	"testing"
	"time"

	"2L1nk/internal/logger"
	"2L1nk/internal/session"
)

func newTestHub(t *testing.T) *Hub {
	t.Helper()
	logg, err := logger.New(logger.Config{Level: "error", SuppressStdout: true})
	if err != nil {
		t.Fatal(err)
	}
	h := New(nil, nil, logg)
	go h.Run()
	return h
}

// waitHub waits until the hub has finished every request sent before it: Run handles
// requests one at a time, so a no-op round trip means the previous one is done.
func waitHub(h *Hub) {
	h.BroadcastToRoom <- BroadcastToRoomRequest{RoomID: "none"}
	h.BroadcastToRoom <- BroadcastToRoomRequest{RoomID: "none"}
}

func testUser(fp string) *User {
	return NewUser(fp, "alice", "", nil, nil, 0, nil)
}

// A second connection for the same fingerprint must survive the first one closing,
// the old connection's outgoing channel must be closed, and a full queue must not
// block the hub.
func TestDuplicateConnectionAndSlowClient(t *testing.T) {
	h := newTestHub(t)

	a := testUser("fp1")
	h.RegisterUser <- a
	resp := make(chan string)
	h.RegisterRoom <- CreateRoomRequest{RoomID: "r1", Host: &session.User{PublicKeyFingerprint: "fp1"}, GroupName: "g", ResponseChan: resp}
	roomID := <-resp
	if roomID == "" {
		t.Fatal("room not created")
	}

	b := testUser("fp1") // second tab, not yet re-slotted into the room
	h.RegisterUser <- b
	h.UnregisterUser <- a
	waitHub(h)

	if got := h.GetOnlineUser("fp1"); got != b {
		t.Fatalf("online user = %p, want new connection %p", got, b)
	}
	room := h.GetRoom(roomID)
	if room == nil || len(room.Users) != 1 {
		t.Fatalf("room should stay online with the new connection, got %+v", room)
	}
	// Drain what was queued for a, then the channel must be closed.
	for closed := false; !closed; {
		select {
		case _, ok := <-a.OutGoingMessages:
			closed = !ok
		case <-time.After(time.Second):
			t.Fatal("old connection's outgoing channel was never closed (WritePump leak)")
		}
	}

	// Fill b's queue; a room broadcast must drop for b instead of blocking the hub.
	for len(b.OutGoingMessages) < cap(b.OutGoingMessages) {
		b.OutGoingMessages <- []byte("x")
	}
	done := make(chan struct{})
	go func() {
		h.BroadcastToRoom <- BroadcastToRoomRequest{RoomID: roomID, Data: []byte("y")}
		h.UnregisterUser <- b // only processed if the hub is still running
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("hub blocked on a full client queue")
	}
	waitHub(h)
	if h.IsUserOnline("fp1") {
		t.Fatal("user should be offline after last connection closed")
	}
}

// Closing the newer of two tabs must leave the older tab online and in its rooms.
func TestClosingNewerTabKeepsOlderTab(t *testing.T) {
	h := newTestHub(t)

	a := testUser("fp1")
	h.RegisterUser <- a
	resp := make(chan string)
	h.RegisterRoom <- CreateRoomRequest{RoomID: "r1", Host: &session.User{PublicKeyFingerprint: "fp1"}, GroupName: "g", ResponseChan: resp}
	if <-resp == "" {
		t.Fatal("room not created")
	}

	b := testUser("fp1")
	h.RegisterUser <- b
	h.AddToRoom <- AddToRoomRequest{RoomID: "r1", User: b}
	h.UnregisterUser <- b
	waitHub(h)

	if got := h.GetOnlineUser("fp1"); got != a {
		t.Fatalf("online user = %p, want older tab %p", got, a)
	}
	if room := h.GetRoom("r1"); room == nil || len(room.Users) != 1 {
		t.Fatalf("room should stay online with the older tab, got %+v", room)
	}

	h.UnregisterUser <- a
	waitHub(h)
	if h.IsUserOnline("fp1") || h.GetRoom("r1") != nil {
		t.Fatal("user and room should be offline after the last tab closed")
	}
}
