package handler

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/zoff-music/vibes-backend/vibe"
)

// AdminListenerUsage handles GET /api/v1/admin/listeners/usage
//
//	@Summary	List listener usage points
//	@Tags		admin
//	@Produce	json
//	@Success	200	{object}	vibe.AdminListenerUsage
//	@Failure	500	{object}	vibe.ErrorResponse
//	@Router		/api/v1/admin/listeners/usage [get]
func AdminListenerUsage(
	db vibe.AdminListenerUsageLister,
	cache vibe.CachedAdminListenerUsageFetcherCreator,
) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()

		cachedUsage, err := cache.GetCachedAdminListenerUsage(ctx)
		if err != nil {
			log.Printf("error getting cached admin listener usage: %v", err)
			cachedUsage = &vibe.CachedAdminListenerUsage{}
		}

		usage := &cachedUsage.Usage
		if cachedUsage.IsEmpty() {
			points, err := db.ListAdminListenerUsage(ctx)
			if err != nil {
				handleError(
					w,
					fmt.Errorf("error fetching admin listener usage: %w", err),
					http.StatusInternalServerError,
					true,
				)
				return
			}

			roomPoints, err := db.ListAdminRoomListenerUsage(ctx)
			if err != nil {
				handleError(
					w,
					fmt.Errorf("error fetching room listener usage: %w", err),
					http.StatusInternalServerError,
					true,
				)
				return
			}

			usage = &vibe.AdminListenerUsage{
				RoomPoints:  roomPoints,
				Points:      points,
				GeneratedAt: time.Now().UTC(),
			}
			err = cache.CacheAdminListenerUsage(ctx, *usage)
			if err != nil {
				log.Printf("error caching admin listener usage: %v", err)
			}
		}

		body, err := json.Marshal(usage)
		if err != nil {
			handleError(
				w,
				fmt.Errorf("error marshaling admin listener usage: %w", err),
				http.StatusInternalServerError,
				true,
			)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
	}
}

type TrackListenerUsage struct {
	DB vibe.ListenerUsageCreator
}

func (h *TrackListenerUsage) Handle(ctx context.Context, _ []byte) error {
	err := h.DB.CreateListenerUsage(ctx)
	if err != nil {
		return fmt.Errorf(
			"error creating listener usage in TrackListenerUsage.Handle: %w",
			err,
		)
	}

	return nil
}

const adminListenerPageSize = 15

// AdminListeners lists active listeners by room.
// @Summary List active listeners
// @Tags admin
// @Produce json
// @Param from query int false "First row (zero-based)"
// @Param to query int false "Last row (inclusive, maximum 15 rows)"
// @Success 200 {object} vibe.AdminListenerPage
// @Failure 400,401,403,500 {object} vibe.ErrorResponse
// @Router /api/v1/admin/listeners [get]
func AdminListeners(db vibe.AdminListenerLister, cache vibe.ListenerClientFetcher) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		params := r.URL.Query()
		from, err := strconv.Atoi(cmp.Or(params.Get("from"), "0"))
		if err != nil || from < 0 || from > math.MaxInt-adminListenerPageSize {
			handleError(
				w,
				fmt.Errorf("error validating first listener row"),
				http.StatusBadRequest,
				false,
			)
			return
		}
		to, err := strconv.Atoi(cmp.Or(params.Get("to"), strconv.Itoa(from+adminListenerPageSize-1)))
		if err != nil || to < from || to-from >= adminListenerPageSize {
			handleError(
				w,
				fmt.Errorf("error validating last listener row"),
				http.StatusBadRequest,
				false,
			)
			return
		}
		entries, err := db.ListAdminListeners(r.Context(), from, to)
		if err != nil {
			handleError(
				w,
				fmt.Errorf("error listing active listeners: %w", err),
				http.StatusInternalServerError,
				true,
			)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		err = cache.LoadListenerClients(r.Context(), entries.Entries)
		if err != nil {
			log.Printf("error loading listener clients: %v", err)
		}
		err = json.NewEncoder(w).Encode(entries)
		if err != nil {
			log.Printf("error encoding active listeners: %v", err)
		}
	}
}
