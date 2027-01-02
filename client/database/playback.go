package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/zoff-music/vibes-backend/internalerror"
	"github.com/zoff-music/vibes-backend/monitoring/tracing"
	"github.com/zoff-music/vibes-backend/vibe"
)

// prepareGetStoredPlaybackStateV2Stmt prepares the GetStoredPlaybackStateV2Statement.
func (c *Client) prepareGetStoredPlaybackStateV2Stmt() error {
	stmt, err := c.DB.Prepare(`
		SELECT
			a.room_id, a.current_playlist_item_id, a.is_playing, a.position_ms, a.updated_at,
			b.id, b.room_id, b.source_type, b.source_id, b.provider_url,
			b.playback_restriction, b.title, b.publisher, b.thumbnail_url, b.duration,
			b.added_by, COALESCE(c.name, b.added_by_nickname), b.added_at,
			(
				SELECT COUNT(d.user_id)
				FROM playlist_item_votes d
				WHERE d.room_id = b.room_id AND d.playlist_item_id = b.id
			) AS vote_count
		FROM playback_state a
		LEFT JOIN playlist_items b ON b.room_id = a.room_id
			AND b.id = a.current_playlist_item_id AND b.id <> ''
			AND b.source_type = ANY($2::TEXT[])
			AND NOT (b.source_type = 'youtube' AND b.duration <= 0)
		LEFT JOIN sessions c ON c.id = b.added_by
		WHERE a.room_id = $1
	`)
	if err != nil {
		return fmt.Errorf("error preparing GetStoredPlaybackStateV2Statement: %w", err)
	}

	c.GetStoredPlaybackStateV2Statement = stmt

	return nil
}

// GetStoredPlaybackStateV2 reads playback without starting an idle room.
func (c *Client) GetStoredPlaybackStateV2(ctx context.Context, roomID string) (*vibe.PlaybackStateV2, error) {
	span, ctx := tracing.StartSpanFromContext(ctx, "GetStoredPlaybackStateV2")
	defer span.End()

	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	r := c.GetStoredPlaybackStateV2Statement.QueryRowContext(cctx, roomID, c.enabledProviders)

	var row playbackPlaylistItemRow
	err := row.scan(r)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return &vibe.PlaybackStateV2{}, nil
		}

		return nil, fmt.Errorf("error fetching playback state: %w", err)
	}

	state, err := row.toPlaybackStateV2()
	if err != nil {
		return nil, fmt.Errorf("error converting playback state row: %w", err)
	}

	if state.CurrentPlaylistItem == nil || !state.IsPlaying {
		return state, nil
	}

	elapsed := time.Since(state.UpdatedAt).Milliseconds()
	currentPosition := state.PositionMs + int(elapsed)

	if state.CurrentPlaylistItem.Duration > 0 {
		duration := state.CurrentPlaylistItem.Duration * 1000
		if currentPosition > duration {
			currentPosition = duration
		}
	}
	if currentPosition < 0 {
		currentPosition = 0
	}
	state.PositionMs = currentPosition
	state.UpdatedAt = time.Now()
	state.ServerTimeMs = int(state.UpdatedAt.UnixMilli())

	return state, nil
}

type playbackPlaylistItemRow struct {
	PlaybackRoomID                sql.NullString
	PlaybackCurrentPlaylistItemID sql.NullString
	PlaybackIsPlaying             sql.NullBool
	PlaybackPositionMs            sql.NullInt64
	PlaybackUpdatedAt             sql.NullTime
	PlaylistItem                  playlistItemRow
}

func (r *playbackPlaylistItemRow) scan(row *sql.Row) error {
	err := row.Scan(
		&r.PlaybackRoomID,
		&r.PlaybackCurrentPlaylistItemID,
		&r.PlaybackIsPlaying,
		&r.PlaybackPositionMs,
		&r.PlaybackUpdatedAt,
		&r.PlaylistItem.ID,
		&r.PlaylistItem.RoomID,
		&r.PlaylistItem.SourceType,
		&r.PlaylistItem.SourceID,
		&r.PlaylistItem.ProviderURL,
		&r.PlaylistItem.PlaybackRestriction,
		&r.PlaylistItem.Title,
		&r.PlaylistItem.Publisher,
		&r.PlaylistItem.ThumbnailURL,
		&r.PlaylistItem.Duration,
		&r.PlaylistItem.AddedBySessionID,
		&r.PlaylistItem.AddedBy,
		&r.PlaylistItem.AddedAt,
		&r.PlaylistItem.VoteCount,
	)
	if err != nil {
		return fmt.Errorf("error scanning playback playlistItem row: %w", err)
	}

	return nil
}

