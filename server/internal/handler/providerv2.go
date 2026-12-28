package handler

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"

	"github.com/gorilla/mux"
	"github.com/zoff-music/vibes-backend/internalerror"
	"github.com/zoff-music/vibes-backend/server/internal/helper"
	"github.com/zoff-music/vibes-backend/vibe"
)

// GetYouTubeItemV2 handles GET /api/v2/youtube/videos/{id}
//
//	@Summary	Get a YouTube item
//	@Tags		providers
//	@Produce	json
//	@Param		id	path		string	true	"Video ID"
//	@Success	200	{object}	vibe.ProviderItem
//	@Failure	400	{object}	vibe.ErrorResponse
//	@Failure	500	{object}	vibe.ErrorResponse
//	@Router		/api/v2/youtube/videos/{id} [get]
func GetYouTubeItemV2(
	ms vibe.ProviderItemFetcher,
	cache vibe.CachedProviderItemsCreator,
	provider string,
) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		vars := mux.Vars(r)
		id := vars["id"]

		if id == "" {
			handleError(
				w,
				fmt.Errorf("error missing item id"),
				http.StatusBadRequest,
				true,
			)
			return
		}

		item, err := ms.GetProviderItem(ctx, id)
		if err != nil {
			var madeForKidsError internalerror.ErrMadeForKids
			if errors.As(err, &madeForKidsError) {
				handleError(
					w,
					internalerror.ErrorCodeWrapper{
						Err: fmt.Errorf("error getting youtube item: %w", err),
						ResponseBody: internalerror.ErrorCodeResponseBody{
							Namespace: "vibes-backend",
							Error:     "youtube_made_for_kids_not_supported",
							Message:   "This video is marked as made for kids on YouTube and cannot be added to Zoff. Try another version of the song.",
							Propagate: true,
						},
						StatusCode: http.StatusBadRequest,
					},
					http.StatusBadRequest,
					false,
				)
				return
			}

			var liveVideoError internalerror.ErrLiveVideo
			if errors.As(err, &liveVideoError) {
				handleError(
					w,
					internalerror.ErrorCodeWrapper{
						Err: liveVideoError,
						ResponseBody: internalerror.ErrorCodeResponseBody{
							Namespace: "vibes-backend",
							Error:     "youtube_live_video_not_supported",
							Message:   "Live videos cannot be added to rooms.",
							Propagate: true,
						},
						StatusCode: http.StatusBadRequest,
					},
					http.StatusBadRequest,
					false,
				)
				return
			}
			handleError(
				w,
				fmt.Errorf("error failed to get item: %w", err),
				http.StatusInternalServerError,
				true,
			)
			return
		}

		if provider == vibe.SourceTypeYouTube &&
			item.PlaybackRestriction == vibe.PlaybackRestrictionEmbedding {
			handleError(
				w,
				internalerror.ErrorCodeWrapper{
					Err: fmt.Errorf("error getting youtube item in GetYouTubeItemV2 handler: embedding is disabled"),
					ResponseBody: internalerror.ErrorCodeResponseBody{
						Namespace: "vibes-backend",
						Error:     "youtube_embedding_not_allowed",
						Message:   "This video cannot play outside YouTube. Try another version of the song.",
						Propagate: true,
					},
					StatusCode: http.StatusBadRequest,
				},
				http.StatusBadRequest,
				false,
			)
			return
		}

		err = cache.CacheProviderItems(ctx, provider, []vibe.ProviderItem{*item})
		if err != nil {
			log.Printf("error caching provider item metadata: %v", err)
		}

		body, err := json.Marshal(item)
		if err != nil {
			handleError(
				w,
				fmt.Errorf("error marshal response: %w", err),
				http.StatusInternalServerError,
				true,
			)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, writeErr := w.Write(body)
		if writeErr != nil && r.Context().Err() == nil {
			log.Printf("error writing response in GetYouTubeItemV2: %v", writeErr)
		}
	}
}

