package database

import (
	"context"
	"database/sql"
	"os"
	"testing"

	"github.com/zoff-music/vibes-backend/internalerror"
	"github.com/zoff-music/vibes-backend/vibe"
)

// Run against a database with the current migrator schema. All fixtures are connection-local.
func TestRoomParticipation(t *testing.T) {
	url := os.Getenv("VIBES_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("VIBES_TEST_DATABASE_URL is required for Postgres integration tests")
	}
	tests := []struct {
		name, action   string
		admin, blocked bool
	}{
		{name: "timeout", action: "timeout", admin: true, blocked: true},
		{name: "ban", action: "ban", admin: true, blocked: true},
		{name: "listener cannot moderate", action: "ban", admin: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			db, err := sql.Open("pgx", url)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { db.Close() })
			db.SetMaxOpenConns(1)
			_, err = db.ExecContext(ctx, `
 CREATE TEMP TABLE rooms (id text,host_id text,admin_password_hash text);
 CREATE TEMP TABLE room_users (id text,room_id text,is_admin bool,admin_password_hash text);
 CREATE TEMP TABLE sessions (id text,name text);
 CREATE TEMP TABLE room_restrictions (LIKE public.room_restrictions INCLUDING ALL);
 CREATE TEMP TABLE room_moderation_log (LIKE public.room_moderation_log INCLUDING ALL);
 CREATE TEMP TABLE chat_usage (LIKE public.chat_usage INCLUDING ALL);
 CREATE TEMP TABLE playlist_items (id text,room_id text);
 CREATE TEMP TABLE playlist_item_votes (LIKE public.playlist_item_votes INCLUDING ALL);
 CREATE TEMP TABLE skip_votes (LIKE public.skip_votes INCLUDING ALL);
 INSERT INTO rooms VALUES ('room','listener','hash');
 INSERT INTO sessions VALUES ('listener','Listener');
 INSERT INTO playlist_items VALUES ('item','room');
 `)
			if err != nil {
				t.Fatal(err)
			}
			_, err = db.ExecContext(ctx, "INSERT INTO room_users VALUES ('actor','room',$1,'hash')", tt.admin)
			if err != nil {
				t.Fatal(err)
			}
			client := Client{DB: db}
			for _, prepare := range []func() error{client.prepareModerateRoomStmt, client.prepareCreateMessageUsageStmt, client.prepareVotePlaylistItemStmt, client.prepareAddSkipVoteStmt} {
				err = prepare()
				if err != nil {
					t.Fatal(err)
				}
			}
			changed, err := client.ModerateRoom(ctx, "room", "actor", vibe.ModerationRequest{UserID: "listener", Action: tt.action})
			if err != nil || changed != tt.blocked {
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
			var actions int
			err = db.QueryRowContext(ctx, "SELECT COUNT(*) FROM room_moderation_log").Scan(&actions)
			if err != nil || (actions == 1) != tt.blocked {
				t.Fatalf("audit entries=%d err=%v", actions, err)
			}
		})
	}
}
