package database

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/zoff-music/vibes-backend/monitoring/tracing"
	"github.com/zoff-music/vibes-backend/vibe"
)

func (c *Client) prepareModerateRoomStmt() error {
	stmt, err := c.DB.Prepare(`
		WITH room_q AS (
			SELECT id, admin_password_hash FROM rooms WHERE id = $1 FOR UPDATE
		), changed_q AS (
			INSERT INTO room_restrictions AS a (room_id, user_id, action, expires_at, redacted_at, banned_at)
			SELECT b.id, $3, $4,
				CASE WHEN $4 = 'timeout' THEN NOW() + INTERVAL '5 minutes' END,
				NOW(), CASE WHEN $4 = 'ban' THEN NOW() END
			FROM room_q b
			JOIN room_users c ON c.room_id = b.id AND c.id = $2
			LEFT JOIN room_users d ON d.room_id = b.id AND d.id = $3
			LEFT JOIN room_restrictions e ON e.room_id = b.id AND e.user_id = $3
			LEFT JOIN sessions f ON f.id = $3
			LEFT JOIN admin_users g ON g.id = f.moderator_id AND g.session_version = f.moderator_version
				AND f.moderator_expires_at > (NOW() AT TIME ZONE 'UTC')
				AND f.moderator_session_id <> ''
			WHERE c.is_admin AND c.admin_password_hash = b.admin_password_hash
			AND b.admin_password_hash <> '' AND $2 <> $3
			AND room_can_participate(b.id, c.id)
			AND (
				($4 = 'unban' AND e.action = 'ban')
				OR ($4 IN ('ban', 'timeout')
					AND (d.id IS NOT NULL OR e.user_id IS NOT NULL)
					AND d.is_cast_receiver IS NOT TRUE
					AND (d.is_admin AND d.admin_password_hash = b.admin_password_hash) IS NOT TRUE
					AND g.id IS NULL)
			)
			ON CONFLICT (room_id, user_id) DO UPDATE SET
				action = EXCLUDED.action,
				expires_at = EXCLUDED.expires_at,
				redacted_at = EXCLUDED.redacted_at,
				banned_at = CASE WHEN EXCLUDED.action = 'unban' THEN NOW() ELSE COALESCE(EXCLUDED.banned_at, a.banned_at) END
			WHERE (a.action = 'ban' AND EXCLUDED.action = 'unban')
			OR (a.action <> 'ban' AND EXCLUDED.action <> 'unban'
				AND (EXCLUDED.action = 'ban' OR a.expires_at IS NULL OR a.expires_at <= NOW()))
			RETURNING room_id, user_id, action
		), released_host_q AS (
			UPDATE rooms a SET host_id = ''
			FROM changed_q b
			WHERE a.id = b.room_id AND a.host_id = b.user_id AND b.action <> 'unban'
		)
		INSERT INTO room_moderation_log (room_id, actor_id, user_id, action)
		SELECT room_id, $2, user_id, action FROM changed_q
	`)
	if err != nil {
		return fmt.Errorf("error preparing ModerateRoom: %w", err)
	}
	c.ModerateRoomStatement = stmt
	return nil
}

