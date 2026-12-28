package database

import (
	"context"
	"database/sql"
	"os"
	"testing"
	"time"

	"github.com/zoff-music/vibes-backend/internalerror"
	"github.com/zoff-music/vibes-backend/vibe"
)

// Run against a database with the current migrator schema. All fixtures are connection-local.
func TestRoomParticipation(t *testing.T) {
	url := os.Getenv("VIBES_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("VIBES_TEST_DATABASE_URL is required for Postgres integration tests")
	}
	type participationTest struct {
		name, action             string
		setup                    []string
		admin, blocked, unbanned bool
		target                   string
	}
	tests := []participationTest{
		{name: "timeout", action: "timeout", admin: true, blocked: true},
		{name: "ban", action: "ban", admin: true, blocked: true},
		{name: "listener cannot moderate", action: "ban", admin: false},
		{name: "stale password", action: "timeout", admin: true, setup: []string{"UPDATE room_users SET admin_password_hash='old' WHERE id='actor'"}},
		{name: "different room admin", action: "ban", admin: true, setup: []string{"UPDATE room_users SET room_id='other' WHERE id='actor'"}},
		{name: "session outside room", action: "timeout", admin: true, setup: []string{"UPDATE room_users SET room_id='other' WHERE id='listener'"}},
		{name: "protected admin", action: "ban", admin: true, setup: []string{"UPDATE room_users SET is_admin=true, admin_password_hash='hash' WHERE id='listener'"}},
		{name: "moderator", action: "timeout", admin: true, setup: []string{"INSERT INTO admin_users VALUES ('mod',1)", "UPDATE sessions SET moderator_id='mod', moderator_version=1, moderator_session_id='active', moderator_expires_at=NOW() + INTERVAL '1 hour'"}},
		{name: "restricted admin", action: "ban", admin: true, setup: []string{"INSERT INTO room_restrictions(room_id,user_id,action,redacted_at) VALUES ('room','actor','ban',now())"}},
		{name: "self", action: "ban", admin: true, target: "actor"},
		{name: "cast receiver", action: "timeout", admin: true, setup: []string{"UPDATE room_users SET is_cast_receiver=true WHERE id='listener'"}},
		{name: "unban after leaving", action: "unban", admin: true, unbanned: true, setup: []string{"DELETE FROM room_users WHERE id='listener'", "INSERT INTO room_restrictions(room_id,user_id,action,redacted_at) VALUES ('room','listener','ban',now())"}},
		{name: "no ban to lift", action: "unban", admin: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := t.Context()
			db, err := sql.Open("pgx", url)
			if err != nil {
				t.Fatal(err)
			}
			closeFixtureDatabase(t, db)
			db.SetMaxOpenConns(1)
			executeFixtures(t, db,
				"CREATE TEMP TABLE rooms (id text,host_id text,admin_password_hash text,name text)",
				"CREATE TEMP TABLE room_users (id text,room_id text,is_admin bool,admin_password_hash text,is_cast_receiver bool DEFAULT false)",
				"CREATE TEMP TABLE sessions (id text,name text,moderator_id text,moderator_version bigint,moderator_session_id text,moderator_expires_at timestamp)",
				"CREATE TEMP TABLE admin_users (id text,session_version bigint)",
				"INSERT INTO room_users VALUES ('listener','room',false,NULL)",
				"CREATE TEMP TABLE room_restrictions (LIKE public.room_restrictions INCLUDING ALL)",
				"CREATE TEMP TABLE room_moderation_log (LIKE public.room_moderation_log INCLUDING ALL)",
				"CREATE TEMP TABLE chat_usage (LIKE public.chat_usage INCLUDING ALL)",
				"CREATE TEMP TABLE playlist_items (id text,room_id text)",
				"CREATE TEMP TABLE playlist_item_votes (LIKE public.playlist_item_votes INCLUDING ALL)",
				"CREATE TEMP TABLE skip_votes (LIKE public.skip_votes INCLUDING ALL)",
				"INSERT INTO rooms VALUES ('room','listener','hash')",
				"INSERT INTO sessions VALUES ('listener','Listener')",
				"INSERT INTO playlist_items VALUES ('item','room')",
			)
			cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			actor := prepareFixture(t, db, "INSERT INTO room_users VALUES ('actor','room',$1,'hash')")
			_, err = actor.ExecContext(cctx, tt.admin)
			if err != nil {
				t.Fatal(err)
			}
			executeFixtures(t, db, tt.setup...)
			client := Client{DB: db}
			for _, prepare := range []func() error{client.prepareModerateRoomStmt, client.prepareCreateMessageUsageStmt, client.prepareVotePlaylistItemStmt, client.prepareAddSkipVoteStmt} {
				err = prepare()
				if err != nil {
					t.Fatal(err)
				}
			}
			target := tt.target
			if target == "" {
				target = "listener"
			}
			changed, err := client.ModerateRoom(ctx, "room", "actor", vibe.ModerationRequest{UserID: target, Action: tt.action})
			if err != nil || changed != (tt.blocked || tt.unbanned) {
				t.Fatalf("moderation changed=%t err=%v", changed, err)
			}
			accepted, err := client.CreateMessageUsage(ctx, "room", "listener")
			if err != nil || (accepted == 0) != tt.blocked {
				t.Fatalf("message admission=%d err=%v", accepted, err)
			}
			for _, vote := range []func(context.Context, string, string, string) error{client.VotePlaylistItem, client.AddSkipVote} {
				err = vote(ctx, "room", "item", "listener")
				if tt.blocked && !internalerror.IsRoomRestricted(err) || !tt.blocked && err != nil {
					t.Fatalf("vote: %v", err)
				}
			}
			expectedActions := 0
			if changed {
				expectedActions = 1
			}
			var actions int
			logCount := prepareFixture(t, db, "SELECT COUNT(*) FROM room_moderation_log")
			err = logCount.QueryRowContext(cctx).Scan(&actions)
			if err != nil || actions != expectedActions {
				t.Fatalf("audit entries=%d err=%v", actions, err)
			}
		})
	}
}

