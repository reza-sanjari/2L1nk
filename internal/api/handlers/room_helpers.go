package handlers

import (
	"2L1nk/internal/hub"
	infradb "2L1nk/internal/infrastructure/db"
	"2L1nk/internal/models"
	"encoding/json"
	"strconv"

	"github.com/labstack/echo/v4"
	"go.uber.org/zap"
)

// buildRoomResponse constructs a roomResponse from DB record and optional live hub state.
func buildRoomResponse(dbRoom *infradb.RoomRecord, live *hub.UserRoomInfo) roomResponse {
	res := roomResponse{
		RoomID: dbRoom.ID,
		Name:   dbRoom.Name,
		Epoch:  dbRoom.CurrentEpoch,
		Online: live != nil,
	}
	if live != nil {
		res.Epoch = live.Epoch
		host := live.Host
		res.Host = &host
		res.Users = live.Users
	}
	return res
}

// BroadcastRoomUpdated sends a room_updated WS event to all online members.
// Uses DB as the authoritative member source for both persistent and ephemeral users.
func (h *Handler) BroadcastRoomUpdated(roomID string, epoch int64, liveRoom *hub.UserRoomInfo) {
	if liveRoom == nil {
		return // room is offline; no one to notify
	}

	updPayload := hub.RoomUpdatedPayload{
		RoomID: liveRoom.RoomID,
		Name:   liveRoom.Name,
		Epoch:  epoch,
		Online: true,
		Host:   &liveRoom.Host,
	}

	userList, err := h.services.Room.GetRoomMembersWithDetails(roomID)
	if err != nil {
		h.logg.Error("broadcastRoomUpdated: failed to fetch members", zap.String("roomID", roomID), zap.Error(err))
		return
	}
	updPayload.Users = userList

	payloadBytes, err := json.Marshal(updPayload)
	if err != nil {
		h.logg.Error("broadcastRoomUpdated: failed to marshal payload", zap.String("roomID", roomID), zap.Error(err))
		return
	}
	envelope, err := json.Marshal(map[string]any{
		"type":    models.RoomUpdated,
		"payload": json.RawMessage(payloadBytes),
	})
	if err != nil {
		h.logg.Error("broadcastRoomUpdated: failed to marshal envelope", zap.String("roomID", roomID), zap.Error(err))
		return
	}
	h.hub.BroadcastToRoom <- hub.BroadcastToRoomRequest{RoomID: roomID, Data: envelope}
}

// pageParams reads ?limit= (1-100, default 50) and ?offset= (0-1000000, default 0);
// a missing or out-of-range value falls back to the default.
func pageParams(c echo.Context) (limit, offset int) {
	limit, offset = 50, 0
	if v, err := strconv.Atoi(c.QueryParam("limit")); err == nil && v > 0 && v <= 100 {
		limit = v
	}
	if v, err := strconv.Atoi(c.QueryParam("offset")); err == nil && v >= 0 && v <= 1000000 {
		offset = v
	}
	return limit, offset
}
