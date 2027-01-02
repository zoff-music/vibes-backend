package database

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/zoff-music/vibes-backend/monitoring/tracing"
	"github.com/zoff-music/vibes-backend/vibe"
)

func (c *Client) prepareGetItemsV3Stmt() error {
	// Votes can only move an item ahead of unvoted items. The first N results
	// therefore come from the voted items and the N oldest eligible items.
	stmt, err := c.DB.Prepare(`
		WITH provider_items_q AS NOT MATERIALIZED (
			SELECT a.id, a.added_at
			FROM playlist_items a
			WHERE a.room_id = $1
				AND a.source_type = ANY($2::TEXT[])
				AND ($5 = '' OR a.source_type = $5)
		), eligible_q AS NOT MATERIALIZED (
			SELECT a.id, a.added_at FROM provider_items_q a
			WHERE NOT $6 OR a.id IS DISTINCT FROM (
				SELECT current_playlist_item_id FROM playback_state WHERE room_id = $1
			)
		), votes_q AS (
			SELECT a.playlist_item_id, COUNT(*)::INT AS vote_count, MAX(a.created_at) AS last_vote_at
			FROM playlist_item_votes a
			WHERE a.room_id = $1
			GROUP BY a.playlist_item_id
		), oldest_q AS (
			SELECT a.id, a.added_at
			FROM eligible_q a
			ORDER BY a.added_at, a.id
			LIMIT NULLIF($4::BIGINT, 0)
		), candidates_q AS (
			SELECT a.id, a.added_at, b.vote_count, b.last_vote_at
			FROM eligible_q a
			JOIN votes_q b ON b.playlist_item_id = a.id
			UNION ALL
			SELECT a.id, a.added_at, 0, NULL
			FROM oldest_q a
			WHERE a.id NOT IN (SELECT b.playlist_item_id FROM votes_q b)
		), numbered_q AS (
			SELECT a.id, a.vote_count, ROW_NUMBER() OVER (
				ORDER BY a.vote_count DESC, a.last_vote_at ASC, a.added_at ASC, a.id ASC
			) AS row_number
			FROM candidates_q a
		), totals_q AS (
			SELECT COALESCE(SUM(a.item_count), 0)::BIGINT - CASE WHEN $6 AND EXISTS (
				SELECT 1 FROM playback_state b
				JOIN provider_items_q c ON c.id = b.current_playlist_item_id
				WHERE b.room_id = $1
			) THEN 1 ELSE 0 END AS total
			FROM room_playlist_item_counts a
			WHERE a.room_id = $1 AND a.source_type = ANY($2::TEXT[])
			AND ($5 = '' OR a.source_type = $5)
		)
		SELECT
			c.id,
			c.room_id,
			c.source_type,
			c.source_id,
			c.provider_url,
			c.playback_restriction,
			c.title,
			c.publisher,
			c.thumbnail_url,
			c.duration,
			c.added_by,
			COALESCE(d.name, c.added_by_nickname) AS added_by_nickname,
			c.added_at,
			b.vote_count,
			b.row_number::INT,
			a.total
		FROM totals_q a
		LEFT JOIN numbered_q b
			ON ($3 = 0 OR b.row_number >= $3)
			AND ($4 = 0 OR b.row_number <= $4)
		LEFT JOIN playlist_items c ON c.id = b.id
		LEFT JOIN sessions d ON d.id = c.added_by
		ORDER BY b.row_number
	`)
	if err != nil {
		return fmt.Errorf("error preparing GetItemsV3Statement: %w", err)
	}

	c.GetItemsV3Statement = stmt

	return nil
}

func (c *Client) GetItemsV3(ctx context.Context, roomID string, search vibe.ItemSearchV3) (*vibe.ItemResultV3, error) {
	span, ctx := tracing.StartSpanFromContext(ctx, "GetItemsV3")
	defer span.End()

	// Full room loads need exactly the same ranked queue as an SSE snapshot.
	// Avoid numbering every row and looking each item up again by primary key.
	if search == (vibe.ItemSearchV3{}) {
		items, err := c.GetPlaylistItems(ctx, roomID)
		if err != nil {
			return nil, fmt.Errorf("error fetching full queue in GetItemsV3: %w", err)
		}
		result := vibe.ItemResultV3{Data: items, Count: len(items), To: len(items), Total: len(items)}
		if len(items) > 0 {
			result.From = 1
		}
		return &result, nil
	}

	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	rows, err := c.GetItemsV3Statement.QueryContext(
		cctx,
		roomID,
		c.enabledProviders,
		search.From,
		search.To,
		search.SourceType,
		search.ExcludeCurrent,
	)
	if err != nil {
		return nil, fmt.Errorf("error fetching items in GetItemsV3: %w", err)
	}
	defer closeRows(rows)

	result := vibe.ItemResultV3{
		Data:    []vibe.PlaylistItem{},
		ReqFrom: search.From,
		ReqTo:   search.To,
	}

	for rows.Next() {
		var row itemV3Row

		err = row.scanRows(rows)
		if err != nil {
			return nil, fmt.Errorf("error scanning item in GetItemsV3: %w", err)
		}

		result.Total = row.Total
		if !row.ID.Valid {
			continue
		}

		item, err := row.toPlaylistItem()
		if err != nil {
			return nil, fmt.Errorf("error mapping item in GetItemsV3: %w", err)
		}

		position := int(row.Position.Int32)
		if len(result.Data) == 0 {
			result.From = position
		}

		result.To = position
		result.Data = append(result.Data, *item)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("error iterating items in GetItemsV3: %w", err)
	}

	result.Count = len(result.Data)

	return &result, nil
}

