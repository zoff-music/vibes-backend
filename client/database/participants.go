package database

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/zoff-music/vibes-backend/monitoring/tracing"
	"github.com/zoff-music/vibes-backend/vibe"
)

func (c *Client) prepareUpdateParticipantStmt() error {
	stmt, err := c.DB.Prepare(`
		INSERT INTO room_users (
			room_id,
			id,
			last_seen_at,
			is_active_listener,
			is_cast_receiver,
			cast_owner_id,
			listener_client,
			listener_device
		)
		SELECT a.id, $2, (NOW() AT TIME ZONE 'UTC'), $3, $4, $5, $6, $7
		FROM rooms a
		WHERE a.id = $1
		FOR KEY SHARE OF a
		ON CONFLICT(id, room_id) DO UPDATE SET
		last_seen_at = (NOW() AT TIME ZONE 'UTC'),
		is_active_listener = $3,
		is_cast_receiver = $4,
		cast_owner_id = $5,
		listener_client = $6,
		listener_device = $7
	`)
	if err != nil {
		return fmt.Errorf("error preparing UpdateParticipantStatement: %w", err)
	}
	c.UpdateParticipantStatement = stmt
	return nil
}

// UpdateParticipant updates the last seen time for a participant
func (c *Client) UpdateParticipant(
	ctx context.Context,
	roomID string,
	userID string,
	isActiveListener bool,
	isCastReceiver bool,
	castOwnerID string,
	connection vibe.ListenerConnection,
) error {
	span, ctx := tracing.StartSpanFromContext(ctx, "UpdateParticipant")
	defer span.End()

	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	_, err := c.UpdateParticipantStatement.ExecContext(
		cctx,
		roomID,
		userID,
		isActiveListener,
		isCastReceiver,
		castOwnerID,
		connection.Client,
		connection.Device,
	)
	if err != nil {
		return fmt.Errorf("error updating participant: %w", err)
	}

	return nil
}

func (c *Client) prepareGetRoomPresenceStmt() error {
	stmt, err := c.DB.Prepare(`
		SELECT a.id, COALESCE(NULLIF(b.name, ''), 'Listener'),
			COALESCE(a.is_admin AND a.admin_password_hash = c.admin_password_hash
				AND c.admin_password_hash != '', FALSE),
			d.id IS NOT NULL,
			COALESCE(c.mode = 'host' AND c.host_id = a.id, FALSE),
			COALESCE(a.is_cast_receiver, FALSE)
		FROM room_users a
		LEFT JOIN sessions b ON b.id = a.id
		JOIN rooms c ON c.id = a.room_id
		LEFT JOIN admin_users d ON d.id = b.moderator_id
			AND d.session_version = b.moderator_version
			AND b.moderator_expires_at > (NOW() AT TIME ZONE 'UTC')
			AND b.moderator_session_id IS NOT NULL AND b.moderator_session_id != ''
		WHERE a.room_id = $1 AND a.last_seen_at > $2
			AND (a.is_active_listener OR a.is_cast_receiver)
		ORDER BY a.id
	`)
	if err != nil {
		return fmt.Errorf("error preparing GetRoomPresenceStatement: %w", err)
	}
	c.GetRoomPresenceStatement = stmt
	return nil
}

// GetRoomPresence reads the roster and counts from the same shared presence snapshot.
func (c *Client) GetRoomPresence(ctx context.Context, roomID string, activeWithin time.Duration) (*vibe.RoomPresence, error) {
	span, ctx := tracing.StartSpanFromContext(ctx, "GetRoomPresence")
	defer span.End()

	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	rows, err := c.GetRoomPresenceStatement.QueryContext(cctx, roomID, time.Now().UTC().Add(-activeWithin))
	if err != nil {
		return nil, fmt.Errorf("error querying room presence: %w", err)
	}
	defer closeRows(rows)

	presence := vibe.RoomPresence{Members: make([]vibe.RoomMember, 0)}
	for rows.Next() {
		var row roomMemberRow
		err = row.scanRows(rows)
		if err != nil {
			return nil, fmt.Errorf("error scanning room presence: %w", err)
		}
		if row.IsCastReceiver {
			presence.ActiveCastReceivers++
			continue
		}
		member, err := row.toRoomMember()
		if err != nil {
			return nil, fmt.Errorf("error mapping room member: %w", err)
		}
		presence.Members = append(presence.Members, *member)
		presence.ActiveListeners++
	}
	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("error iterating room presence: %w", err)
	}
	presence.Restrictions, err = c.ListRoomRestrictions(ctx, roomID)
	if err != nil {
		return nil, fmt.Errorf("error listing restrictions for presence: %w", err)
	}
	return &presence, nil
}

