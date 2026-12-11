package app

import (
	"path/filepath"
	"testing"
	"time"

	"2L1nk/internal/db"
	"2L1nk/internal/hub"
	infradb "2L1nk/internal/infrastructure/db"
	"2L1nk/internal/logger"
	"2L1nk/internal/service"
)

// A key-creator event from the hub that lands after a member change moved the
// room to a newer epoch must not roll the epoch back.
func TestLateRotationEventKeepsNewerEpoch(t *testing.T) {
	logg, err := logger.New(logger.Config{Level: "error", SuppressStdout: true})
	if err != nil {
		t.Fatal(err)
	}
	database, err := db.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	if err := infradb.NewUserRepository(database).Create(&infradb.UserRecord{Fingerprint: "k", Username: "k", Mode: 1}); err != nil {
		t.Fatal(err)
	}
	roomSvc := service.NewRoomService(infradb.NewRoomRepository(database), logg)
	if err := roomSvc.CreateRoom(hub.RoomCreatedPayload{RoomID: "r1", Name: "g", CreatorFP: "k"}); err != nil {
		t.Fatal(err)
	}
	// A member add already moved the DB to epoch 6 with creator "k".
	if err := roomSvc.UpdateEpochAndKeyCreator("r1", 6, "k"); err != nil {
		t.Fatal(err)
	}

	h := hub.New(nil, nil, logg)
	startEventConsumer(h, nil, roomSvc, nil, logg)
	// Late event from a disconnect handled at epoch 5.
	h.Events <- hub.HubEvent{Type: hub.HubEventKeyRotationTriggered, Payload: hub.KeyRotationTriggeredPayload{RoomID: "r1", Epoch: 5, KeyCreatorFP: "x"}}
	// Events run in order, so once this host change is visible the rotation event is done.
	h.Events <- hub.HubEvent{Type: hub.HubEventHostTransferred, Payload: hub.HostTransferredPayload{RoomID: "r1", NewHostFP: "done"}}
	for deadline := time.Now().Add(2 * time.Second); ; {
		room, err := roomSvc.GetRoomByID("r1")
		if err != nil {
			t.Fatal(err)
		}
		if room.HostFP == "done" {
			if room.CurrentEpoch != 6 || room.KeyCreatorFP != "k" {
				t.Fatalf("late event changed the room: epoch %d, creator %q; want 6, \"k\"", room.CurrentEpoch, room.KeyCreatorFP)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("event consumer never processed the events")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
