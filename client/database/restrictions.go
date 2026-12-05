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
			WHERE c.is_admin AND c.admin_password_hash = b.admin_password_hash
			AND b.admin_password_hash <> '' AND $2 <> $3
			AND (
				EXISTS (SELECT 1 FROM sessions d WHERE d.id = $3)
				OR EXISTS (SELECT 1 FROM room_users d WHERE d.id = $3 AND d.room_id = b.id)
				OR EXISTS (SELECT 1 FROM room_restrictions d WHERE d.user_id = $3 AND d.room_id = b.id)
			)
			AND ($4 <> 'unban' OR EXISTS (
				SELECT 1 FROM room_restrictions d WHERE d.room_id = b.id AND d.user_id = $3 AND d.action = 'ban'
			))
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
	defer rows.Close()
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
		SELECT a.id, a.room_id, a.actor_id, a.user_id, a.action,
			FLOOR(EXTRACT(EPOCH FROM a.created_at) * 1000)::BIGINT,
			COALESCE(b.name, a.room_id), COALESCE(c.name, a.actor_id), COALESCE(d.name, a.user_id)
		FROM room_moderation_log a
		LEFT JOIN rooms b ON b.id = a.room_id
		LEFT JOIN sessions c ON c.id = a.actor_id
		LEFT JOIN sessions d ON d.id = a.user_id
		ORDER BY a.id DESC LIMIT 200
	`)
	if err != nil {
		return fmt.Errorf("error preparing ListModeration: %w", err)
	}
	c.ListModerationStatement = stmt
	return nil
}

func (c *Client) ListModeration(ctx context.Context) ([]vibe.ModerationEntry, error) {
	span, ctx := tracing.StartSpanFromContext(ctx, "ListModeration")
	defer span.End()
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	rows, err := c.ListModerationStatement.QueryContext(cctx)
	if err != nil {
		return nil, fmt.Errorf("error querying ListModeration: %w", err)
	}
	defer rows.Close()
	items := make([]vibe.ModerationEntry, 0)
	for rows.Next() {
		var item vibe.ModerationEntry
		err = rows.Scan(&item.ID, &item.RoomID, &item.ActorID, &item.UserID, &item.Action, &item.CreatedAt, &item.RoomName, &item.ActorName, &item.Name)
		if err != nil {
			return nil, fmt.Errorf("error scanning ListModeration: %w", err)
		}
		items = append(items, item)
	}
	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("error reading ListModeration: %w", err)
	}
	return items, nil
}
