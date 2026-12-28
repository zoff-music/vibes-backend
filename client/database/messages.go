package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/zoff-music/vibes-backend/monitoring/tracing"
	"github.com/zoff-music/vibes-backend/vibe"
)

func (c *Client) prepareCreateMessageUsageStmt() error {
	stmt, err := c.DB.Prepare(`
		INSERT INTO chat_usage (room_id, created_at, message_count)
		SELECT $1, DATE_TRUNC('HOUR', statement_timestamp(), 'UTC'), 1
		WHERE room_can_participate($1, $2)
		ON CONFLICT (room_id, created_at)
		DO UPDATE SET message_count = chat_usage.message_count + 1
		RETURNING FLOOR(EXTRACT(EPOCH FROM statement_timestamp()) * 1000)::BIGINT
	`)
	if err != nil {
		return fmt.Errorf("error preparing CreateMessageUsageStatement: %w", err)
	}

	c.CreateMessageUsageStatement = stmt

	return nil
}

func (c *Client) CreateMessageUsage(ctx context.Context, roomID, userID string) (int64, error) {
	span, ctx := tracing.StartSpanFromContext(ctx, "CreateMessageUsage")
	defer span.End()

	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	var acceptedAt int64
	err := c.CreateMessageUsageStatement.QueryRowContext(cctx, roomID, userID).Scan(&acceptedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("error recording message usage in CreateMessageUsage: %w", err)
	}

	return acceptedAt, nil
}

func (c *Client) prepareListAdminMessageUsageStmt() error {
	stmt, err := c.DB.Prepare(`
		WITH windows_q (period, starts_at) AS (
			VALUES
				('hour', DATE_TRUNC('HOUR', NOW(), 'UTC') - INTERVAL '23 HOURS'),
				('day', DATE_TRUNC('DAY', NOW(), 'UTC') - INTERVAL '29 DAYS'),
				('month', DATE_TRUNC('MONTH', NOW(), 'UTC') - INTERVAL '11 MONTHS')
		)
		SELECT a.period, DATE_TRUNC(a.period, b.created_at, 'UTC'), SUM(b.message_count), b.room_id, c.room_type::TEXT, c.name
		FROM windows_q a
		JOIN chat_usage b ON b.created_at >= a.starts_at
		LEFT JOIN rooms c ON c.id = b.room_id
		WHERE ($1 = '' OR b.room_id = $1)
		GROUP BY a.period, DATE_TRUNC(a.period, b.created_at, 'UTC'), b.room_id, c.room_type, c.name
		UNION ALL
		SELECT a.period, DATE_TRUNC(a.period, b.created_at, 'UTC'), SUM(b.message_count), NULL::TEXT, NULL::TEXT, NULL::TEXT
		FROM windows_q a
		JOIN chat_usage b ON b.created_at >= a.starts_at
		WHERE ($1 = '' OR b.room_id = $1)
		GROUP BY a.period, DATE_TRUNC(a.period, b.created_at, 'UTC')
		UNION ALL
		SELECT 'total', NULL::TIMESTAMPTZ, COALESCE(SUM(message_count), 0), '', NULL::TEXT, NULL::TEXT
		FROM chat_usage WHERE ($1 = '' OR room_id = $1)
		ORDER BY 1, 2
	`)
	if err != nil {
		return fmt.Errorf("error preparing ListAdminMessageUsageStatement: %w", err)
	}

	c.ListAdminMessageUsageStatement = stmt

	return nil
}

func (c *Client) ListAdminMessageUsage(ctx context.Context, roomID string) (*vibe.AdminMessageUsage, error) {
	span, ctx := tracing.StartSpanFromContext(ctx, "ListAdminMessageUsage")
	defer span.End()

	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	rows, err := c.ListAdminMessageUsageStatement.QueryContext(cctx, roomID)
	if err != nil {
		return nil, fmt.Errorf("error querying usage in ListAdminMessageUsage: %w", err)
	}

	defer closeRows(rows)

	usage := &vibe.AdminMessageUsage{
		RoomPoints:  make([]vibe.MessageUsagePoint, 0),
		RoomID:      roomID,
		Points:      make([]vibe.MessageUsagePoint, 0),
		GeneratedAt: time.Now().UTC(),
	}

	for rows.Next() {
		var row messageUsageRow
		err = row.scanRows(rows)
		if err != nil {
			return nil, fmt.Errorf("error scanning usage in ListAdminMessageUsage: %w", err)
		}

		if row.Window.String == "total" {
			usage.Total = int(row.Messages.Int64)
			continue
		}

		if !row.Timestamp.Valid {
			continue
		}

		point, err := row.toMessageUsagePoint()
		if err != nil {
			return nil, fmt.Errorf("error converting message usage in ListAdminMessageUsage: %w", err)
		}

		if row.RoomID.Valid {
			usage.RoomPoints = append(usage.RoomPoints, *point)
			continue
		}

		usage.Points = append(usage.Points, *point)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("error iterating usage in ListAdminMessageUsage: %w", err)
	}

	return usage, nil
}

type messageUsageRow struct {
	RoomName  sql.NullString
	RoomType  sql.NullString
	RoomID    sql.NullString
	Window    sql.NullString
	Timestamp sql.NullTime
	Messages  sql.NullInt64
}

func (r *messageUsageRow) scanRows(rows *sql.Rows) error {
	err := rows.Scan(&r.Window, &r.Timestamp, &r.Messages, &r.RoomID, &r.RoomType, &r.RoomName)
	if err != nil {
		return fmt.Errorf("error scanning message usage row: %w", err)
	}

	return nil
}

func (r *messageUsageRow) toMessageUsagePoint() (*vibe.MessageUsagePoint, error) {
	return &vibe.MessageUsagePoint{
		RoomName:  r.RoomName.String,
		RoomType:  vibe.RoomType(r.RoomType.String),
		RoomID:    r.RoomID.String,
		Window:    r.Window.String,
		Timestamp: r.Timestamp.Time,
		Messages:  int(r.Messages.Int64),
	}, nil
}