func (r *playbackPlaylistItemRow) toPlaybackStateV2() (*vibe.PlaybackStateV2, error) {
	state := &vibe.PlaybackStateV2{
		RoomID:              r.PlaybackRoomID.String,
		CurrentPlaylistItem: nil,
		IsPlaying:           r.PlaybackIsPlaying.Bool,
		PositionMs:          int(r.PlaybackPositionMs.Int64),
		UpdatedAt:           r.PlaybackUpdatedAt.Time,
		ServerTimeMs:        int(time.Now().UnixMilli()),
	}

	if !r.PlaylistItem.ID.Valid || r.PlaylistItem.ID.String == "" {
		return state, nil
	}

	playlistItem, err := r.PlaylistItem.toPlaylistItem()
	if err != nil {
		return nil, fmt.Errorf("error mapping playlistItem: %w", err)
	}

	state.CurrentPlaylistItem = playlistItem

	return state, nil
}

// GetPlaybackStateV2 fetches the playback state for a room.
// It will automatically attempt to start playback if the room is idle.
func (c *Client) GetPlaybackStateV2(ctx context.Context, roomID string) (*vibe.PlaybackStateV2, error) {
	span, ctx := tracing.StartSpanFromContext(ctx, "GetPlaybackStateV2")
	defer span.End()

	state, err := c.GetStoredPlaybackStateV2(ctx, roomID)
	if err != nil {
		return nil, fmt.Errorf("error get playback state: %w", err)
	}

	if state.CurrentPlaylistItem != nil {
		return state, nil
	}

	newState, err := c.StartPlaybackIfIdleV2(ctx, roomID)
	if err != nil {
		return nil, fmt.Errorf("error auto-start playback: %w", err)
	}

	return newState, nil
}