type roomMemberRow struct {
	UserID         string
	Name           string
	IsAdmin        bool
	IsModerator    bool
	IsHost         bool
	IsCastReceiver bool
}

func (r *roomMemberRow) scanRows(rows *sql.Rows) error {
	err := rows.Scan(&r.UserID, &r.Name, &r.IsAdmin, &r.IsModerator, &r.IsHost, &r.IsCastReceiver)
	if err != nil {
		return fmt.Errorf("error scanning room member row: %w", err)
	}
	return nil
}

func (r *roomMemberRow) toRoomMember() (*vibe.RoomMember, error) {
	return &vibe.RoomMember{
		UserID:      r.UserID,
		Name:        r.Name,
		IsAdmin:     r.IsAdmin,
		IsModerator: r.IsModerator,
		IsHost:      r.IsHost,
	}, nil
}

func (c *Client) prepareHasActiveParticipantStmt() error {
	stmt, err := c.DB.Prepare(`
		SELECT EXISTS (
			SELECT 1
			FROM room_users a
			WHERE a.room_id = $1 AND a.id = $2
				AND a.is_active_listener = TRUE
				AND a.is_cast_receiver = FALSE
				AND a.last_seen_at > (NOW() AT TIME ZONE 'UTC') - INTERVAL '30 SECONDS'
		)
	`)
	if err != nil {
		return fmt.Errorf("error preparing HasActiveParticipantStatement: %w", err)
	}

	c.HasActiveParticipantStatement = stmt

	return nil
}

func (c *Client) HasActiveParticipant(ctx context.Context, roomID, userID string) (bool, error) {
	span, ctx := tracing.StartSpanFromContext(ctx, "HasActiveParticipant")
	defer span.End()

	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	var active bool
	err := c.HasActiveParticipantStatement.QueryRowContext(cctx, roomID, userID).Scan(&active)
	if err != nil {
		return false, fmt.Errorf("error checking presence in HasActiveParticipant: %w", err)
	}

	return active, nil
}

// WaitForActiveParticipant lets room SSE registration catch up with an immediate
// search or reconnect. Searches never register or refresh participant presence.
func (c *Client) WaitForActiveParticipant(ctx context.Context, roomID, userID string) (bool, error) {
	span, ctx := tracing.StartSpanFromContext(ctx, "WaitForActiveParticipant")
	defer span.End()

	waitCtx, cancel := context.WithTimeout(ctx, participantSearchWait+time.Second)
	defer cancel()

	deadline := time.NewTimer(participantSearchWait)
	defer deadline.Stop()

	ticker := time.NewTicker(participantSearchInterval)
	defer ticker.Stop()

	for {
		active, err := c.HasActiveParticipant(waitCtx, roomID, userID)
		if err != nil {
			return false, fmt.Errorf("error checking presence in WaitForActiveParticipant: %w", err)
		}
		if active {
			return true, nil
		}

		select {
		case <-waitCtx.Done():
			return false, fmt.Errorf("error waiting for presence in WaitForActiveParticipant: %w", waitCtx.Err())
		case <-deadline.C:
			return false, nil
		case <-ticker.C:
		}
	}
}

func (c *Client) prepareGetActiveParticipantsStmt() error {
	stmt, err := c.DB.Prepare(`
		SELECT room_id, id, last_seen_at, is_active_listener, is_cast_receiver, cast_owner_id
		FROM room_users
		WHERE room_id = $1 AND last_seen_at > $2
		ORDER BY last_seen_at DESC
	`)
	if err != nil {
		return fmt.Errorf("error preparing GetActiveParticipantsStatement: %w", err)
	}
	c.GetActiveParticipantsStatement = stmt
	return nil
}

