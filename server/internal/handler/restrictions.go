package handler

import (
	"cmp"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"fmt"
	"log"
	"math"
	"net/http"
	"strconv"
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
		body, err := json.Marshal(req)
		if err != nil {
			handleError(
				w,
				fmt.Errorf("error encoding moderation response in ModerateRoom: %w", err),
				http.StatusInternalServerError,
				true,
			)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, writeErr := w.Write(body)
		if writeErr != nil && r.Context().Err() == nil {
			log.Printf("error writing response in ModerateRoom: %v", writeErr)
		}
	}
}

const moderationPageSize = 15

// AdminModeration lists the most recent room moderation actions.
// @Summary List the latest room moderation actions
// @Tags admin
// @Produce json
// @Param from query int false "Zero-based first action"
// @Param to query int false "Zero-based last action, inclusive (maximum 15 actions)"
// @Success 200 {object} vibe.ModerationLog
// @Failure 400,401,403,500 {object} vibe.ErrorResponse
// @Router /api/v1/admin/restrictions [get]
func AdminModeration(db vibe.ModerationLister) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		params := r.URL.Query()
		from, err := strconv.Atoi(cmp.Or(params.Get("from"), "0"))
		if err != nil || from < 0 || from > math.MaxInt-moderationPageSize {
			handleError(
				w,
				fmt.Errorf("error validating first moderation row"),
				http.StatusBadRequest,
				false,
			)
			return
		}
		to, err := strconv.Atoi(cmp.Or(params.Get("to"), strconv.Itoa(from+moderationPageSize-1)))
		if err != nil || to < from || to-from >= moderationPageSize {
			handleError(
				w,
				fmt.Errorf("error validating last moderation row"),
				http.StatusBadRequest,
				false,
			)
			return
		}
		entries, err := db.ListModeration(r.Context(), from, to)
		if err != nil {
			handleError(
				w,
				fmt.Errorf("error listing moderation actions: %w", err),
				http.StatusInternalServerError,
				true,
			)
			return
		}
		body, err := json.Marshal(entries)
		if err != nil {
			handleError(
				w,
				fmt.Errorf("error encoding moderation response in AdminModeration: %w", err),
				http.StatusInternalServerError,
				true,
			)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, writeErr := w.Write(body)
		if writeErr != nil && r.Context().Err() == nil {
			log.Printf("error writing response in AdminModeration: %v", writeErr)
		}
	}
}