// prepareProcessNextExpiredPlaybackV2Stmt prepares the ProcessNextExpiredPlaybackV2Statement.
func (c *Client) prepareProcessNextExpiredPlaybackV2Stmt() error {
	// Rank only playback IDs first. Check the current item, settings and duration
	// while claiming the first eligible row, skipping other workers' locks.
	stmt, err := c.DB.Prepare(`
		WITH listeners_q AS (
			SELECT room_id, COUNT(*) AS listener_count
			FROM room_users
			WHERE last_seen_at > (NOW() AT TIME ZONE 'UTC') - INTERVAL '15 SECONDS'
			AND (is_active_listener OR is_cast_receiver)
			GROUP BY room_id
		),
		due_q AS MATERIALIZED (
			SELECT a.room_id
			FROM playback_state a
			LEFT JOIN listeners_q b ON b.room_id = a.room_id
			-- Bound the range on the partial deadline index. Its lower endpoint
			-- includes invalidated deadlines that need a live duration check.
			WHERE a.is_playing AND COALESCE(a.review_at, '-infinity'::timestamptz)
				BETWEEN '-infinity'::timestamptz AND NOW()
			ORDER BY COALESCE(b.listener_count, 0) DESC, a.updated_at, a.room_id
		),
		locked_playback_q AS (
			SELECT b.room_id, b.current_playlist_item_id, b.remove_on_play
			FROM due_q a
			CROSS JOIN LATERAL (
				SELECT c.room_id, c.current_playlist_item_id, COALESCE(e.remove_on_play, FALSE) AS remove_on_play
				FROM playback_state c
				JOIN rooms d ON d.id = c.room_id
				JOIN room_settings e ON e.room_id = c.room_id
				JOIN playlist_items f ON f.id = c.current_playlist_item_id AND f.room_id = c.room_id
				WHERE c.room_id = a.room_id AND c.is_playing
				AND d.mode IN ('server', 'host')
				AND COALESCE(c.review_at, '-infinity'::timestamptz) <= NOW()
				AND EXTRACT(EPOCH FROM (NOW() - c.updated_at)) * 1000 + c.position_ms >= f.duration::BIGINT * 1000 - 100
				FOR UPDATE OF c SKIP LOCKED
			) b
			LIMIT 1
		),
		cleared_skip_votes_q AS (
			DELETE FROM skip_votes a
			USING locked_playback_q b
			WHERE a.room_id = b.room_id
			AND a.playlist_item_id = b.current_playlist_item_id
			RETURNING 1
		),
		cleared_playlist_item_votes_q AS (
			DELETE FROM playlist_item_votes a
			USING locked_playback_q b
			WHERE a.room_id = b.room_id
			AND a.playlist_item_id = b.current_playlist_item_id
			RETURNING 1
		),
		removed_playlist_item_q AS (
			DELETE FROM playlist_items a
			USING locked_playback_q b
			WHERE b.remove_on_play
			AND a.room_id = b.room_id
			AND a.id = b.current_playlist_item_id
			RETURNING 1
		),
		requeued_playlist_item_q AS (
			UPDATE playlist_items a
			SET added_at = NOW()
			FROM locked_playback_q b
			WHERE NOT b.remove_on_play
			AND a.room_id = b.room_id
			AND a.id = b.current_playlist_item_id
			RETURNING a.id, a.room_id, a.source_type, a.source_id, a.provider_url, a.playback_restriction,
				a.title, a.publisher, a.thumbnail_url, a.duration, a.added_by, a.added_by_nickname, a.added_at
		),
		next_playlist_item_q AS (
			SELECT b.id, a.room_id, b.added_at, b.vote_count
			FROM locked_playback_q a
			CROSS JOIN LATERAL (
				-- Only three candidates can lead after clearing the current item's votes.
				(SELECT d.id, d.added_at, COUNT(*) AS vote_count, MAX(c.created_at) AS last_vote_at
				 FROM playlist_item_votes c
				 JOIN playlist_items d ON d.id = c.playlist_item_id AND d.room_id = c.room_id
				 WHERE c.room_id = a.room_id AND c.playlist_item_id <> a.current_playlist_item_id
				 AND d.source_type = ANY($1::TEXT[])
				 GROUP BY d.id
				 ORDER BY vote_count DESC, last_vote_at, d.added_at, d.id
				 LIMIT 1)
				UNION ALL
				(SELECT c.id, c.added_at, 0, NULL
				 FROM playlist_items c
				 WHERE c.room_id = a.room_id AND c.id <> a.current_playlist_item_id
				 AND c.source_type = ANY($1::TEXT[])
				 ORDER BY c.added_at, c.id
				 LIMIT 1)
				UNION ALL
				SELECT c.id, NOW(), 0, NULL
				FROM playlist_items c
				WHERE NOT a.remove_on_play AND c.id = a.current_playlist_item_id
				AND c.room_id = a.room_id AND c.source_type = ANY($1::TEXT[])
				ORDER BY vote_count DESC, last_vote_at, added_at, id
				LIMIT 1
			) b
		),
		updated_playback_q AS (
			UPDATE playback_state a
			SET current_playlist_item_id = c.id,
			is_playing = c.id IS NOT NULL,
			position_ms = 0,
			updated_at = NOW()
			FROM locked_playback_q b
			LEFT JOIN next_playlist_item_q c ON c.room_id = b.room_id
			WHERE a.room_id = b.room_id
			RETURNING a.room_id, a.current_playlist_item_id, a.is_playing, a.position_ms, a.updated_at
		)
		SELECT
			a.room_id,
			a.current_playlist_item_id,
			a.is_playing,
			a.position_ms,
			a.updated_at,
			b.id,
			b.room_id,
			c.source_type,
			c.source_id,
			c.provider_url,
			c.playback_restriction,
			c.title,
			c.publisher,
			c.thumbnail_url,
			c.duration,
			c.added_by,
			COALESCE(
				d.name,
				c.added_by_nickname
			) AS added_by_nickname,
			b.added_at,
			COALESCE(b.vote_count, 0) AS vote_count,
			(SELECT current_playlist_item_id FROM locked_playback_q) AS previous_playlist_item_id,
			e.id, e.room_id, e.source_type, e.source_id, e.provider_url, e.playback_restriction,
			e.title, e.publisher, e.thumbnail_url, e.duration, e.added_by,
			COALESCE(f.name, e.added_by_nickname), e.added_at,
			-- The requeued item has no votes. Only later unvoted items can
			-- follow it, including legacy items with a NULL timestamp.
			(SELECT COALESCE(SUM(g.item_count), 0)::BIGINT
			 FROM room_playlist_item_counts g
			 WHERE g.room_id = e.room_id AND g.source_type = ANY($1::TEXT[])) AS queue_size,
			(SELECT COUNT(*)
			 FROM playlist_items h
			 WHERE h.room_id = e.room_id AND h.source_type = ANY($1::TEXT[])
			 AND h.id <> e.id AND ((h.added_at, h.id) > (e.added_at, e.id) OR h.added_at IS NULL)
			 AND NOT EXISTS (
			     SELECT 1 FROM playlist_item_votes i
			     WHERE i.room_id = h.room_id AND i.playlist_item_id = h.id
			 )) AS following_items
		FROM updated_playback_q a
		LEFT JOIN next_playlist_item_q b ON b.id = a.current_playlist_item_id
		LEFT JOIN playlist_items c ON c.id = b.id
		LEFT JOIN sessions d ON d.id = c.added_by
		LEFT JOIN requeued_playlist_item_q e ON e.room_id = a.room_id AND e.source_type = ANY($1::TEXT[])
		LEFT JOIN sessions f ON f.id = e.added_by
	`)
	if err != nil {
		return fmt.Errorf("error preparing ProcessNextExpiredPlaybackV2Statement: %w", err)
	}

	c.ProcessNextExpiredPlaybackV2Statement = stmt

	return nil
}

