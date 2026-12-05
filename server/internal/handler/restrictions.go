package handler

import (
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/gorilla/mux"
	"github.com/zoff-music/vibes-backend/server/internal/helper"
	"github.com/zoff-music/vibes-backend/vibe"
)

// ModerateRoom records a room administrator's moderation action.
// @Summary Ban, time out or unban a listener
// @Tags rooms
// @Accept json
// @Produce json
// @Param id path string true "Room ID"
// @Param request body vibe.ModerationRequest true "Listener and action"
// @Success 200 {object} object
// @Failure 400,401,403,500 {object} vibe.ErrorResponse
// @Router /api/v1/rooms/{id}/restrictions [post]
func ModerateRoom(db vibe.ModerationUpdater, events vibe.RoomEventV3Notifier) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		session, ok := helper.GetSessionFromContext(ctx)
		if !ok || session.UserID == "" {
			handleError(
				w,
				fmt.Errorf("error moderating room: missing session"),
				http.StatusUnauthorized,
				false,
			)
			return
		}
		roomID := mux.Vars(r)["id"]
		var req vibe.ModerationRequest
		err := jsonv2.UnmarshalRead(http.MaxBytesReader(w, r.Body, 2048), &req)
		if err != nil || req.UserID == "" || (req.Action != "ban" && req.Action != "timeout" && req.Action != "unban") {
			handleError(
				w,
				fmt.Errorf("error validating moderation action"),
				http.StatusBadRequest,
				false,
			)
			return
		}
		changed, err := db.ModerateRoom(ctx, roomID, session.UserID, req)
		if err != nil {
			handleError(
				w,
				fmt.Errorf("error moderating room: %w", err),
				http.StatusInternalServerError,
				true,
			)
			return
		}
		if !changed {
			handleError(
				w,
				fmt.Errorf("error applying moderation action: unavailable"),
				http.StatusForbidden,
				false,
			)
			return
		}
		presence, err := db.GetRoomPresence(ctx, roomID, 15*time.Second)
		if err == nil {
			var payload []byte
			payload, err = json.Marshal(presence)
			if err == nil {
				err = events.NotifyRoomUpdateV3(ctx, roomID, vibe.RoomEventV3{Type: vibe.MembersUpdate, Payload: payload})
			}
		}
		if err != nil {
			log.Printf("error broadcasting room moderation: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(req)
	}
}

// AdminModeration lists the most recent room moderation actions.
// @Summary List the latest room moderation actions
// @Tags admin
// @Produce json
// @Success 200 {array} vibe.ModerationEntry
// @Router /api/v1/admin/restrictions [get]
func AdminModeration(db vibe.ModerationLister) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		entries, err := db.ListModeration(r.Context())
		if err != nil {
			handleError(
				w,
				fmt.Errorf("error listing moderation actions: %w", err),
				http.StatusInternalServerError,
				true,
			)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(entries)
	}
}