// GetSoundCloudItemV2 handles GET /api/v2/soundcloud/items/{id}
//
//	@Summary	Get a SoundCloud item
//	@Tags		providers
//	@Produce	json
//	@Param		id	path		string	true	"Track ID"
//	@Success	200	{object}	vibe.ProviderItem
//	@Failure	400	{object}	vibe.ErrorResponse
//	@Failure	500	{object}	vibe.ErrorResponse
//	@Router		/api/v2/soundcloud/items/{id} [get]
func GetSoundCloudItemV2(
	ms vibe.ProviderItemFetcher,
	cache vibe.CachedProviderItemsCreator,
) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		vars := mux.Vars(r)
		id := vars["id"]

		if id == "" {
			handleError(
				w,
				fmt.Errorf("error missing item id"),
				http.StatusBadRequest,
				true,
			)
			return
		}

		item, err := ms.GetProviderItem(ctx, id)
		if err != nil {
			handleError(
				w,
				fmt.Errorf("error failed to get item: %w", err),
				http.StatusInternalServerError,
				true,
			)
			return
		}

		err = cache.CacheProviderItems(ctx, vibe.SourceTypeSoundCloud, []vibe.ProviderItem{*item})
		if err != nil {
			handleError(
				w,
				fmt.Errorf("error caching verified soundcloud metadata: %w", err),
				http.StatusInternalServerError,
				true,
			)
			return
		}

		body, err := json.Marshal(item)
		if err != nil {
			handleError(
				w,
				fmt.Errorf("error marshal response: %w", err),
				http.StatusInternalServerError,
				true,
			)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, writeErr := w.Write(body)
		if writeErr != nil && r.Context().Err() == nil {
			log.Printf("error writing response in GetSoundCloudItemV2: %v", writeErr)
		}
	}
}

// ResolveSoundCloudItemV2 handles GET /api/v2/soundcloud/items
//
//	@Summary	Resolve a SoundCloud item URL
//	@Tags		providers
//	@Produce	json
//	@Param		url	query		string	true	"SoundCloud item URL"
//	@Success	200	{object}	vibe.ProviderItem
//	@Failure	400	{object}	vibe.ErrorResponse
//	@Failure	500	{object}	vibe.ErrorResponse
//	@Router		/api/v2/soundcloud/items [get]
func ResolveSoundCloudItemV2(
	resolver vibe.ProviderItemResolver,
	cache vibe.CachedProviderItemsCreator,
) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		providerURL, err := vibe.ResolveSoundCloudTrackURL(
			r.URL.Query().Get("url"),
		)
		if err != nil {
			handleError(
				w,
				fmt.Errorf(
					"error validating soundcloud URL in ResolveSoundCloudItemV2 handler: %w",
					err,
				),
				http.StatusBadRequest,
				true,
			)
			return
		}

		item, err := resolver.ResolveProviderItem(ctx, providerURL)
		if err != nil {
			handleError(
				w,
				fmt.Errorf(
					"error resolving soundcloud item in ResolveSoundCloudItemV2 handler: %w",
					err,
				),
				http.StatusInternalServerError,
				true,
			)
			return
		}

		err = cache.CacheProviderItems(ctx, vibe.SourceTypeSoundCloud, []vibe.ProviderItem{*item})
		if err != nil {
			handleError(
				w,
				fmt.Errorf("error caching verified soundcloud metadata: %w", err),
				http.StatusInternalServerError,
				true,
			)
			return
		}

		body, err := json.Marshal(item)
		if err != nil {
			handleError(
				w,
				fmt.Errorf(
					"error marshaling response in ResolveSoundCloudItemV2 handler: %w",
					err,
				),
				http.StatusInternalServerError,
				true,
			)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, writeErr := w.Write(body)
		if writeErr != nil && r.Context().Err() == nil {
			log.Printf("error writing response in ResolveSoundCloudItemV2: %v", writeErr)
		}
	}
}

