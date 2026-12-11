package handlers

import (
	"2L1nk/internal/hub"
	"2L1nk/internal/logger"
	"2L1nk/internal/service"
	"2L1nk/internal/session"
	"2L1nk/internal/utils"
	"sync"
)

// Handler is the single entry point for all HTTP handlers.
// It holds the service container and the hub.
type Handler struct {
	services   *service.Container
	hub        *hub.Hub
	session    *session.Store
	logg       *logger.Logger
	nonceStore *utils.NonceStore

	// memberMu serializes room member add/remove: each reads the epoch, writes
	// epoch+1 and tells the hub, and two at once would reuse an epoch or reach
	// the hub out of order.
	// shortcut: one lock for all rooms, fine for a small self-hosted group; make it per room if many hosts edit at once.
	memberMu sync.Mutex
}

// NewHandler creates a Handler with the full service container and hub.
func NewHandler(services *service.Container, hub *hub.Hub, session *session.Store, logg *logger.Logger, ns *utils.NonceStore) *Handler {
	return &Handler{
		services:   services,
		hub:        hub,
		session:    session,
		logg:       logg,
		nonceStore: ns,
	}
}
