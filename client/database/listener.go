package database

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/zoff-music/vibes-backend/monitoring/tracing"
	"github.com/zoff-music/vibes-backend/vibe"
)

func (c *Client) prepareCreateListenerUsageStmt() error {
	stmt, err := c.DB.Prepare(`
		WITH deleted_q AS (
			DELETE FROM listener_usage
			WHERE created_at < NOW() - INTERVAL '32 DAYS'
		), deleted_rooms_q AS (
			DELETE FROM room_listener_usage
			WHERE created_at < NOW() - INTERVAL '32 DAYS'
		),
		room_listener_counts_q AS (
			SELECT
				room_id,
				COUNT(*) FILTER (
					WHERE is_active_listener
					AND NOT is_cast_receiver
				) AS active_listeners,
				COUNT(*) FILTER (
					WHERE is_cast_receiver
				) AS active_cast_receivers
			FROM room_users
			WHERE last_seen_at > NOW() - INTERVAL '15 SECONDS'
			GROUP BY room_id
		),
		listener_usage_q AS (
			SELECT COALESCE(
				SUM(
					CASE
						WHEN active_listeners = 0
							AND active_cast_receivers > 0
							THEN 1
						ELSE active_listeners
					END
				),
				0
			) AS listener_count
			FROM room_listener_counts_q
		), recorded_q AS (
			INSERT INTO listener_usage (listener_count, created_at)
			SELECT listener_count, DATE_TRUNC('MINUTE', NOW())
			FROM listener_usage_q
			WHERE listener_count > 0
			ON CONFLICT (created_at) DO NOTHING
			RETURNING created_at
		)
		INSERT INTO room_listener_usage (room_id, created_at, listener_count)
		SELECT a.room_id, b.created_at,
			CASE
				WHEN a.active_listeners = 0 AND a.active_cast_receivers > 0 THEN 1
				ELSE a.active_listeners
			END
		FROM room_listener_counts_q a
		CROSS JOIN recorded_q b
	`)
	if err != nil {
		return fmt.Errorf("error preparing CreateListenerUsageStatement: %w", err)
	}

	c.CreateListenerUsageStatement = stmt
	return nil
}

func (c *Client) CreateListenerUsage(ctx context.Context) error {
	span, ctx := tracing.StartSpanFromContext(ctx, "CreateListenerUsage")
	defer span.End()

	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	_, err := c.CreateListenerUsageStatement.ExecContext(cctx)
	if err != nil {
		return fmt.Errorf(
			"error creating listener usage in CreateListenerUsage: %w",
			err,
		)
	}

	return nil
}

func (c *Client) prepareListAdminListenerUsageStmt() error {
	stmt, err := c.DB.Prepare(`
		WITH windows_q (period, starts_at, granularity, step, window_order) AS (
			VALUES
				('hour', DATE_TRUNC('HOUR', NOW(), 'UTC'), 'minute', INTERVAL '1 MINUTE', 1),
				('day', DATE_TRUNC('DAY', NOW(), 'UTC'), 'hour', INTERVAL '1 HOUR', 2),
				('week', DATE_TRUNC('WEEK', NOW(), 'UTC'), 'day', INTERVAL '1 DAY', 3),
				('month', DATE_TRUNC('MONTH', NOW(), 'UTC'), 'day', INTERVAL '1 DAY', 4)
		), bounds_q AS (
			SELECT MAX(created_at) AS ends_at FROM listener_usage
		), buckets_q AS (
			SELECT a.period, a.step, a.window_order, c.bucket
			FROM windows_q a
			CROSS JOIN bounds_q b
			CROSS JOIN LATERAL GENERATE_SERIES(
				a.starts_at, DATE_TRUNC(a.granularity, b.ends_at, 'UTC'), a.step, 'UTC'
			) c(bucket)
		)
		SELECT a.period, a.bucket AS recorded_at, b.listener_count
		FROM buckets_q a
		JOIN LATERAL (
			SELECT MAX(b.listener_count) AS listener_count
			FROM listener_usage b
			WHERE b.created_at >= a.bucket
			AND b.created_at < ((a.bucket AT TIME ZONE 'UTC') + a.step) AT TIME ZONE 'UTC'
			HAVING COUNT(*) > 0
		) b ON TRUE
		ORDER BY a.window_order, a.bucket
	`)
	if err != nil {
		return fmt.Errorf(
			"error preparing ListAdminListenerUsageStatement: %w",
			err,
		)
	}

	c.ListAdminListenerUsageStatement = stmt
	return nil
}

