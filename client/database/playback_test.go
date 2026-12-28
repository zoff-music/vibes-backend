package database

import (
	"context"
	"database/sql"
	"os"
	"testing"
	"time"
)

func TestGetStoredPlaybackStateV2(t *testing.T) {
	url := os.Getenv("VIBES_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("VIBES_TEST_DATABASE_URL is required for Postgres integration tests")
	}
	db, err := sql.Open("pgx", url)
	if err != nil {
		t.Fatal(err)
	}
	c := Client{DB: db, enabledProviders: []string{"youtube", "soundcloud"}}
	t.Cleanup(func() {
		err := c.Close()
		if err != nil {
			t.Error(err)
		}
	})
	db.SetMaxOpenConns(1)
	ctx := t.Context()
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, err = db.ExecContext(cctx, `
		CREATE TEMP TABLE playback_state (LIKE public.playback_state INCLUDING DEFAULTS);
		CREATE TEMP TABLE playlist_items (LIKE public.playlist_items INCLUDING DEFAULTS);
		CREATE TEMP TABLE playlist_item_votes (LIKE public.playlist_item_votes INCLUDING DEFAULTS);
		CREATE TEMP TABLE sessions (LIKE public.sessions INCLUDING DEFAULTS);
		INSERT INTO sessions (id, name) VALUES ('member', 'Current name');
		INSERT INTO playlist_items (
			id, room_id, source_type, source_id, title, thumbnail_url, duration, added_by, added_by_nickname
		) VALUES
			('one', 'a', 'youtube', '1', 'One', 'image', 120, 'member', 'Old name'),
			('two', 'b', 'soundcloud', '2', 'Two', 'image', 1, 'guest', 'Guest'),
			('three', 'c', 'disabled', '3', 'Three', 'image', 100, 'guest', 'Guest'),
			('four', 'd', 'youtube', '4', 'Four', 'image', 0, 'guest', 'Guest');
		INSERT INTO playlist_item_votes (room_id, playlist_item_id, user_id) VALUES
			('a', 'one', 'member'), ('a', 'one', 'guest'), ('b', 'one', 'other');
		INSERT INTO playback_state (room_id, current_playlist_item_id, is_playing, position_ms, updated_at) VALUES
			('a', 'one', false, 4321, NOW() AT TIME ZONE 'UTC'),
			('b', 'two', true, 100, (NOW() AT TIME ZONE 'UTC') - INTERVAL '3 seconds'),
			('c', 'three', false, 0, NOW() AT TIME ZONE 'UTC'),
			('d', 'four', false, 0, NOW() AT TIME ZONE 'UTC'),
			('e', 'one', false, 0, NOW() AT TIME ZONE 'UTC'),
			('f', NULL, false, 0, NOW() AT TIME ZONE 'UTC');
	`)
	if err != nil {
		t.Fatal(err)
	}
	err = c.prepareGetStoredPlaybackStateV2Stmt()
	if err != nil {
		t.Fatal(err)
	}

	type playbackTest struct {
		name, room, item, addedBy string
		votes, position           int
		playing                   bool
	}
	tests := []playbackTest{
		{name: "paused with votes", room: "a", item: "one", addedBy: "Current name", votes: 2, position: 4321},
		{name: "elapsed position capped at duration", room: "b", item: "two", addedBy: "Guest", position: 1000, playing: true},
		{name: "disabled provider", room: "c"},
		{name: "live video", room: "d"},
		{name: "item belongs to another room", room: "e"},
		{name: "idle", room: "f"},
		{name: "unknown room", room: "missing"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			state, err := c.GetStoredPlaybackStateV2(t.Context(), tt.room)
			if err != nil {
				t.Fatal(err)
			}
			if tt.room == "missing" {
				if !state.IsEmpty() {
					t.Fatalf("missing playback was populated: %+v", state)
				}
				return
			}
			if state.RoomID != tt.room || state.IsPlaying != tt.playing || state.PositionMs != tt.position {
				t.Fatalf("unexpected playback state: %+v", state)
			}
			item := state.CurrentPlaylistItem
			if tt.item == "" {
				if item != nil {
					t.Fatalf("unexpected current item: %+v", item)
				}
				return
			}
			if item == nil || item.ID != tt.item || item.VoteCount != tt.votes || item.AddedBy != tt.addedBy {
				t.Fatalf("unexpected playlist item: %+v", item)
			}
		})
	}
}