// ProcessNextExpiredPlaybackV2 advances one due room and returns both event updates.
func (c *Client) ProcessNextExpiredPlaybackV2(ctx context.Context) (*vibe.PlaybackReview, error) {
	span, ctx := tracing.StartSpanFromContext(ctx, "ProcessNextExpiredPlaybackV2")
	defer span.End()

	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	r := c.ProcessNextExpiredPlaybackV2Statement.QueryRowContext(
		cctx,
		c.enabledProviders,
	)

	var row playbackReviewRow
	err := row.scan(r)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, internalerror.ErrExpected{
				Err: internalerror.ErrNonRecoverable{
					Err: fmt.Errorf("error no expired playback found"),
				},
			}
		}

		return nil, fmt.Errorf("error scanning expired playback: %w", err)
	}

	state, err := row.Playback.toPlaybackStateV2()
	if err != nil {
		return nil, fmt.Errorf("error converting playback state in ProcessNextExpiredPlaybackV2: %w", err)
	}

	review := vibe.PlaybackReview{
		Playback:               state,
		PreviousPlaylistItemID: row.PreviousPlaylistItemID.String,
	}
	if row.RequeuedItem.ID.Valid {
		item, err := row.RequeuedItem.toPlaylistItem()
		if err != nil {
			return nil, fmt.Errorf("error mapping requeued item in ProcessNextExpiredPlaybackV2: %w", err)
		}
		review.RequeuedItem = vibe.PlaylistItemPositionUpdate{
			PlaylistItem: *item,
			Position:     row.QueueSize - 1 - row.FollowingItems,
			QueueSize:    row.QueueSize,
		}
	}
	return &review, nil
}

type playbackReviewRow struct {
	Playback               playbackPlaylistItemRow
	PreviousPlaylistItemID sql.NullString
	RequeuedItem           playlistItemRow
	QueueSize              int
	FollowingItems         int
}

func (r *playbackReviewRow) scan(row *sql.Row) error {
	err := row.Scan(
		&r.Playback.PlaybackRoomID,
		&r.Playback.PlaybackCurrentPlaylistItemID,
		&r.Playback.PlaybackIsPlaying,
		&r.Playback.PlaybackPositionMs,
		&r.Playback.PlaybackUpdatedAt,
		&r.Playback.PlaylistItem.ID,
		&r.Playback.PlaylistItem.RoomID,
		&r.Playback.PlaylistItem.SourceType,
		&r.Playback.PlaylistItem.SourceID,
		&r.Playback.PlaylistItem.ProviderURL,
		&r.Playback.PlaylistItem.PlaybackRestriction,
		&r.Playback.PlaylistItem.Title,
		&r.Playback.PlaylistItem.Publisher,
		&r.Playback.PlaylistItem.ThumbnailURL,
		&r.Playback.PlaylistItem.Duration,
		&r.Playback.PlaylistItem.AddedBySessionID,
		&r.Playback.PlaylistItem.AddedBy,
		&r.Playback.PlaylistItem.AddedAt,
		&r.Playback.PlaylistItem.VoteCount,
		&r.PreviousPlaylistItemID,
		&r.RequeuedItem.ID,
		&r.RequeuedItem.RoomID,
		&r.RequeuedItem.SourceType,
		&r.RequeuedItem.SourceID,
		&r.RequeuedItem.ProviderURL,
		&r.RequeuedItem.PlaybackRestriction,
		&r.RequeuedItem.Title,
		&r.RequeuedItem.Publisher,
		&r.RequeuedItem.ThumbnailURL,
		&r.RequeuedItem.Duration,
		&r.RequeuedItem.AddedBySessionID,
		&r.RequeuedItem.AddedBy,
		&r.RequeuedItem.AddedAt,
		&r.QueueSize,
		&r.FollowingItems,
	)
	if err != nil {
		return fmt.Errorf("error scanning playback review row: %w", err)
	}
	return nil
}

