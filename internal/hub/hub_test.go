package hub

import (
	"encoding/json"
	"strings"

	"2L1nk/internal/models"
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
	h := New(nil, logg)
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

// queued returns every message waiting in u's outgoing queue as one string.
func queued(u *User) string {
	var all string
	for {
		select {
		case m := <-u.OutGoingMessages:
			all += string(m) + "\n"
		default:
			return all
		}
	}
}

// A room brought back from the DB with no key for its epoch must still ask the
// key creator for one when they come online (else nobody can read or send).
func TestRoomLoadedWithoutKeyAsksCreator(t *testing.T) {
	logg, err := logger.New(logger.Config{Level: "error", SuppressStdout: true})
	if err != nil {
		t.Fatal(err)
	}
	h := New(nil, logg)
	h.SetRoomLoader(func(id string) *LoadedRoom {
		if id != "r1" {
			return nil
		}
		return &LoadedRoom{RoomID: "r1", Name: "g", HostFP: "a", KeyCreatorFP: "k", Epoch: 3, NeedsKey: true,
			Members: []MemberKeyInfo{{FP: "a"}, {FP: "k"}}}
	})
	go h.Run()

	a := testUser("a")
	h.RegisterUser <- a
	// A plain member joining voice loads the room on demand.
	h.InboundMessages <- WSMessageEnvelope{Type: models.VoiceJoined, Payload: json.RawMessage(`{"room_id":"r1"}`), Sender: a}

	k := testUser("k")
	h.RegisterUser <- k
	h.AddToRoom <- AddToRoomRequest{RoomID: "r1", User: k}
	waitHub(h)

	if !strings.Contains(queued(k), `"type":"room_key_rotation"`) {
		t.Fatal("key creator was never asked for the missing room key")
	}
}

// Removing a member who is in voice must take them out of voice and tell the
// others, and the room must still go offline once everyone leaves.
func TestRemovedMemberLeavesVoice(t *testing.T) {
	h := newTestHub(t)
	a, b := testUser("a"), testUser("b")
	h.RegisterUser <- a
	h.RegisterUser <- b
	resp := make(chan string)
	h.RegisterRoom <- CreateRoomRequest{RoomID: "r1", Host: &session.User{PublicKeyFingerprint: "a"}, GroupName: "g", ResponseChan: resp}
	if <-resp == "" {
		t.Fatal("room not created")
	}
	h.JoinRoom <- RoomMembersChangeRequest{RoomID: "r1", UserFP: "b", NewEpoch: 1, NewKeyCreatorFP: "a"}
	h.InboundMessages <- WSMessageEnvelope{Type: models.VoiceJoined, Payload: json.RawMessage(`{"room_id":"r1"}`), Sender: b}
	waitHub(h)
	queued(a)

	h.RemoveFromRoom <- RemoveFromRoomRequest{RoomID: "r1", MemberFP: "b", NewEpoch: 2, NewKeyCreatorFP: "a"}
	waitHub(h)
	if !strings.Contains(queued(a), `"type":"voice_left"`) {
		t.Fatal("others were not told the removed member left voice")
	}

	h.UnregisterUser <- a
	waitHub(h)
	if h.GetRoom("r1") != nil {
		t.Fatal("room stayed online with nobody in it")
	}
}

// Reloading a tab during a call (new connection registers before the old one
// closes) must take the user out of voice, or others keep a ghost participant.
func TestReloadDuringCallLeavesVoice(t *testing.T) {
	h := newTestHub(t)
	a, b := testUser("a"), testUser("b")
	h.RegisterUser <- a
	h.RegisterUser <- b
	resp := make(chan string)
	h.RegisterRoom <- CreateRoomRequest{RoomID: "r1", Host: &session.User{PublicKeyFingerprint: "a"}, GroupName: "g", ResponseChan: resp}
	if <-resp == "" {
		t.Fatal("room not created")
	}
	h.JoinRoom <- RoomMembersChangeRequest{RoomID: "r1", UserFP: "b", NewEpoch: 1, NewKeyCreatorFP: "a"}
	h.InboundMessages <- WSMessageEnvelope{Type: models.VoiceJoined, Payload: json.RawMessage(`{"room_id":"r1"}`), Sender: b}
	waitHub(h)
	queued(a)

	b2 := testUser("b") // reloaded tab
	h.RegisterUser <- b2
	h.UnregisterUser <- b
	waitHub(h)
	if !strings.Contains(queued(a), `"type":"voice_left"`) {
		t.Fatal("others were not told the reloaded user left voice")
	}

	// Rejoining from the new tab must not list the user as already in voice.
	h.InboundMessages <- WSMessageEnvelope{Type: models.VoiceJoined, Payload: json.RawMessage(`{"room_id":"r1"}`), Sender: b2}
	waitHub(h)
	if strings.Contains(queued(b2), `"voice_users":["b"]`) {
		t.Fatal("rejoining user was told they are already in voice")
	}
}

// The key creator connecting to an offline room that still owes a key must
// bring the room back and be asked for the key (the reconnect path in ws.go).
func TestCreatorReconnectLoadsOfflineRoom(t *testing.T) {
	logg, err := logger.New(logger.Config{Level: "error", SuppressStdout: true})
	if err != nil {
		t.Fatal(err)
	}
	h := New(nil, logg)
	h.SetRoomLoader(func(id string) *LoadedRoom {
		return &LoadedRoom{RoomID: id, Name: "g", HostFP: "k", KeyCreatorFP: "k", Epoch: 2, NeedsKey: true,
			Members: []MemberKeyInfo{{FP: "a"}, {FP: "k"}}}
	})
	go h.Run()

	k := testUser("k")
	h.RegisterUser <- k
	h.AddToRoom <- AddToRoomRequest{RoomID: "r1", User: k}
	waitHub(h)

	if h.GetRoom("r1") == nil {
		t.Fatal("room was not brought online")
	}
	if !strings.Contains(queued(k), `"type":"room_key_rotation"`) {
		t.Fatal("key creator was not asked for the owed key")
	}
}

// A key upload for an older epoch must not end the wait for the newer one,
// or nobody is asked again when the key creator drops.
func TestStaleKeyUploadKeepsNewerRotation(t *testing.T) {
	h := newTestHub(t)
	k := testUser("k")
	h.RegisterUser <- k
	h.RegisterRoom <- CreateRoomRequest{RoomID: "r1", Host: &session.User{PublicKeyFingerprint: "k"}, GroupName: "g", ResponseChan: make(chan string, 1)}
	h.JoinRoom <- RoomMembersChangeRequest{RoomID: "r1", UserFP: "m", NewEpoch: 1, NewKeyCreatorFP: "k"}
	h.EpochKeysSubmitted <- EpochKeysSubmittedRequest{RoomID: "r1", Epoch: 0}
	waitHub(h)

	h.mu.RLock()
	defer h.mu.RUnlock()
	if pr := h.Rooms["r1"].PendingRotation; pr == nil || pr.Epoch != 1 {
		t.Fatalf("pending rotation for epoch 1 was cleared by an epoch 0 upload: %+v", pr)
	}
}