func (c *Client) ListAdminListenerUsage(
	ctx context.Context,
) ([]vibe.ListenerUsagePoint, error) {
	span, ctx := tracing.StartSpanFromContext(ctx, "ListAdminListenerUsage")
	defer span.End()

	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	rows, err := c.ListAdminListenerUsageStatement.QueryContext(cctx)
	if err != nil {
		return nil, fmt.Errorf(
			"error listing admin listener usage in ListAdminListenerUsage: %w",
			err,
		)
	}
	defer rows.Close()

	points := make([]vibe.ListenerUsagePoint, 0)
	for rows.Next() {
		var row listenerUsageRow
		err = row.scanRows(rows)
		if err != nil {
			return nil, fmt.Errorf(
				"error scanning admin listener usage in ListAdminListenerUsage: %w",
				err,
			)
		}

		point, err := row.toListenerUsagePoint()
		if err != nil {
			return nil, fmt.Errorf("error converting listener usage in ListAdminListenerUsage: %w", err)
		}

		points = append(points, *point)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf(
			"error iterating admin listener usage in ListAdminListenerUsage: %w",
			err,
		)
	}

	return points, nil
}

type listenerUsageRow struct {
	Window    sql.NullString
	Timestamp sql.NullTime
	Listeners sql.NullInt64
}

func (r *listenerUsageRow) scanRows(rows *sql.Rows) error {
	err := rows.Scan(
		&r.Window,
		&r.Timestamp,
		&r.Listeners,
	)
	if err != nil {
		return fmt.Errorf("error scanning listener usage row: %w", err)
	}

	return nil
}

func (r *listenerUsageRow) toListenerUsagePoint() (*vibe.ListenerUsagePoint, error) {
	return &vibe.ListenerUsagePoint{
		Window:    r.Window.String,
		Timestamp: r.Timestamp.Time,
		Listeners: int(r.Listeners.Int64),
	}, nil
}

func (c *Client) prepareListAdminRoomListenerUsageStmt() error {
	stmt, err := c.DB.Prepare(`
		WITH windows_q (period, starts_at, granularity, step) AS (
			VALUES
				('hour', DATE_TRUNC('HOUR', NOW(), 'UTC'), 'minute', INTERVAL '1 MINUTE'),
				('day', DATE_TRUNC('DAY', NOW(), 'UTC'), 'hour', INTERVAL '1 HOUR'),
				('week', DATE_TRUNC('WEEK', NOW(), 'UTC'), 'day', INTERVAL '1 DAY'),
				('month', DATE_TRUNC('MONTH', NOW(), 'UTC'), 'day', INTERVAL '1 DAY')
		), bounds_q AS (
			SELECT MAX(created_at) AS ends_at FROM listener_usage
		), buckets_q AS (
			SELECT a.period, a.step, c.bucket
			FROM windows_q a
			CROSS JOIN bounds_q b
			CROSS JOIN LATERAL GENERATE_SERIES(
				a.starts_at, DATE_TRUNC(a.granularity, b.ends_at, 'UTC'), a.step, 'UTC'
			) c(bucket)
		), peaks_q AS (
			SELECT a.period, a.bucket, b.created_at
			FROM buckets_q a
			JOIN LATERAL (
				SELECT b.created_at FROM listener_usage b
				WHERE b.created_at >= a.bucket
				AND b.created_at < ((a.bucket AT TIME ZONE 'UTC') + a.step) AT TIME ZONE 'UTC'
				ORDER BY b.listener_count DESC, b.created_at DESC
				LIMIT 1
			) b ON TRUE
		)
		SELECT a.period, a.bucket, b.room_id, b.listener_count, c.room_type, c.name
		FROM peaks_q a
		JOIN room_listener_usage b ON b.created_at = a.created_at
		LEFT JOIN rooms c ON c.id = b.room_id
		ORDER BY 1, 2, 3
	`)
	if err != nil {
		return fmt.Errorf("error preparing ListAdminRoomListenerUsageStatement: %w", err)
	}

	c.ListAdminRoomListenerUsageStatement = stmt

	return nil
}