// prepareUpsertPlaybackStateV2Stmt prepares the UpsertPlaybackStateV2Statement.
func (c *Client) prepareUpsertPlaybackStateV2Stmt() error {
	stmt, err := c.DB.Prepare(`
		INSERT INTO playback_state (room_id, current_playlist_item_id, is_playing, position_ms, updated_at)
			SELECT a.id, $2, $3, $4, CURRENT_TIMESTAMP
			FROM rooms a
			WHERE a.id = $1
			FOR KEY SHARE OF a
			ON CONFLICT(room_id) DO UPDATE SET
			current_playlist_item_id = EXCLUDED.current_playlist_item_id,
			is_playing = EXCLUDED.is_playing,
			position_ms = EXCLUDED.position_ms,
			updated_at = EXCLUDED.updated_at
	`)
	if err != nil {
		return fmt.Errorf("error preparing UpsertPlaybackStateV2Statement: %w", err)
	}

	c.UpsertPlaybackStateV2Statement = stmt

	return nil
}

// UpsertPlaybackStateV2 creates or updates the playback state for a room.
func (c *Client) UpsertPlaybackStateV2(ctx context.Context, state *vibe.PlaybackStateV2) error {
	span, ctx := tracing.StartSpanFromContext(ctx, "UpsertPlaybackStateV2")
	defer span.End()

	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	var currentPlaylistItemID string
	if state.CurrentPlaylistItem != nil {
		currentPlaylistItemID = state.CurrentPlaylistItem.ID
	}

	_, err := c.UpsertPlaybackStateV2Statement.ExecContext(cctx,
		state.RoomID,
		currentPlaylistItemID,
		state.IsPlaying,
		state.PositionMs,
	)
	if err != nil {
		return fmt.Errorf("error upserting playback state: %w", err)
	}

	return nil
}

func (c *Client) prepareAdvancePlaybackV2Stmt() error {
	stmt, err := c.DB.Prepare(`
		WITH locked_playback_q AS (
			SELECT
				a.room_id,
				a.current_playlist_item_id,
				COALESCE(b.remove_on_play, FALSE) AS remove_on_play
			FROM playback_state a
			JOIN room_settings b ON b.room_id = a.room_id
			WHERE a.room_id = $1
			AND require_room_participation(a.room_id, $4)
			AND (
				$3 = ''
				OR EXISTS (
					SELECT 1
					FROM playlist_items c
					WHERE c.room_id = a.room_id
					AND c.id = a.current_playlist_item_id
					AND c.id = $3
					AND c.playback_restriction != ''
				)
			)
			FOR UPDATE OF a SKIP LOCKED
		),
		cleared_skip_votes_q AS (
			DELETE FROM skip_votes a
			USING locked_playback_q b
			WHERE a.room_id = b.room_id
			AND a.playlist_item_id = b.current_playlist_item_id
			RETURNING 1
		),
		cleared_playlist_item_votes_q AS (
			DELETE FROM playlist_item_votes a
			USING locked_playback_q b
			WHERE a.room_id = b.room_id
			AND a.playlist_item_id = b.current_playlist_item_id
			RETURNING 1
		),
		removed_playlist_item_q AS (
			DELETE FROM playlist_items a
			USING locked_playback_q b
			WHERE b.current_playlist_item_id IS NOT NULL
			AND b.remove_on_play
			AND a.room_id = b.room_id
			AND a.id = b.current_playlist_item_id
			RETURNING 1
		),
		requeued_playlist_item_q AS (
			UPDATE playlist_items a
			SET added_at = NOW()
			FROM locked_playback_q b
			WHERE b.current_playlist_item_id IS NOT NULL
			AND NOT b.remove_on_play
			AND a.room_id = b.room_id
			AND a.id = b.current_playlist_item_id
			RETURNING 1
		),
		next_playlist_item_q AS (
			SELECT b.id, a.room_id, b.added_at, b.vote_count
			FROM locked_playback_q a
			CROSS JOIN LATERAL (
				-- Only three candidates can lead after clearing the current item's votes.
				(SELECT d.id, d.added_at, COUNT(*) AS vote_count, MAX(c.created_at) AS last_vote_at
				 FROM playlist_item_votes c
				 JOIN playlist_items d ON d.id = c.playlist_item_id AND d.room_id = c.room_id
				 WHERE c.room_id = a.room_id AND c.playlist_item_id IS DISTINCT FROM a.current_playlist_item_id
				 AND d.source_type = ANY($2::TEXT[])
				 GROUP BY d.id
				 ORDER BY vote_count DESC, last_vote_at, d.added_at, d.id
				 LIMIT 1)
				UNION ALL
				(SELECT c.id, c.added_at, 0, NULL
				 FROM playlist_items c
				 WHERE c.room_id = a.room_id AND c.id IS DISTINCT FROM a.current_playlist_item_id
				 AND c.source_type = ANY($2::TEXT[])
				 ORDER BY c.added_at, c.id
				 LIMIT 1)
				UNION ALL
				SELECT c.id, NOW(), 0, NULL
				FROM playlist_items c
				WHERE $3 = '' AND NOT a.remove_on_play AND c.id = a.current_playlist_item_id
				AND c.room_id = a.room_id AND c.source_type = ANY($2::TEXT[])
				ORDER BY vote_count DESC, last_vote_at, added_at, id
				LIMIT 1
			) b
		),
		updated_playback_q AS (
			UPDATE playback_state a
			SET current_playlist_item_id = c.id,
			is_playing = c.id IS NOT NULL,
			position_ms = 0,
			updated_at = NOW()
			FROM locked_playback_q b
			LEFT JOIN next_playlist_item_q c ON c.room_id = b.room_id
			WHERE a.room_id = b.room_id
			RETURNING a.room_id, a.current_playlist_item_id, a.is_playing, a.position_ms, a.updated_at
		)
		SELECT
			a.room_id,
			a.current_playlist_item_id,
			a.is_playing,
			a.position_ms,
			a.updated_at,
			b.id,
			b.room_id,
			c.source_type,
			c.source_id,
			c.provider_url,
			c.playback_restriction,
			c.title,
			c.publisher,
			c.thumbnail_url,
			c.duration,
			c.added_by,
			COALESCE(
				d.name,
				c.added_by_nickname
			) AS added_by_nickname,
			b.added_at,
			COALESCE(b.vote_count, 0) AS vote_count,
			(SELECT current_playlist_item_id FROM locked_playback_q) AS previous_playlist_item_id
		FROM updated_playback_q a
		LEFT JOIN next_playlist_item_q b ON b.id = a.current_playlist_item_id
		LEFT JOIN playlist_items c ON c.id = b.id
		LEFT JOIN sessions d ON d.id = c.added_by
	`)
	if err != nil {
		return fmt.Errorf("error preparing AdvancePlaybackV2Statement: %w", err)
	}

	c.AdvancePlaybackV2Statement = stmt

	return nil
}

