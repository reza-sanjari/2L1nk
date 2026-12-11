package handlers

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"

	"2L1nk/internal/db"
	"2L1nk/internal/hub"
	infradb "2L1nk/internal/infrastructure/db"
	"2L1nk/internal/logger"
	"2L1nk/internal/service"
	"2L1nk/internal/session"

	"github.com/labstack/echo/v4"
)

// Every member add must move the room to a new epoch: ten adds at once end at
// epoch 10 with all ten members, never two adds sharing one epoch.
func TestConcurrentAddsGetDistinctEpochs(t *testing.T) {
	handler, userRepo, roomSvc := newTestHandler(t)

	addUser := func(fp string) {
		if err := userRepo.Create(&infradb.UserRecord{Fingerprint: fp, PublicKey: "pk", X25519PublicKey: "xk", Username: fp, Mode: 1}); err != nil {
			t.Fatal(err)
		}
	}
	addUser("host")
	if err := roomSvc.CreateRoom(hub.RoomCreatedPayload{RoomID: "r1", Name: "g", CreatorFP: "host", CreatorMode: 1}); err != nil {
		t.Fatal(err)
	}

	const n = 10
	for i := range n {
		addUser(fmt.Sprintf("m%02d", i))
	}
	e := echo.New()
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := httptest.NewRecorder()
			c := e.NewContext(httptest.NewRequest(http.MethodPost, "/", nil), rec)
			c.SetParamNames("room_id", "user_fp")
			c.SetParamValues("r1", fmt.Sprintf("m%02d", i))
			c.Set("user", &session.User{PublicKeyFingerprint: "host"})
			if err := handler.AddUsersToRoom(c); err != nil || rec.Code != http.StatusCreated {
				t.Errorf("add m%02d: code %d, err %v", i, rec.Code, err)
			}
		}()
	}
	wg.Wait()

	room, err := roomSvc.GetRoomByID("r1")
	if err != nil {
		t.Fatal(err)
	}
	if room.CurrentEpoch != n {
		t.Fatalf("epoch = %d after %d adds, want %d", room.CurrentEpoch, n, n)
	}
	members, err := roomSvc.GetRoomMembers("r1")
	if err != nil {
		t.Fatal(err)
	}
	if len(members) != n+1 {
		t.Fatalf("members = %d, want %d", len(members), n+1)
	}
}

// newTestHandler wires a Handler to a fresh temporary DB and a running hub.
func newTestHandler(t *testing.T) (*Handler, *infradb.UserRepository, *service.RoomService) {
	t.Helper()
	logg, err := logger.New(logger.Config{Level: "error", SuppressStdout: true})
	if err != nil {
		t.Fatal(err)
	}
	database, err := db.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })

	userRepo := infradb.NewUserRepository(database)
	roomSvc := service.NewRoomService(infradb.NewRoomRepository(database), logg)
	services := service.NewContainer(nil,
		service.NewGateService(nil, nil, userRepo, logg),
		roomSvc,
		service.NewMessageService(infradb.NewMessageRepository(database), logg))
	h := hub.New(nil, nil, logg)
	go h.Run()
	return NewHandler(services, h, nil, logg, nil), userRepo, roomSvc
}
