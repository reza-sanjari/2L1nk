package service

import (
	"2L1nk/internal/hub"
	infradb "2L1nk/internal/infrastructure/db"
	"2L1nk/internal/logger"
	"2L1nk/internal/models"
)

type RoomRepository interface {
	Create(room *infradb.RoomRecord) error
	GetByID(roomID string) (*infradb.RoomRecord, error)
	GetRoomsByMember(fp string) ([]*infradb.RoomRecord, error)
	AddMember(roomID, memberFP string, joinedAt int64) error
	GetMembersOfRoom(roomID string) ([]string, error)
	GetMembersWithPublicKeys(roomID string) ([]infradb.MemberKeyInfo, error)
	GetRoomMembersWithDetails(roomID string) ([]infradb.MemberDetailInfo, error)
	RemoveMember(roomID, memberFP string) error
	Delete(roomID string) error
	UpdateHostFP(roomID, newHostFP string) error
	UpdateEpochAndKeyCreator(roomID string, epoch int64, keyCreatorFP string) error
	SetKeyCreatorAtEpoch(roomID string, epoch int64, keyCreatorFP string) error
	StoreKeySlots(slots []infradb.KeySlotRecord) error
	GetKeySlotsByRoomAndRecipient(roomID, recipientFP string, limit, offset int) ([]infradb.KeySlotRecord, error)
	HasKeySlots(roomID string, epoch int64) (bool, error)
}

type RoomService struct {
	repo RoomRepository
	log  *logger.Logger
}

func NewRoomService(repo RoomRepository, log *logger.Logger) *RoomService {
	return &RoomService{repo: repo, log: log}
}

// CreateRoom persists a room and its creator's membership to the DB.
func (s *RoomService) CreateRoom(p hub.RoomCreatedPayload) error {
	if err := s.repo.Create(&infradb.RoomRecord{
		ID:           p.RoomID,
		Name:         p.Name,
		CurrentEpoch: 0,
		HostFP:       p.CreatorFP,
		KeyCreatorFP: p.CreatorFP,
		CreatedAt:    p.CreatedAt,
	}); err != nil {
		return err
	}
	return s.repo.AddMember(p.RoomID, p.CreatorFP, p.CreatedAt)
}

// AddMemberDirect persists a member join to room_members directly (DB-first flow).
func (s *RoomService) AddMemberDirect(roomID, memberFP string, joinedAt int64) error {
	return s.repo.AddMember(roomID, memberFP, joinedAt)
}

// GetUserRooms returns all rooms a persistent user belongs to from the DB.
func (s *RoomService) GetUserRooms(fp string) ([]*infradb.RoomRecord, error) {
	return s.repo.GetRoomsByMember(fp)
}

func (s *RoomService) GetRoomByID(roomID string) (*infradb.RoomRecord, error) {
	return s.repo.GetByID(roomID)
}

func (s *RoomService) GetRoomMembers(roomID string) ([]string, error) {
	return s.repo.GetMembersOfRoom(roomID)
}

func (s *RoomService) RemoveMember(roomID, memberFP string) error {
	return s.repo.RemoveMember(roomID, memberFP)
}

func (s *RoomService) DeleteRoom(roomID string) error {
	return s.repo.Delete(roomID)
}

func (s *RoomService) UpdateHostFP(roomID, newHostFP string) error {
	return s.repo.UpdateHostFP(roomID, newHostFP)
}

func (s *RoomService) UpdateEpochAndKeyCreator(roomID string, epoch int64, keyCreatorFP string) error {
	return s.repo.UpdateEpochAndKeyCreator(roomID, epoch, keyCreatorFP)
}

func (s *RoomService) SetKeyCreatorAtEpoch(roomID string, epoch int64, keyCreatorFP string) error {
	return s.repo.SetKeyCreatorAtEpoch(roomID, epoch, keyCreatorFP)
}

func (s *RoomService) StoreKeySlots(slots []infradb.KeySlotRecord) error {
	return s.repo.StoreKeySlots(slots)
}

func (s *RoomService) GetKeySlotsByRoom(roomID, recipientFP string, limit, offset int) ([]infradb.KeySlotRecord, error) {
	return s.repo.GetKeySlotsByRoomAndRecipient(roomID, recipientFP, limit, offset)
}

// GetMembersWithPublicKeys returns every member's keys and mode, in the hub's shape.
func (s *RoomService) GetMembersWithPublicKeys(roomID string) ([]hub.MemberKeyInfo, error) {
	members, err := s.repo.GetMembersWithPublicKeys(roomID)
	if err != nil {
		return nil, err
	}
	out := make([]hub.MemberKeyInfo, len(members))
	for i, m := range members {
		out[i] = hub.MemberKeyInfo{
			FP:               m.Fingerprint,
			X25519PublicKey:  m.X25519PublicKey,
			Ed25519PublicKey: m.Ed25519PublicKey,
			Mode:             models.UserMode(m.Mode),
		}
	}
	return out, nil
}

// GetRoomMembersWithDetails returns every member as the API sends it to clients.
func (s *RoomService) GetRoomMembersWithDetails(roomID string) ([]hub.RoomMemberInfo, error) {
	members, err := s.repo.GetRoomMembersWithDetails(roomID)
	if err != nil {
		return nil, err
	}
	out := make([]hub.RoomMemberInfo, len(members))
	for i, m := range members {
		out[i] = hub.RoomMemberInfo{
			Fingerprint:      m.Fingerprint,
			Username:         m.Username,
			X25519PublicKey:  m.X25519PublicKey,
			Ed25519PublicKey: m.Ed25519PublicKey,
			Mode:             models.UserMode(m.Mode),
		}
	}
	return out, nil
}

func (s *RoomService) HasKeySlots(roomID string, epoch int64) (bool, error) {
	return s.repo.HasKeySlots(roomID, epoch)
}