// AdvancePlaybackV2 skips the current track to the next one in the queue (internal).
func (c *Client) AdvancePlaybackV2(ctx context.Context, roomID, restrictedPlaylistItemID, userID string) (*vibe.PlaybackAdvanceV2, error) {
	span, ctx := tracing.StartSpanFromContext(ctx, "AdvancePlaybackV2")
	defer span.End()

	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	r := c.AdvancePlaybackV2Statement.QueryRowContext(
		cctx,
		roomID,
		c.enabledProviders,
		restrictedPlaylistItemID,
		userID,
	)

	var row playbackAdvanceRow
	err := row.scan(r)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			if restrictedPlaylistItemID != "" {
				return &vibe.PlaybackAdvanceV2{Playback: &vibe.PlaybackStateV2{}}, nil
			}

			state, err := c.GetStoredPlaybackStateV2(ctx, roomID)
			if err != nil {
				return nil, fmt.Errorf("error getting playback state in AdvancePlaybackV2: %w", err)
			}
			if state.IsEmpty() {
				state.SetIdle(roomID)
			}
			return &vibe.PlaybackAdvanceV2{Playback: state}, nil
		}
		return nil, fmt.Errorf("error scanning playback state in AdvancePlaybackV2: %w", err)
	}

	state, err := row.Playback.toPlaybackStateV2()
	if err != nil {
		return nil, fmt.Errorf("error converting playback state in AdvancePlaybackV2: %w", err)
	}

	return &vibe.PlaybackAdvanceV2{
		Playback:               state,
		PreviousPlaylistItemID: row.PreviousPlaylistItemID.String,
	}, nil
}

type playbackAdvanceRow struct {
	Playback               playbackPlaylistItemRow
	PreviousPlaylistItemID sql.NullString
}

func (r *playbackAdvanceRow) scan(row *sql.Row) error {
	err := row.Scan(
		&r.Playback.PlaybackRoomID,
		&r.Playback.PlaybackCurrentPlaylistItemID,
		&r.Playback.PlaybackIsPlaying,
		&r.Playback.PlaybackPositionMs,
		&r.Playback.PlaybackUpdatedAt,
		&r.Playback.PlaylistItem.ID,
		&r.Playback.PlaylistItem.RoomID,
		&r.Playback.PlaylistItem.SourceType,
		&r.Playback.PlaylistItem.SourceID,
		&r.Playback.PlaylistItem.ProviderURL,
		&r.Playback.PlaylistItem.PlaybackRestriction,
		&r.Playback.PlaylistItem.Title,
		&r.Playback.PlaylistItem.Publisher,
		&r.Playback.PlaylistItem.ThumbnailURL,
		&r.Playback.PlaylistItem.Duration,
		&r.Playback.PlaylistItem.AddedBySessionID,
		&r.Playback.PlaylistItem.AddedBy,
		&r.Playback.PlaylistItem.AddedAt,
		&r.Playback.PlaylistItem.VoteCount,
		&r.PreviousPlaylistItemID,
	)
	if err != nil {
		return fmt.Errorf("error scanning playback advance row: %w", err)
	}

	return nil
}

