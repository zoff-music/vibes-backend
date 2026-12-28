package database

import (
	"context"
	"database/sql"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/zoff-music/vibes-backend/vibe"
)

func TestRoomDetails(t *testing.T) {
	url := os.Getenv("VIBES_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("VIBES_TEST_DATABASE_URL is required for Postgres integration tests")
	}
	ctx := t.Context()
	db, err := sql.Open("pgx", url)
	if err != nil {
		t.Fatal(err)
	}
	c := Client{
		DB:                                     db,
		enabledProviders:                       []string{"youtube", "soundcloud"},
		roomGenerationMaxDailyCount:            10,
		roomGenerationMaxExistingPlaylistItems: 50,
	}
	t.Cleanup(func() {
		err := c.Close()
		if err != nil {
			t.Error(err)
		}
	})
	db.SetMaxOpenConns(1)
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, err = db.ExecContext(cctx, `
		CREATE TEMP TABLE rooms (LIKE public.rooms INCLUDING DEFAULTS);
		CREATE TEMP TABLE room_settings (LIKE public.room_settings INCLUDING DEFAULTS);
		CREATE TEMP TABLE room_users (LIKE public.room_users INCLUDING DEFAULTS);
		CREATE TEMP TABLE playlist_items (LIKE public.playlist_items INCLUDING DEFAULTS);
		CREATE TEMP TABLE room_generations (LIKE public.room_generations INCLUDING DEFAULTS);
		INSERT INTO rooms (id, name, admin_password_hash) VALUES
			('a', 'Alpha', 'hash'),
			('b', 'Beta', NULL),
			('c', 'Gamma', NULL);
		INSERT INTO room_settings (room_id) VALUES
			('a'),
			('b'),
			('c');
		INSERT INTO room_users (id, room_id, is_active_listener, is_cast_receiver, is_admin, admin_password_hash, last_seen_at) VALUES
			('member', 'a', true, false, true, 'hash', NOW() AT TIME ZONE 'UTC'),
			('other', 'a', true, false, false, NULL, NOW() AT TIME ZONE 'UTC'),
			('old', 'a', true, false, false, NULL, (NOW() AT TIME ZONE 'UTC') - INTERVAL '1 minute'),
			('receiver', 'a', false, true, false, NULL, NOW() AT TIME ZONE 'UTC'),
			('receiver', 'b', false, true, false, NULL, NOW() AT TIME ZONE 'UTC'),
			('receiver2', 'b', false, true, false, NULL, NOW() AT TIME ZONE 'UTC');
		INSERT INTO playlist_items (room_id, source_type, source_id, title, thumbnail_url, duration, added_by) VALUES
			('a', 'youtube', 'one', 'One', 'image', 120, 'member'),
			('a', 'youtube', 'two', 'Two', 'image', 120, 'member'),
			('a', 'soundcloud', 'three', 'Three', 'image', 120, 'member'),
			('b', 'disabled', 'four', 'Four', 'image', 120, 'other');
	`)
	if err != nil {
		t.Fatal(err)
	}
	err = c.prepareGetRoomV2Stmt()
	if err != nil {
		t.Fatal(err)
	}
	err = c.prepareGetRoomByNameV2Stmt()
	if err != nil {
		t.Fatal(err)
	}
	type roomTest struct {
		name, key string
		lookup    func(context.Context, string, string) (*vibe.RoomV2, error)
		id        string
		listeners int
		admin     bool
		sources   []string
	}
	tests := []roomTest{
		{name: "by ID", key: "a", lookup: c.GetRoomV2, id: "a", listeners: 2, admin: true, sources: []string{"soundcloud", "youtube"}},
		{name: "by name", key: "Alpha", lookup: c.GetRoomByNameV2, id: "a", listeners: 2, admin: true, sources: []string{"soundcloud", "youtube"}},
		{name: "cast only", key: "Beta", lookup: c.GetRoomByNameV2, id: "b", listeners: 1},
		{name: "empty room", key: "c", lookup: c.GetRoomV2, id: "c"},
		{name: "missing by ID", key: "missing", lookup: c.GetRoomV2},
		{name: "missing by name", key: "missing", lookup: c.GetRoomByNameV2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			room, err := tt.lookup(t.Context(), tt.key, "member")
			if err != nil {
				t.Fatal(err)
			}
			if tt.id == "" {
				if !room.IsEmpty() || room.UserID != "" {
					t.Fatalf("missing room was populated: %+v", room)
				}
				return
			}
			if room.ID != tt.id || room.UserCount != tt.listeners || room.UserID != "member" || room.IsAdmin != tt.admin {
				t.Fatalf("unexpected room identity or presence: %+v", room)
			}
			if room.ActiveSources == nil || !slices.Equal(room.ActiveSources, tt.sources) {
				t.Fatalf("active sources = %v, want %v", room.ActiveSources, tt.sources)
			}
			if room.RoomGenerationMaxDailyCount != 10 || room.RoomGenerationMaxExistingPlaylistItems != 50 {
				t.Fatalf("unexpected room: %+v", room)
			}
		})
	}
}