type itemV3Row struct {
	playlistItemRow
	Position sql.NullInt32
	Total    int
}

func (r *itemV3Row) scanRows(rows *sql.Rows) error {
	err := rows.Scan(
		&r.ID,
		&r.RoomID,
		&r.SourceType,
		&r.SourceID,
		&r.ProviderURL,
		&r.PlaybackRestriction,
		&r.Title,
		&r.Publisher,
		&r.ThumbnailURL,
		&r.Duration,
		&r.AddedBySessionID,
		&r.AddedBy,
		&r.AddedAt,
		&r.VoteCount,
		&r.Position,
		&r.Total,
	)
	if err != nil {
		return fmt.Errorf("error scanning item v3 row: %w", err)
	}

	return nil
}

func (c *Client) prepareGetRoomsV3Stmt() error {
	stmt, err := c.DB.Prepare(`
		WITH selected_rooms_q AS (
			SELECT a.id, a.name, a.room_type, (
				SELECT COALESCE(SUM(c.item_count), 0) FROM room_playlist_item_counts c
				WHERE c.room_id = a.id AND c.source_type = ANY($3::TEXT[])
			) AS playlist_item_count
			FROM rooms a
			JOIN room_settings b ON b.room_id = a.id
			WHERE NOT a.flagged AND a.id = ANY($1::TEXT[])
			UNION ALL
			SELECT a.id, a.name, a.room_type, b.playlist_item_count
			FROM rooms a
			CROSS JOIN LATERAL (
				SELECT SUM(c.item_count) AS playlist_item_count FROM room_playlist_item_counts c
				WHERE c.room_id = a.id AND c.source_type = ANY($3::TEXT[])
				HAVING SUM(c.item_count) > 0
			) b
			WHERE CARDINALITY($1::TEXT[]) = 0
			AND a.id = ANY(ARRAY(SELECT room_id FROM room_settings WHERE is_public))
			AND NOT a.flagged
			AND a.admin_password_hash IS NOT NULL
			AND a.admin_password_hash != ''
		),
		participants_q AS (
			SELECT
				a.room_id,
				COUNT(*) FILTER (WHERE a.is_active_listener AND NOT a.is_cast_receiver) AS listeners,
				COUNT(*) FILTER (WHERE a.is_cast_receiver) AS receivers
			FROM room_users a
			JOIN selected_rooms_q b ON b.id = a.room_id
			WHERE a.last_seen_at >= $2
			GROUP BY a.room_id
		),
		page_q AS (
			SELECT
				a.id,
				a.name,
				a.room_type,
				CASE
					WHEN b.listeners = 0 AND b.receivers > 0 THEN 1
					ELSE COALESCE(b.listeners, 0)
				END AS listener_count,
				a.playlist_item_count,
				ARRAY_POSITION($1::TEXT[], a.id) AS request_position
			FROM selected_rooms_q a
			LEFT JOIN participants_q b ON b.room_id = a.id
			ORDER BY request_position, listener_count DESC, playlist_item_count DESC, a.id DESC
			OFFSET $4 LIMIT $5
		),
		totals_q AS (
			SELECT COUNT(*) AS total FROM selected_rooms_q
		)
		SELECT
			b.id,
			b.name,
			b.room_type,
			b.listener_count,
			b.playlist_item_count,
			a.total,
			c.is_playing,
			d.id,
			d.source_type,
			d.source_id,
			d.provider_url,
			d.title,
			d.publisher,
			d.thumbnail_url,
			d.duration,
			d.added_at,
			d.playback_restriction
		FROM totals_q a
		LEFT JOIN page_q b ON TRUE
		LEFT JOIN playback_state c ON c.room_id = b.id
		LEFT JOIN playlist_items d
			ON d.room_id = b.id
			AND d.id = c.current_playlist_item_id
			AND d.source_type = ANY($3::TEXT[])
		ORDER BY b.request_position, b.listener_count DESC, b.playlist_item_count DESC, b.id DESC
	`)
	if err != nil {
		return fmt.Errorf("error preparing GetRoomsV3Statement: %w", err)
	}
	c.GetRoomsV3Statement = stmt
	return nil
}

func (c *Client) GetRoomsV3(ctx context.Context, search vibe.RoomsSearchV3) (*vibe.PublicRoomResultV3, error) {
	span, ctx := tracing.StartSpanFromContext(ctx, "GetRoomsV3")
	defer span.End()
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ids := search.IDs
	if ids == nil {
		ids = make([]string, 0)
	}
	rows, err := c.GetRoomsV3Statement.QueryContext(cctx, ids, time.Now().UTC().Add(-15*time.Second), c.enabledProviders, search.From, search.To-search.From+1)
	if err != nil {
		return nil, fmt.Errorf("error fetching rooms in GetRoomsV3: %w", err)
	}
	defer closeRows(rows)
	result := vibe.PublicRoomResultV3{Rooms: make([]vibe.PublicRoomV3, 0), From: search.From, To: search.From}
	for rows.Next() {
		var row publicRoomResultRow
		err = row.scanRows(rows)
		if err != nil {
			return nil, fmt.Errorf("error scanning room in GetRoomsV3: %w", err)
		}
		result.Total = int(row.Total.Int64)
		if !row.ID.Valid {
			continue
		}
		room, err := row.toPublicRoomV3()
		if err != nil {
			return nil, fmt.Errorf("error mapping room in GetRoomsV3: %w", err)
		}
		result.Rooms = append(result.Rooms, *room)
	}
	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("error iterating rooms in GetRoomsV3: %w", err)
	}
	result.Count = len(result.Rooms)
	if result.Count > 0 {
		result.To = result.From + result.Count - 1
	}
	return &result, nil
}