func (c *Client) SkipRestrictedPlaylistItem(
	ctx context.Context,
	roomID string,
	playlistItemID string,
) (*vibe.PlaybackAdvanceV2, error) {
	span, ctx := tracing.StartSpanFromContext(ctx, "SkipRestrictedPlaylistItem")
	defer span.End()

	advance, err := c.AdvancePlaybackV2(ctx, roomID, playlistItemID, "")
	if err != nil {
		return nil, fmt.Errorf("error skipping restricted playlistItem: %w", err)
	}

	return advance, nil
}

// UpdatePlaybackV2 updates the playback state based on the action (play/pause/seek).
func (c *Client) UpdatePlaybackV2(ctx context.Context, roomID string, userID string, action string, positionMs int) (*vibe.PlaybackStateV2, error) {
	span, ctx := tracing.StartSpanFromContext(ctx, "UpdatePlaybackV2")
	defer span.End()

	err := c.checkHostPermissions(ctx, roomID, userID)
	if err != nil {
		return nil, fmt.Errorf("error checking host permissions in update playback in %s: %w", roomID, err)
	}

	state, err := c.GetPlaybackStateV2(ctx, roomID)
	if err != nil {
		return nil, fmt.Errorf("error getting playback state in UpdatePlaybackV2: %w", err)
	}

	switch action {
	case vibe.RoomActionPlay:
		state.IsPlaying = true
		if state.CurrentPlaylistItem != nil {
			break
		}

		state, err = c.StartPlaybackIfIdleV2(ctx, roomID)
		if err != nil {
			return nil, fmt.Errorf("error starting playback in UpdatePlaybackV2: %w", err)
		}

		if state.CurrentPlaylistItem == nil {
			state.IsPlaying = false
		}

		return state, nil
	case vibe.RoomActionPause:
		if state.IsPlaying {
			elapsed := time.Since(state.UpdatedAt).Milliseconds()
			state.PositionMs = state.PositionMs + int(elapsed)
		}
		state.IsPlaying = false
	case vibe.RoomActionSeek:
		state.PositionMs = positionMs
	default:
		return nil, fmt.Errorf("error invalid action in UpdatePlaybackV2: %s", action)
	}

	state.UpdatedAt = time.Now()

	err = c.UpsertPlaybackStateV2(ctx, state)
	if err != nil {
		return nil, fmt.Errorf("error upserting playback state in UpdatePlaybackV2: %w", err)
	}

	return state, nil
}

func (c *Client) prepareTryStartPlaybackV2Stmt() error {
	stmt, err := c.DB.Prepare(`
		WITH locked_playback_q AS (
			SELECT a.id AS room_id
			FROM rooms a
			LEFT JOIN playback_state b ON b.room_id = a.id
			WHERE a.id = $1
			AND (
				b.current_playlist_item_id IS NULL
				OR NOT EXISTS (
					SELECT 1
					FROM playlist_items c
					WHERE c.room_id = b.room_id
					AND c.id = b.current_playlist_item_id
					AND c.source_type = ANY($2::TEXT[])
				)
			)
			FOR UPDATE OF a SKIP LOCKED
		),
		next_playlist_item_q AS (
			SELECT b.id, a.room_id, b.added_at, b.vote_count
			FROM locked_playback_q a
			CROSS JOIN LATERAL (
				(SELECT d.id, d.added_at, COUNT(*) AS vote_count, MAX(c.created_at) AS last_vote_at
				 FROM playlist_item_votes c
				 JOIN playlist_items d ON d.id = c.playlist_item_id AND d.room_id = c.room_id
				 WHERE c.room_id = a.room_id AND d.source_type = ANY($2::TEXT[])
				 GROUP BY d.id
				 ORDER BY vote_count DESC, last_vote_at, d.added_at, d.id
				 LIMIT 1)
				UNION ALL
				(SELECT c.id, c.added_at, 0, NULL
				 FROM playlist_items c
				 WHERE c.room_id = a.room_id AND c.source_type = ANY($2::TEXT[])
				 ORDER BY c.added_at, c.id
				 LIMIT 1)
				ORDER BY vote_count DESC, last_vote_at, added_at, id
				LIMIT 1
			) b
		),
		updated_playback_q AS (
			INSERT INTO playback_state (room_id, current_playlist_item_id, is_playing, position_ms, updated_at)
			SELECT room_id, id, TRUE, 0, NOW()
			FROM next_playlist_item_q
			ON CONFLICT (room_id) DO UPDATE
			SET current_playlist_item_id = EXCLUDED.current_playlist_item_id,
				is_playing = TRUE,
				position_ms = 0,
				updated_at = EXCLUDED.updated_at
			WHERE playback_state.current_playlist_item_id IS NULL
			OR NOT EXISTS (
				SELECT 1 FROM playlist_items a
				WHERE a.room_id = playback_state.room_id
				AND a.id = playback_state.current_playlist_item_id
				AND a.source_type = ANY($2::TEXT[])
			)
			RETURNING room_id, current_playlist_item_id, is_playing, position_ms, updated_at
		)
		SELECT
			a.room_id,
			a.current_playlist_item_id,
			a.is_playing,
			a.position_ms,
			a.updated_at,
			b.id,
			b.room_id,
			c.source_type,
			c.source_id,
			c.provider_url,
			c.playback_restriction,
			c.title,
			c.publisher,
			c.thumbnail_url,
			c.duration,
			c.added_by,
			COALESCE(
				d.name,
				c.added_by_nickname
			) AS added_by_nickname,
			b.added_at,
			COALESCE(b.vote_count, 0) AS vote_count
		FROM updated_playback_q a
		JOIN next_playlist_item_q b ON b.id = a.current_playlist_item_id
		JOIN playlist_items c ON c.id = b.id
		LEFT JOIN sessions d ON d.id = c.added_by
	`)
	if err != nil {
		return fmt.Errorf("error preparing TryStartPlaybackV2Statement: %w", err)
	}

	c.TryStartPlaybackV2Statement = stmt

	return nil
}