func TestModerationLog(t *testing.T) {
	url := os.Getenv("VIBES_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("VIBES_TEST_DATABASE_URL is required for Postgres integration tests")
	}
	ctx := t.Context()
	db, err := sql.Open("pgx", url)
	if err != nil {
		t.Fatal(err)
	}
	closeFixtureDatabase(t, db)
	db.SetMaxOpenConns(1)
	executeFixtures(t, db,
		"CREATE TEMP TABLE rooms (id text, name text)",
		"CREATE TEMP TABLE sessions (id text, name text)",
		"CREATE TEMP TABLE room_moderation_log (LIKE public.room_moderation_log INCLUDING ALL)",
		"INSERT INTO sessions VALUES ('actor','Room owner'), ('named','Blue whale')",
		"INSERT INTO rooms VALUES ('room','Music')",
		`INSERT INTO room_moderation_log (room_id,actor_id,user_id,action)
			SELECT 'room','actor',CASE WHEN a.id = 201 THEN 'unknown' ELSE 'named' END,'ban'
			FROM generate_series(1,201) a(id) ORDER BY a.id`,
	)
	client := Client{DB: db}
	err = client.prepareListModerationStmt()
	if err != nil {
		t.Fatal(err)
	}
	type pageTest struct {
		name        string
		from, count int
	}
	tests := []pageTest{
		{name: "newest", count: 15},
		{name: "next", from: 15, count: 15},
		{name: "beyond old cap", from: 195, count: 6},
		{name: "past end", from: 210},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := client.ListModeration(ctx, tt.from, tt.from+14)
			if err != nil {
				t.Fatal(err)
			}
			if result.Total != 201 || result.From != tt.from || result.To != tt.from+max(0, tt.count-1) || result.Count != tt.count || len(result.Entries) != tt.count || result.Entries == nil {
				t.Fatalf("unexpected page: %+v", result)
			}
			for i, entry := range result.Entries {
				wantName := "Blue whale"
				if tt.from+i == 0 {
					wantName = "Listener"
				}
				if entry.ID != int64(201-tt.from-i) || entry.Name != wantName || entry.ActorName != "Room owner" || entry.RoomName != "Music" || entry.CreatedAt == 0 {
					t.Fatalf("unexpected entry: %+v", entry)
				}
			}
		})
	}
}