func (c *Client) ModerateRoom(ctx context.Context, roomID, actorID string, req vibe.ModerationRequest) (bool, error) {
	span, ctx := tracing.StartSpanFromContext(ctx, "ModerateRoom")
	defer span.End()
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	result, err := c.ModerateRoomStatement.ExecContext(cctx, roomID, actorID, req.UserID, req.Action)
	if err != nil {
		return false, fmt.Errorf("error moderating room: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("error counting moderation actions: %w", err)
	}
	return count == 1, nil
}

func (c *Client) prepareGetRestrictionStmt() error {
	stmt, err := c.DB.Prepare(`
		SELECT a.user_id, COALESCE(NULLIF(b.name, ''), 'Listener'), a.action,
			COALESCE(FLOOR(EXTRACT(EPOCH FROM a.expires_at) * 1000)::BIGINT, 0),
			FLOOR(EXTRACT(EPOCH FROM a.redacted_at) * 1000)::BIGINT,
			COALESCE(FLOOR(EXTRACT(EPOCH FROM a.banned_at) * 1000)::BIGINT, 0)
		FROM room_restrictions a
		LEFT JOIN sessions b ON b.id = a.user_id
		WHERE a.room_id = $1 AND a.user_id = $2
	`)
	if err != nil {
		return fmt.Errorf("error preparing GetRestriction: %w", err)
	}
	c.GetRestrictionStatement = stmt
	return nil
}

func (c *Client) GetRestriction(ctx context.Context, roomID, userID string) (*vibe.Restriction, error) {
	span, ctx := tracing.StartSpanFromContext(ctx, "GetRestriction")
	defer span.End()
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var item vibe.Restriction
	err := c.GetRestrictionStatement.QueryRowContext(cctx, roomID, userID).Scan(&item.UserID, &item.Name, &item.Action, &item.ExpiresAt, &item.RedactedAt, &item.BannedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return &vibe.Restriction{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("error fetching restriction: %w", err)
	}
	return &item, nil
}

func (c *Client) prepareListRoomRestrictionsStmt() error {
	stmt, err := c.DB.Prepare(`
		SELECT a.user_id, COALESCE(NULLIF(b.name, ''), 'Listener'), a.action,
			COALESCE(FLOOR(EXTRACT(EPOCH FROM a.expires_at) * 1000)::BIGINT, 0),
			FLOOR(EXTRACT(EPOCH FROM a.redacted_at) * 1000)::BIGINT,
			COALESCE(FLOOR(EXTRACT(EPOCH FROM a.banned_at) * 1000)::BIGINT, 0)
		FROM room_restrictions a
		LEFT JOIN sessions b ON b.id = a.user_id
		WHERE a.room_id = $1
		ORDER BY a.user_id
	`)
	if err != nil {
		return fmt.Errorf("error preparing ListRoomRestrictions: %w", err)
	}
	c.ListRoomRestrictionsStatement = stmt
	return nil
}

func (c *Client) ListRoomRestrictions(ctx context.Context, roomID string) ([]vibe.Restriction, error) {
	span, ctx := tracing.StartSpanFromContext(ctx, "ListRoomRestrictions")
	defer span.End()
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	rows, err := c.ListRoomRestrictionsStatement.QueryContext(cctx, roomID)
	if err != nil {
		return nil, fmt.Errorf("error querying ListRoomRestrictions: %w", err)
	}
	defer closeRows(rows)
	items := make([]vibe.Restriction, 0)
	for rows.Next() {
		var item vibe.Restriction
		err = rows.Scan(&item.UserID, &item.Name, &item.Action, &item.ExpiresAt, &item.RedactedAt, &item.BannedAt)
		if err != nil {
			return nil, fmt.Errorf("error scanning ListRoomRestrictions: %w", err)
		}
		items = append(items, item)
	}
	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("error reading ListRoomRestrictions: %w", err)
	}
	return items, nil
}

func (c *Client) prepareListModerationStmt() error {
	stmt, err := c.DB.Prepare(`
		WITH numbered_q AS (
			SELECT a.*, ROW_NUMBER() OVER (ORDER BY a.id DESC) AS row_number
			FROM room_moderation_log a
		), page_q AS (
			SELECT a.id, a.room_id AS "roomId", a.actor_id AS "actorId", a.user_id AS "userId", a.action,
				FLOOR(EXTRACT(EPOCH FROM a.created_at) * 1000)::BIGINT AS "createdAt",
				COALESCE(b.name, a.room_id) AS "roomName",
				COALESCE(NULLIF(c.name, ''), 'Room admin') AS "actorName",
				COALESCE(NULLIF(d.name, ''), 'Listener') AS name
			FROM numbered_q a
			LEFT JOIN rooms b ON b.id = a.room_id
			LEFT JOIN sessions c ON c.id = a.actor_id
			LEFT JOIN sessions d ON d.id = a.user_id
			WHERE a.row_number BETWEEN $1 AND $2
		)
		SELECT (SELECT COUNT(*) FROM room_moderation_log),
			to_json(ARRAY(SELECT a FROM page_q a ORDER BY a.id DESC))
	`)
	if err != nil {
		return fmt.Errorf("error preparing ListModeration: %w", err)
	}
	c.ListModerationStatement = stmt
	return nil
}

func (c *Client) ListModeration(ctx context.Context, from, to int) (*vibe.ModerationLog, error) {
	span, ctx := tracing.StartSpanFromContext(ctx, "ListModeration")
	defer span.End()
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	result := vibe.ModerationLog{From: from, To: from}
	row := c.ListModerationStatement.QueryRowContext(cctx, from+1, to+1)
	var entries []byte
	err := row.Scan(&result.Total, &entries)
	if err != nil {
		return nil, fmt.Errorf("error querying ListModeration: %w", err)
	}
	err = json.Unmarshal(entries, &result.Entries)
	if err != nil {
		return nil, fmt.Errorf("error decoding ListModeration: %w", err)
	}
	result.Count = len(result.Entries)
	if result.Count > 0 {
		result.To = from + result.Count - 1
	}
	return &result, nil
}
