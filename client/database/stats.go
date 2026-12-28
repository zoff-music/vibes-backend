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
		WITH selected_rooms_q AS (
			SELECT id, admin_password_hash FROM rooms
			WHERE $1::TEXT = '' OR room_type::TEXT = $1
		), playlist_counts_q AS (
			SELECT room_id, SUM(item_count) AS item_count
			FROM room_playlist_item_counts
			WHERE room_id IN (SELECT id FROM selected_rooms_q)
			GROUP BY room_id
		), room_listener_counts_q AS (
			SELECT
				room_id,
				COUNT(*) FILTER (
					WHERE is_active_listener AND NOT is_cast_receiver
				) AS active_listeners,
				COUNT(*) FILTER (
					WHERE is_cast_receiver
				) AS active_cast_receivers
			FROM room_users
			WHERE last_seen_at > (NOW() AT TIME ZONE 'UTC') - INTERVAL '15 SECONDS'
				AND room_id IN (SELECT id FROM selected_rooms_q)
			GROUP BY room_id
		)
		SELECT COALESCE(
			SUM(
				CASE
					WHEN active_listeners = 0 AND active_cast_receivers > 0 THEN 1
					ELSE active_listeners
				END
			),
			0
		) AS total_listeners,
		(SELECT COALESCE(SUM(item_count), 0) FROM playlist_counts_q) AS total_playlist_items,
		(
			SELECT COUNT(*)
			FROM selected_rooms_q a
			LEFT JOIN playlist_counts_q b ON b.room_id = a.id
			WHERE b.item_count > 0 OR (
				COALESCE(a.admin_password_hash, '') != ''
				AND EXISTS (
					SELECT 1 FROM room_settings c
					WHERE c.room_id = a.id AND c.remove_on_play
				)
			)
		) AS total_rooms
		FROM room_listener_counts_q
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
