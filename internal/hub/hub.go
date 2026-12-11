package hub

import (
	"sync"

	"2L1nk/internal/logger"
	"2L1nk/internal/models"
	"2L1nk/internal/session"
	"2L1nk/internal/utils"

	"go.uber.org/zap"
)

// RoomLoader fetches a room's persisted state from the DB so the hub can bring
// it back online without holding a direct DB dependency. Returns nil if the
// room does not exist.
type RoomLoader func(roomID string) *LoadedRoom

// LoadedRoom is a snapshot of DB state used to restore a room into the hub.
type LoadedRoom struct {
	RoomID       string
	Name         string
	HostFP       string
	KeyCreatorFP string
	Epoch        int64
	Members      []MemberKeyInfo
}

type Hub struct {
	// mu guards Rooms, Users and the Room fields. Run holds the write lock while
	// handling one request; exported getters called from other goroutines take RLock.
	mu                 sync.RWMutex
	logg               *logger.Logger
	s                  *session.Store
	msgNonceStore      *utils.NonceStore
	loadRoom           RoomLoader
	Rooms              map[string]*Room
	Users              map[string]*User
	Events             chan HubEvent
	Broadcast          chan BroadcastRequest
	InboundMessages    chan WSMessageEnvelope
	RegisterRoom       chan CreateRoomRequest
	RegisterUser       chan *User
	UnregisterUser     chan *User
	JoinRoom           chan RoomMembersChangeRequest
	AddToRoom          chan AddToRoomRequest
	RestoreRoom        chan RestoreRoomRequest
	RemoveFromRoom     chan RemoveFromRoomRequest
	LoadRoomAndDeliver chan LoadRoomAndDeliverRequest
	SendErrorToUser    chan SendErrorRequest
	EpochKeysSubmitted chan EpochKeysSubmittedRequest
	PurgeUserMessages  chan PurgeRequest
	BroadcastToRoom    chan BroadcastToRoomRequest
}

type RoomMembersChangeRequest struct {
	RoomID          string
	UserFP          string
	UserMode        models.UserMode
	UserX25519Key   string // X25519 public key of the joining member
	UserEd25519Key  string // base64-encoded Ed25519 public key of the joining member
	NewEpoch        int64
	NewKeyCreatorFP string
}

type CreateRoomRequest struct {
	Host         *session.User
	GroupName    string
	ResponseChan chan string
}

type Room struct {
	Name              string
	RoomID            string
	Host              *User            // live WS connection; nil when host is offline
	HostFP            string           // always set
	HostName          string           // always set when known
	KeyCreatorFP      string           // fingerprint of current key creator
	Users             map[string]*User // only active WS connections
	Epoch             int64
	MemberPublicKeys  map[string]string          // fingerprint → base64 X25519 public key (all known members)
	MemberEd25519Keys map[string]string          // fingerprint → base64 Ed25519 public key (all known members)
	MemberModes       map[string]models.UserMode // fingerprint → mode (all known members)
	PendingRotation   *PendingRotation           // non-nil while waiting for key creator to submit keys
	VoiceUsers        map[string]struct{}        // FPs of users currently in voice; lazily initialized
}

// SetRoomLoader wires the DB-backed loader used by ensureRoomLoaded. Called
// once at startup from app.New after services are constructed.
func (h *Hub) SetRoomLoader(loader RoomLoader) {
	h.loadRoom = loader
}

func New(s *session.Store, msgNonceStore *utils.NonceStore, logg *logger.Logger) *Hub {
	return &Hub{
		logg:               logg,
		s:                  s,
		msgNonceStore:      msgNonceStore,
		Rooms:              make(map[string]*Room),
		Users:              make(map[string]*User),
		Events:             make(chan HubEvent, 256),
		Broadcast:          make(chan BroadcastRequest),
		InboundMessages:    make(chan WSMessageEnvelope),
		RegisterRoom:       make(chan CreateRoomRequest),
		RegisterUser:       make(chan *User),
		UnregisterUser:     make(chan *User),
		JoinRoom:           make(chan RoomMembersChangeRequest),
		AddToRoom:          make(chan AddToRoomRequest),
		RestoreRoom:        make(chan RestoreRoomRequest),
		RemoveFromRoom:     make(chan RemoveFromRoomRequest),
		LoadRoomAndDeliver: make(chan LoadRoomAndDeliverRequest),
		SendErrorToUser:    make(chan SendErrorRequest),
		EpochKeysSubmitted: make(chan EpochKeysSubmittedRequest),
		PurgeUserMessages:  make(chan PurgeRequest),
		BroadcastToRoom:    make(chan BroadcastToRoomRequest),
	}
}

// emit sends a HubEvent non-blocking. Drops the event if the channel is full
// so the hub's main loop is never stalled by a slow consumer.
func (h *Hub) emit(event HubEvent) {
	select {
	case h.Events <- event:
	default:
		h.logg.Warn("hub event channel full, dropping event", zap.String("type", string(event.Type)))
	}
}

func (h *Hub) Run() {
	for {
		select {
		case req := <-h.RegisterRoom:
			h.mu.Lock()
			h.handleRegisterRoom(req)
			h.mu.Unlock()

		case newUser := <-h.RegisterUser:
			h.mu.Lock()
			h.handleRegisterUser(newUser)
			h.mu.Unlock()

		case user := <-h.UnregisterUser:
			h.mu.Lock()
			h.handleUnregisterUser(user)
			h.mu.Unlock()

		case msg := <-h.InboundMessages:
			h.mu.Lock()
			h.handleInboundMessage(msg)
			h.mu.Unlock()

		case req := <-h.Broadcast:
			h.mu.Lock()
			h.handleBroadcast(req)
			h.mu.Unlock()

		case req := <-h.JoinRoom:
			h.mu.Lock()
			h.handleJoinRoom(req)
			h.mu.Unlock()

		case req := <-h.AddToRoom:
			h.mu.Lock()
			h.handleAddToRoom(req)
			h.mu.Unlock()

		case req := <-h.RestoreRoom:
			h.mu.Lock()
			h.handleRestoreRoom(req)
			h.mu.Unlock()

		case req := <-h.RemoveFromRoom:
			h.mu.Lock()
			h.handleRemoveFromRoom(req)
			h.mu.Unlock()

		case req := <-h.LoadRoomAndDeliver:
			h.mu.Lock()
			h.handleLoadRoomAndDeliver(req)
			h.mu.Unlock()

		case req := <-h.SendErrorToUser:
			h.mu.Lock()
			h.handleSendErrorToUser(req)
			h.mu.Unlock()

		case req := <-h.EpochKeysSubmitted:
			h.mu.Lock()
			h.handleEpochKeysSubmitted(req)
			h.mu.Unlock()

		case req := <-h.PurgeUserMessages:
			h.mu.Lock()
			h.handlePurgeUserMessages(req)
			h.mu.Unlock()

		case req := <-h.BroadcastToRoom:
			h.mu.Lock()
			h.handleBroadcastToRoom(req)
			h.mu.Unlock()
		}
	}
}