// GetActiveParticipants returns a list of participants active in the room within the duration
func (c *Client) GetActiveParticipants(ctx context.Context, roomID string, activeWithin time.Duration) ([]vibe.Participant, error) {
	span, ctx := tracing.StartSpanFromContext(ctx, "GetActiveParticipants")
	defer span.End()

	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	cutoff := time.Now().UTC().Add(-activeWithin)

	rows, err := c.GetActiveParticipantsStatement.QueryContext(cctx, roomID, cutoff)
	if err != nil {
		return nil, fmt.Errorf("error querying active participants: %w", err)
	}
	defer closeRows(rows)

	var participants []vibe.Participant
	for rows.Next() {
		var row participantRow
		err := row.scanRows(rows)
		if err != nil {
			return nil, fmt.Errorf("error scanning participant: %w", err)
		}
		participant, err := row.toParticipant()
		if err != nil {
			return nil, fmt.Errorf("error mapping participant: %w", err)
		}

		participants = append(participants, *participant)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("error iterating active participants: %w", err)
	}

	return participants, nil
}

type participantRow struct {
	RoomID     string
	UserID     string
	LastSeenAt time.Time
	IsActive   sql.NullBool
	IsCast     sql.NullBool
	CastOwner  sql.NullString
}

func (p *participantRow) scanRows(rows *sql.Rows) error {
	err := rows.Scan(
		&p.RoomID,
		&p.UserID,
		&p.LastSeenAt,
		&p.IsActive,
		&p.IsCast,
		&p.CastOwner,
	)
	if err != nil {
		return fmt.Errorf("error scanning participant row: %w", err)
	}

	return nil
}

func (p *participantRow) toParticipant() (*vibe.Participant, error) {
	return &vibe.Participant{
		RoomID:           p.RoomID,
		UserID:           p.UserID,
		LastSeenAt:       p.LastSeenAt,
		IsActiveListener: p.IsActive.Bool,
		IsCastReceiver:   p.IsCast.Bool,
		CastOwnerID:      p.CastOwner.String,
	}, nil
}

func (c *Client) prepareGetActiveListenerCountsStmt() error {
	stmt, err := c.DB.Prepare(`
		SELECT
			COALESCE(SUM(CASE WHEN is_active_listener AND NOT is_cast_receiver THEN 1 ELSE 0 END), 0) as active_listeners,
			COALESCE(SUM(CASE WHEN is_cast_receiver THEN 1 ELSE 0 END), 0) as active_cast
		FROM room_users
		WHERE room_id = $1 AND last_seen_at > $2
	`)
	if err != nil {
		return fmt.Errorf("error preparing GetActiveListenerCountsStatement: %w", err)
	}
	c.GetActiveListenerCountsStatement = stmt
	return nil
}

// GetActiveListenerCounts returns listener counts within the duration.
func (c *Client) GetActiveListenerCounts(ctx context.Context, roomID string, activeWithin time.Duration) (*vibe.ListenerCounts, error) {
	span, ctx := tracing.StartSpanFromContext(ctx, "GetActiveListenerCounts")
	defer span.End()

	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	cutoff := time.Now().UTC().Add(-activeWithin)

	row := c.GetActiveListenerCountsStatement.QueryRowContext(cctx, roomID, cutoff)

	var listenerCountsRow listenerCountsRow
	err := listenerCountsRow.scan(row)
	if err != nil {
		return nil, fmt.Errorf("error scanning listener counts: %w", err)
	}

	listenerCounts, err := listenerCountsRow.toListenerCounts()
	if err != nil {
		return nil, fmt.Errorf("error converting listener counts: %w", err)
	}

	return listenerCounts, nil
}

type listenerCountsRow struct {
	ActiveListeners     sql.NullInt64
	ActiveCastReceivers sql.NullInt64
}

func (l *listenerCountsRow) scan(row *sql.Row) error {
	err := row.Scan(
		&l.ActiveListeners,
		&l.ActiveCastReceivers,
	)
	if err != nil {
		return fmt.Errorf("error scanning listener counts row: %w", err)
	}

	return nil
}

