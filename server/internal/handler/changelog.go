package handler

import (
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"fmt"
	"log"
	"net/http"
	"regexp"

	"github.com/gorilla/mux"
	"github.com/zoff-music/vibes-backend/server/internal/helper"
	"github.com/zoff-music/vibes-backend/vibe"
)

// GetChangelogReactions uses the signed listener session.
//
// @Summary Read release totals and your reaction
// @Tags changelogs
// @Produce json
// @Param platform path string true "App" Enums(desktop,mobile)
// @Param version path string true "Release version (x.y.z)"
// @Success 200 {object} vibe.ChangelogReactions
// @Failure 400,401,500 {object} vibe.ErrorResponse
// @Router /api/v1/changelogs/{platform}/{version}/reactions [get]
func GetChangelogReactions(db vibe.ChangelogReactionsFetcher) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		session, ok := helper.GetSessionFromContext(ctx)
		if !ok || session.UserID == "" {
			handleError(
				w,
				fmt.Errorf("error accessing changelog reactions: unauthorized"),
				http.StatusUnauthorized,
				false,
			)
			return
		}
		params := mux.Vars(r)
		release := vibe.ChangelogRelease{Platform: vibe.ChangelogPlatform(params["platform"]), Version: params["version"]}
		if !release.Valid() {
			handleError(
				w,
				fmt.Errorf("error validating changelog platform or version"),
				http.StatusBadRequest,
				false,
			)
			return
		}
		reactions, err := db.GetChangelogReactions(ctx, release, session.UserID)
		if err != nil {
			handleError(
				w,
				fmt.Errorf("error reading changelog reactions: %w", err),
				http.StatusInternalServerError,
				true,
			)
			return
		}
		body, err := json.Marshal(reactions)
		if err != nil {
			handleError(
				w,
				fmt.Errorf("error encoding changelog reactions: %w", err),
				http.StatusInternalServerError,
				true,
			)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "private, no-store")
		w.WriteHeader(http.StatusOK)
		_, writeErr := w.Write(body)
		if writeErr != nil && r.Context().Err() == nil {
			log.Printf("error writing response in GetChangelogReactions: %v", writeErr)
		}
	}
}

// UpdateChangelogReactions uses the signed listener session.
//
// @Summary Set or change your reaction to a release
// @Tags changelogs
// @Produce json
// @Param platform path string true "App" Enums(desktop,mobile)
// @Param version path string true "Release version (x.y.z)"
// @Accept json
// @Param request body vibe.ChangelogReactionRequest true "One Unicode emoji, including flags, skin tones and joined sequences"
// @Success 200 {object} vibe.ChangelogReactions
// @Failure 400,401,500 {object} vibe.ErrorResponse
// @Router /api/v1/changelogs/{platform}/{version}/reactions [put]
func UpdateChangelogReactions(db vibe.ChangelogReactionsUpdater) http.HandlerFunc {
	emoji := regexp.MustCompile(vibe.ChangelogEmojiPattern)
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		session, ok := helper.GetSessionFromContext(ctx)
		if !ok || session.UserID == "" {
			handleError(
				w,
				fmt.Errorf("error accessing changelog reactions: unauthorized"),
				http.StatusUnauthorized,
				false,
			)
			return
		}
		params := mux.Vars(r)
		release := vibe.ChangelogRelease{Platform: vibe.ChangelogPlatform(params["platform"]), Version: params["version"]}
		if !release.Valid() {
			handleError(
				w,
				fmt.Errorf("error validating changelog platform or version"),
				http.StatusBadRequest,
				false,
			)
			return
		}
		var request vibe.ChangelogReactionRequest
		err := jsonv2.UnmarshalRead(http.MaxBytesReader(w, r.Body, 1024), &request)
		if err != nil || !emoji.MatchString(request.Emoji) {
			handleError(
				w,
				fmt.Errorf("error validating changelog reaction"),
				http.StatusBadRequest,
				false,
			)
			return
		}
		err = db.SetChangelogReaction(ctx, release, session.UserID, request.Emoji)
		if err != nil {
			handleError(
				w,
				fmt.Errorf("error saving changelog reaction: %w", err),
				http.StatusInternalServerError,
				true,
			)
			return
		}
		reactions, err := db.GetChangelogReactions(ctx, release, session.UserID)
		if err != nil {
			handleError(
				w,
				fmt.Errorf("error reading changelog reactions: %w", err),
				http.StatusInternalServerError,
				true,
			)
			return
		}
		body, err := json.Marshal(reactions)
		if err != nil {
			handleError(
				w,
				fmt.Errorf("error encoding changelog reactions: %w", err),
				http.StatusInternalServerError,
				true,
			)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "private, no-store")
		w.WriteHeader(http.StatusOK)
		_, writeErr := w.Write(body)
		if writeErr != nil && r.Context().Err() == nil {
			log.Printf("error writing response in UpdateChangelogReactions: %v", writeErr)
		}
	}
}