// GetYouTubePlaylistV2 handles provider playlist lookups by ID.
//
//	@Summary	Get a provider playlist
//	@Description	Filters the playlist for the selected experience. Importing into a room separately enforces its stored, immutable type.
//	@Param		roomType	query	string	false	"Selected room type" Enums(MUSIC,WATCH) default(MUSIC)
//	@Tags		providers
//	@Produce	json
//	@Param		id	path		string	true	"Playlist ID"
//	@Success	200	{object}	vibe.ProviderPlaylist
//	@Failure	400	{object}	vibe.ErrorResponse
//	@Failure	500	{object}	vibe.ErrorResponse
//	@Router		/api/v2/youtube/playlists/{id} [get]
func GetYouTubePlaylistV2(
	fetcher vibe.ProviderPlaylistFetcher,
	authorizations vibe.PlaylistAuthorizationConsumer,
	cache vibe.VerifiedPlaylistItemsCacher,
	provider string,
) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		vars := mux.Vars(r)
		id := vars["id"]
		validID := id != ""
		for _, character := range id {
			isLetter := character >= 'A' && character <= 'Z' ||
				character >= 'a' && character <= 'z'
			isNumber := character >= '0' && character <= '9'
			if !isLetter && !isNumber && character != '-' && character != '_' {
				validID = false
				break
			}
		}
		if !validID {
			handleError(
				w,
				fmt.Errorf("error invalid playlist id"),
				http.StatusBadRequest,
				false,
			)
			return
		}

		roomType := vibe.RoomType(r.URL.Query().Get("roomType"))
		if roomType == "" {
			roomType = vibe.RoomTypeMusic
		}

		if !roomType.IsValid() {
			handleError(
				w,
				fmt.Errorf("error getting playlist: roomType must be MUSIC or WATCH"),
				http.StatusBadRequest,
				false,
			)
			return
		}

		w.Header().Set("Cache-Control", "private, no-store")
		accessToken := ""
		receipt := r.Header.Get("X-Playlist-Authorization")
		if receipt == "" {
			receipt = r.Header.Get("X-Playlist-Code")
		}
		if receipt != "" {
			session, _ := helper.GetSessionFromContext(ctx)
			token, consumeErr := authorizations.ConsumePlaylistAuthorization(ctx, playlistGrantKey(receipt, session.UserID), playlistHash(provider+"."+id))
			if consumeErr != nil {
				handleError(
					w,
					fmt.Errorf("error consuming import code: %w", consumeErr),
					http.StatusInternalServerError,
					true,
				)
				return
			}
			if token == "" {
				handleError(
					w,
					internalerror.ErrorCodeWrapper{
						Err:        fmt.Errorf("error invalid or expired import code"),
						StatusCode: http.StatusForbidden,
						ResponseBody: internalerror.ErrorCodeResponseBody{
							Error:     "playlist_authentication_required",
							Message:   "Sign-in expired. Authenticate again to import this playlist.",
							Propagate: true,
						},
					},
					http.StatusForbidden,
					false,
				)
				return
			}
			accessToken = token
		}
		playlist, err := fetcher.GetProviderPlaylist(ctx, id, roomType, accessToken)
		if err != nil {
			var accessErr internalerror.ErrPlaylistAccess
			if errors.As(err, &accessErr) {
				message := "This list seems to be private, authenticate to import it"
				code := "playlist_authentication_required"
				if accessToken != "" {
					message = "This account cannot access the playlist. Check the link and the account you used."
					code = "playlist_access_denied"
				}
				handleError(
					w,
					internalerror.ErrorCodeWrapper{
						Err:        fmt.Errorf("error getting provider playlist: %w", err),
						StatusCode: http.StatusForbidden,
						ResponseBody: internalerror.ErrorCodeResponseBody{
							Error:     code,
							Message:   message,
							Propagate: true,
						},
					},
					http.StatusForbidden,
					false,
				)
				return
			}

			handleError(
				w,
				fmt.Errorf("error getting provider playlist: %w", err),
				http.StatusInternalServerError,
				true,
			)
			return
		}

		playlist.Items, err = cache.CacheVerifiedPlaylistItems(ctx, provider, playlist.Items)
		if err != nil {
			handleError(
				w,
				fmt.Errorf("error verifying youtube playlist preview: %w", err),
				http.StatusInternalServerError,
				true,
			)
			return
		}

		body, err := json.Marshal(playlist)
		if err != nil {
			handleError(
				w,
				fmt.Errorf("error marshaling provider playlist: %w", err),
				http.StatusInternalServerError,
				true,
			)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, writeErr := w.Write(body)
		if writeErr != nil && r.Context().Err() == nil {
			log.Printf("error writing response in GetYouTubePlaylistV2: %v", writeErr)
		}
	}
}