func (l *listenerCountsRow) toListenerCounts() (*vibe.ListenerCounts, error) {
	return &vibe.ListenerCounts{
		ActiveListeners:     int(l.ActiveListeners.Int64),
		ActiveCastReceivers: int(l.ActiveCastReceivers.Int64),
	}, nil
}

func (c *Client) prepareSetRoomHostStmt() error {
	stmt, err := c.DB.Prepare(`
		UPDATE rooms
		SET host_id = $1
		WHERE id = $2 AND room_can_participate($2, $1)
	`)
	if err != nil {
		return fmt.Errorf("error preparing SetRoomHostStatement: %w", err)
	}
	c.SetRoomHostStatement = stmt
	return nil
}

// SetRoomHost updates the host for a room
func (c *Client) SetRoomHost(ctx context.Context, roomID, userID string) error {
	span, ctx := tracing.StartSpanFromContext(ctx, "SetRoomHost")
	defer span.End()

	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	hostID := sql.NullString{
		String: userID,
		Valid:  userID != "",
	}

	_, err := c.SetRoomHostStatement.ExecContext(cctx, hostID, roomID)
	if err != nil {
		return fmt.Errorf("error setting room host: %w", err)
	}

	return nil
}

func (c *Client) prepareRemoveParticipantStmt() error {
	stmt, err := c.DB.Prepare(`
		DELETE FROM room_users WHERE room_id = $1 AND id = $2
	`)
	if err != nil {
		return fmt.Errorf("error preparing RemoveParticipantStatement: %w", err)
	}
	c.RemoveParticipantStatement = stmt
	return nil
}

// RemoveParticipant removes a participant from a room
func (c *Client) RemoveParticipant(ctx context.Context, roomID, userID string) error {
	span, ctx := tracing.StartSpanFromContext(ctx, "RemoveParticipant")
	defer span.End()

	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	_, err := c.RemoveParticipantStatement.ExecContext(cctx, roomID, userID)
	if err != nil {
		return fmt.Errorf("error removing participant: %w", err)
	}

	return nil
}

func (c *Client) prepareCleanInactiveParticipantsStmt() error {
	stmt, err := c.DB.Prepare(`
		WITH inactive_admins_q AS (
			UPDATE room_users
			SET is_active_listener = FALSE
			WHERE last_seen_at < $1
			AND is_admin
			AND is_active_listener
			RETURNING 1
		),
		deleted_participants_q AS (
			DELETE FROM room_users
			WHERE last_seen_at < $1
			AND NOT is_admin
			RETURNING 1
		)
		SELECT
			(SELECT COUNT(*) FROM inactive_admins_q) +
			(SELECT COUNT(*) FROM deleted_participants_q)
	`)
	if err != nil {
		return fmt.Errorf("error preparing CleanInactiveParticipantsStatement: %w", err)
	}
	c.CleanInactiveParticipantsStatement = stmt
	return nil
}

// CleanInactiveParticipants removes inactive non-admin participants and marks
// inactive administrators as no longer listening.
func (c *Client) CleanInactiveParticipants(ctx context.Context, olderThan time.Duration) (int, error) {
	span, ctx := tracing.StartSpanFromContext(ctx, "CleanInactiveParticipants")
	defer span.End()

	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	cutoff := time.Now().UTC().Add(-olderThan)

	row := c.CleanInactiveParticipantsStatement.QueryRowContext(cctx, cutoff)

	var rowData inactiveParticipantCleanupRow
	err := rowData.scan(row)
	if err != nil {
		return 0, fmt.Errorf("error scanning cleaned inactive participants: %w", err)
	}

	return rowData.Count, nil
}

type inactiveParticipantCleanupRow struct {
	Count int
}

func (r *inactiveParticipantCleanupRow) scan(row *sql.Row) error {
	err := row.Scan(&r.Count)
	if err != nil {
		return fmt.Errorf("error scanning inactive participant cleanup row: %w", err)
	}

	return nil
}

const participantSearchWait = 6 * time.Second

const participantSearchInterval = 250 * time.Millisecond
