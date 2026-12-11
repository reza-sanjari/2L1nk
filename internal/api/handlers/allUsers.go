package handlers

import (
	"2L1nk/internal/hub"
	"2L1nk/internal/models"
	"net/http"

	"github.com/labstack/echo/v4"
	"go.uber.org/zap"
)

func (h *Handler) GetAllUsers(c echo.Context) error {
	dbUsers, err := h.services.Gate.GetAllUsers()
	if err != nil {
		h.logg.Error("get all users: failed to fetch from DB", zap.Error(err))
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "internal server error"})
	}

	users := make([]hub.UserStatus, 0, len(dbUsers))
	for _, u := range dbUsers {
		online := h.hub.IsUserOnline(u.Fingerprint)
		// An offline ephemeral user's keys died with their session and their name
		// may already belong to someone else: listing them only offers a ghost.
		if !online && models.UserMode(u.Mode) == models.UserModeEphemeral {
			continue
		}
		users = append(users, hub.UserStatus{
			Username:    u.Username,
			Fingerprint: u.Fingerprint,
			Online:      online,
		})
	}

	return c.JSON(http.StatusOK, users)
}
