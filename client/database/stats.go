package database

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/zoff-music/vibes-backend/monitoring/tracing"
	"github.com/zoff-music/vibes-backend/vibe"
)

func (c *Client) prepareGetStatsV2Stmt() error {
	stmt, err := c.DB.Prepare(`
		WITH selected_rooms_q AS NOT MATERIALIZED (
			SELECT id, admin_password_hash
			FROM rooms
			WHERE $1::TEXT = '' OR room_type = NULLIF($1::TEXT, '')::room_type
		), listeners_q AS (
			SELECT a.room_id, GREATEST(
				COUNT(*) FILTER (WHERE a.is_active_listener AND NOT a.is_cast_receiver),
				LEAST(COUNT(*) FILTER (WHERE a.is_cast_receiver), 1)
			) AS listener_count
			FROM room_users a
			JOIN selected_rooms_q b ON b.id = a.room_id
			WHERE a.last_seen_at > (NOW() AT TIME ZONE 'UTC') - INTERVAL '15 SECONDS'
			GROUP BY a.room_id
		)
		-- Keep listener totals independent of the number of providers in a room.
		SELECT (SELECT COALESCE(SUM(listener_count), 0) FROM listeners_q) AS total_listeners,
			COALESCE(SUM(b.item_count), 0) AS total_playlist_items,
			-- Room IDs use exact equality. Avoid locale sorting for provider duplicates.
			COUNT(DISTINCT a.id COLLATE "C") FILTER (
				WHERE b.item_count > 0 OR (
					COALESCE(a.admin_password_hash, '') != ''
					AND a.id IN (SELECT room_id FROM room_settings WHERE remove_on_play)
				)
			) AS total_rooms
		FROM selected_rooms_q a
		LEFT JOIN room_playlist_item_counts b ON b.room_id = a.id
	`)
	if err != nil {
		return fmt.Errorf("error preparing GetStatsV2Statement: %w", err)
	}
	c.GetStatsV2Statement = stmt
	return nil
}

// GetStatsV2 returns usage statistics, optionally restricted to a room type.
func (c *Client) GetStatsV2(ctx context.Context, roomType vibe.RoomType) (*vibe.StatsV2, error) {
	span, ctx := tracing.StartSpanFromContext(ctx, "GetStatsV2")
	defer span.End()

	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	row := c.GetStatsV2Statement.QueryRowContext(cctx, roomType)

	var statsRow statsRow
	err := statsRow.scan(row)
	if err != nil {
		return nil, fmt.Errorf("error scanning stats in GetStatsV2: %w", err)
	}

	stats, err := statsRow.toStatsV2()
	if err != nil {
		return nil, fmt.Errorf("error mapping stats: %w", err)
	}

	return stats, nil
}

type statsRow struct {
	TotalListeners     sql.NullInt64
	TotalPlaylistItems sql.NullInt64
	TotalRooms         sql.NullInt64
}

func (s *statsRow) scan(row *sql.Row) error {
	err := row.Scan(
		&s.TotalListeners,
		&s.TotalPlaylistItems,
		&s.TotalRooms,
	)
	if err != nil {
		return fmt.Errorf("error scanning stats in scan: %w", err)
	}

	return nil
}

func (s *statsRow) toStatsV2() (*vibe.StatsV2, error) {
	return &vibe.StatsV2{
		TotalListeners:     int(s.TotalListeners.Int64),
		TotalPlaylistItems: int(s.TotalPlaylistItems.Int64),
		TotalRooms:         int(s.TotalRooms.Int64),
	}, nil
}