func (c *Client) ListAdminRoomListenerUsage(ctx context.Context) ([]vibe.RoomListenerUsagePoint, error) {
	span, ctx := tracing.StartSpanFromContext(ctx, "ListAdminRoomListenerUsage")
	defer span.End()

	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	rows, err := c.ListAdminRoomListenerUsageStatement.QueryContext(cctx)
	if err != nil {
		return nil, fmt.Errorf("error querying room listener usage: %w", err)
	}

	defer rows.Close()

	points := make([]vibe.RoomListenerUsagePoint, 0)
	for rows.Next() {
		var row roomListenerUsageRow
		err = row.scanRows(rows)
		if err != nil {
			return nil, fmt.Errorf("error scanning room listener usage: %w", err)
		}

		point, err := row.toRoomListenerUsagePoint()
		if err != nil {
			return nil, fmt.Errorf("error mapping room listener usage: %w", err)
		}

		points = append(points, *point)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("error iterating room listener usage: %w", err)
	}

	return points, nil
}

type roomListenerUsageRow struct {
	RoomName  sql.NullString
	RoomType  sql.NullString
	Window    sql.NullString
	Timestamp sql.NullTime
	RoomID    sql.NullString
	Listeners sql.NullInt64
}

func (r *roomListenerUsageRow) scanRows(rows *sql.Rows) error {
	err := rows.Scan(&r.Window, &r.Timestamp, &r.RoomID, &r.Listeners, &r.RoomType, &r.RoomName)
	if err != nil {
		return fmt.Errorf("error scanning room listener usage row: %w", err)
	}

	return nil
}

func (r *roomListenerUsageRow) toRoomListenerUsagePoint() (*vibe.RoomListenerUsagePoint, error) {
	return &vibe.RoomListenerUsagePoint{
		RoomName: r.RoomName.String,
		RoomType: vibe.RoomType(r.RoomType.String),
		RoomID:   r.RoomID.String,
		ListenerUsagePoint: vibe.ListenerUsagePoint{
			Window:    r.Window.String,
			Timestamp: r.Timestamp.Time,
			Listeners: int(r.Listeners.Int64),
		},
	}, nil
}

func (c *Client) prepareListAdminListenersStmt() error {
	stmt, err := c.DB.Prepare(`
		WITH active_q AS (
			SELECT a.id, a.room_id, a.is_cast_receiver, a.cast_owner_id, b.name AS room_name
			FROM room_users a
			JOIN rooms b ON b.id = a.room_id
			WHERE (a.is_active_listener OR a.is_cast_receiver)
				AND a.last_seen_at >= (NOW() AT TIME ZONE 'UTC') - INTERVAL '15 seconds'
		), page_q AS (
			SELECT a.*
			FROM active_q a
			ORDER BY a.room_name, a.room_id, a.id
			LIMIT $1 OFFSET $2
		), entries_q AS (
			SELECT a.id, COALESCE(NULLIF(b.name, ''), 'Listener') AS name,
				CASE WHEN a.is_cast_receiver THEN 'cast' ELSE 'unknown' END AS client,
				a.room_name AS "roomName", a.room_id AS "roomId"
			FROM page_q a
			LEFT JOIN sessions b ON b.id = CASE WHEN a.is_cast_receiver THEN a.cast_owner_id ELSE a.id END
		)
		SELECT (SELECT COUNT(*) FROM active_q),
			to_json(ARRAY(SELECT a FROM entries_q a ORDER BY a."roomName", a."roomId", a.id))
	`)
	if err != nil {
		return fmt.Errorf("error preparing ListAdminListeners: %w", err)
	}
	c.ListAdminListenersStatement = stmt
	return nil
}

func (c *Client) ListAdminListeners(ctx context.Context, from, to int) (*vibe.AdminListenerPage, error) {
	span, ctx := tracing.StartSpanFromContext(ctx, "ListAdminListeners")
	defer span.End()
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	result := vibe.AdminListenerPage{From: from, To: from}
	row := c.ListAdminListenersStatement.QueryRowContext(cctx, to-from+1, from)
	var entries []byte
	err := row.Scan(&result.Total, &entries)
	if err != nil {
		return nil, fmt.Errorf("error querying ListAdminListeners: %w", err)
	}
	var records []adminListenerRow
	err = json.Unmarshal(entries, &records)
	if err != nil {
		return nil, fmt.Errorf("error decoding ListAdminListeners: %w", err)
	}
	result.Entries = make([]vibe.AdminListener, len(records))
	for i, record := range records {
		result.Entries[i] = record.AdminListener
		result.Entries[i].UserID = record.ID
	}
	result.Count = len(result.Entries)
	if result.Count > 0 {
		result.To = from + result.Count - 1
	}
	return &result, nil
}

type adminListenerRow struct {
	vibe.AdminListener
	ID string `json:"id"`
}
