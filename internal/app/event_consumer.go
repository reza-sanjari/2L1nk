package app

import (
	"2L1nk/internal/api/handlers"
	"2L1nk/internal/hub"
	"2L1nk/internal/logger"
	"2L1nk/internal/service"

	"go.uber.org/zap"
)

func startEventConsumer(
	mainHub *hub.Hub,
	handler *handlers.Handler,
	roomSvc *service.RoomService,
	msgSvc *service.MessageService,
	logg *logger.Logger,
) {
	go func() {
		for event := range mainHub.Events {
			switch event.Type {
			case hub.HubEventMessageCreated:
				payload := event.Payload.(hub.MessageCreatedPayload)
				if err := msgSvc.ProcessMessage(payload); err != nil {
					logg.Error("event consumer: failed to persist message", zap.Error(err))
				}

			case hub.HubEventKeyRotationTriggered:
				// Only emitted for hub-internal rotations (key creator disconnect reassignment).
				// REST-triggered rotations update DB directly and do not emit this event.
				payload := event.Payload.(hub.KeyRotationTriggeredPayload)
				if err := roomSvc.UpdateEpochAndKeyCreator(payload.RoomID, payload.Epoch, payload.KeyCreatorFP); err != nil {
					logg.Error("event consumer: failed to update epoch and key creator", zap.Error(err))
				}

			case hub.HubEventHostTransferred:
				payload := event.Payload.(hub.HostTransferredPayload)
				if err := roomSvc.UpdateHostFP(payload.RoomID, payload.NewHostFP); err != nil {
					logg.Error("event consumer: failed to update host fp", zap.String("roomID", payload.RoomID), zap.Error(err))
				}

			case hub.HubEventRoomUpdated:
				payload := event.Payload.(hub.RoomUpdatedEventPayload)
				if live := mainHub.GetRoom(payload.RoomID); live != nil {
					handler.BroadcastRoomUpdated(payload.RoomID, live.Epoch, live)
				}
			}
		}
	}()
}