// ResolveSoundCloudPlaylistV2 handles SoundCloud playlist URL lookups.
//
//	@Summary	Resolve a SoundCloud playlist URL
//	@Param X-Playlist-Code header string false "Single-use private playlist import code"
//	@Failure 403 {object} vibe.ErrorResponse
//	@Tags		providers
//	@Produce	json
//	@Param		url	query		string	true	"SoundCloud playlist URL"
//	@Success	200	{object}	vibe.ProviderPlaylist
//	@Failure	400	{object}	vibe.ErrorResponse
//	@Failure	500	{object}	vibe.ErrorResponse
//	@Router		/api/v2/soundcloud/playlists [get]
func ResolveSoundCloudPlaylistV2(
	resolver vibe.ProviderPlaylistResolver,
	authorizations vibe.PlaylistAuthorizationConsumer,
	cache vibe.VerifiedPlaylistItemsCacher,
) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		providerURL, err := vibe.ResolveSoundCloudPlaylistURL(r.URL.Query().Get("url"))
		if err != nil {
			handleError(
				w,
				fmt.Errorf("error validating soundcloud playlist URL: %w", err),
				http.StatusBadRequest,
				false,
			)
			return
		}

		w.Header().Set("Cache-Control", "private, no-store")
		accessToken := ""
		receipt := r.Header.Get("X-Playlist-Authorization")
		if receipt == "" {
			receipt = r.Header.Get("X-Playlist-Code")
		}
		if receipt != "" {
			session, _ := helper.GetSessionFromContext(ctx)
			token, consumeErr := authorizations.ConsumePlaylistAuthorization(ctx, playlistGrantKey(receipt, session.UserID), playlistHash(vibe.SourceTypeSoundCloud+"."+providerURL))
			if consumeErr != nil {
				handleError(
					w,
					fmt.Errorf("error consuming import code: %w", consumeErr),
					http.StatusInternalServerError,
					true,
				)
				return
			}
			if token == "" {
				handleError(
					w,
					internalerror.ErrorCodeWrapper{
						Err:        fmt.Errorf("error invalid or expired import code"),
						StatusCode: http.StatusForbidden,
						ResponseBody: internalerror.ErrorCodeResponseBody{
							Error:     "playlist_authentication_required",
							Message:   "Sign-in expired. Authenticate again to import this playlist.",
							Propagate: true,
						},
					},
					http.StatusForbidden,
					false,
				)
				return
			}
			accessToken = token
		}
		playlist, err := resolver.ResolveProviderPlaylist(ctx, providerURL, accessToken)
		if err != nil {
			var accessErr internalerror.ErrPlaylistAccess
			if errors.As(err, &accessErr) {
				message := "This list seems to be private, authenticate to import it"
				code := "playlist_authentication_required"
				if accessToken != "" {
					message = "This account cannot access the playlist. Check the link and the account you used."
					code = "playlist_access_denied"
				}
				handleError(
					w,
					internalerror.ErrorCodeWrapper{
						Err:        fmt.Errorf("error resolving provider playlist: %w", err),
						StatusCode: http.StatusForbidden,
						ResponseBody: internalerror.ErrorCodeResponseBody{
							Error:     code,
							Message:   message,
							Propagate: true,
						},
					},
					http.StatusForbidden,
					false,
				)
				return
			}

			var invalidPlaylist internalerror.ErrProviderPlaylistInvalid
			if errors.As(err, &invalidPlaylist) {
				handleError(
					w,
					internalerror.ErrorCodeWrapper{
						Err: fmt.Errorf("error resolving soundcloud playlist: %w", err),
						ResponseBody: internalerror.ErrorCodeResponseBody{
							Error:     "soundcloud_playlist_invalid",
							Message:   "This SoundCloud link does not point to a playlist. Use a playlist link containing /sets/.",
							Propagate: true,
						},
						StatusCode: http.StatusBadRequest,
					},
					http.StatusBadRequest,
					false,
				)
				return
			}

			handleError(
				w,
				fmt.Errorf("error resolving soundcloud playlist: %w", err),
				http.StatusInternalServerError,
				true,
			)
			return
		}

		playlist.Items, err = cache.CacheVerifiedPlaylistItems(ctx, vibe.SourceTypeSoundCloud, playlist.Items)
		if err != nil {
			handleError(
				w,
				fmt.Errorf("error caching verified soundcloud metadata: %w", err),
				http.StatusInternalServerError,
				true,
			)
			return
		}

		body, err := json.Marshal(playlist)
		if err != nil {
			handleError(
				w,
				fmt.Errorf("error marshaling soundcloud playlist: %w", err),
				http.StatusInternalServerError,
				true,
			)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, writeErr := w.Write(body)
		if writeErr != nil && r.Context().Err() == nil {
			log.Printf("error writing response in ResolveSoundCloudPlaylistV2: %v", writeErr)
		}
	}
}