// TryStartPlaybackV2 returns an empty state when no track was started.
func (c *Client) TryStartPlaybackV2(ctx context.Context, roomID string) (*vibe.PlaybackStateV2, error) {
	span, ctx := tracing.StartSpanFromContext(ctx, "TryStartPlaybackV2")
	defer span.End()

	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	r := c.TryStartPlaybackV2Statement.QueryRowContext(
		cctx,
		roomID,
		c.enabledProviders,
	)

	var row playbackPlaylistItemRow
	err := row.scan(r)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return &vibe.PlaybackStateV2{}, nil
		}
		return nil, fmt.Errorf("error scanning playback state in TryStartPlaybackV2: %w", err)
	}

	state, err := row.toPlaybackStateV2()
	if err != nil {
		return nil, fmt.Errorf("error converting playback state in TryStartPlaybackV2: %w", err)
	}

	return state, nil
}

// StartPlaybackIfIdleV2 attempts to start playback if the room is currently idle.
// It returns the new state if it successfully started playback, or the current state if it didn't.
func (c *Client) StartPlaybackIfIdleV2(ctx context.Context, roomID string) (*vibe.PlaybackStateV2, error) {
	span, ctx := tracing.StartSpanFromContext(ctx, "StartPlaybackIfIdleV2")
	defer span.End()

	startedState, err := c.TryStartPlaybackV2(ctx, roomID)
	if err != nil {
		return nil, fmt.Errorf("error starting playback if idle in StartPlaybackIfIdleV2: %w", err)
	}

	if startedState.IsEmpty() || startedState.CurrentPlaylistItem == nil {
		state, err := c.GetStoredPlaybackStateV2(ctx, roomID)
		if err != nil {
			return nil, fmt.Errorf("error getting playback state in StartPlaybackIfIdleV2: %w", err)
		}
		if state.IsEmpty() {
			state.SetIdle(roomID)
		}
		return state, nil
	}

	return startedState, nil
}

func (c *Client) checkHostPermissions(ctx context.Context, roomID, userID string) error {
	span, ctx := tracing.StartSpanFromContext(ctx, "checkHostPermissions")
	defer span.End()

	if userID == "" {
		return nil
	}

	room, err := c.GetRoomV2(ctx, roomID, userID)
	if err != nil {
		return fmt.Errorf("error getting room in check host permission in %s for %s: %w", roomID, userID, err)
	}

	if room.Mode != vibe.RoomModeHost {
		return fmt.Errorf("error shared playback controls are unavailable in server mode")
	}

	if room.HostID == userID {
		return nil
	}

	return internalerror.ErrorCodeWrapper{
		Err: fmt.Errorf("error only the host can perform this action in %s for %s", roomID, userID),
		ResponseBody: internalerror.ErrorCodeResponseBody{
			Namespace: "vibes-backend",
			Error:     "playback_host_required",
			Message:   "Only the host can seek, play or pause for everyone in this room.",
			Propagate: true,
		},
		StatusCode: http.StatusForbidden,
	}
}
