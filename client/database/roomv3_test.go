package database

import (
	"context"
	"database/sql"
	"os"
	"slices"
	"testing"

	"github.com/zoff-music/vibes-backend/vibe"
)

func TestGetItemsV3RankedPages(t *testing.T) {
	url := os.Getenv("VIBES_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("VIBES_TEST_DATABASE_URL is required for Postgres integration tests")
	}

	db, err := sql.Open("pgx", url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	db.SetMaxOpenConns(1)
	ctx := context.Background()
	_, err = db.ExecContext(ctx, `
		CREATE TEMP TABLE playlist_items (
			id TEXT PRIMARY KEY, room_id TEXT, source_type TEXT, source_id TEXT, provider_url TEXT,
			playback_restriction TEXT, title TEXT, publisher TEXT, thumbnail_url TEXT,
			duration INT, added_by TEXT, added_by_nickname TEXT, added_at TIMESTAMP
		);
		CREATE TEMP TABLE sessions (id TEXT PRIMARY KEY, name TEXT);
		CREATE TEMP TABLE playback_state (room_id TEXT PRIMARY KEY, current_playlist_item_id TEXT);
		CREATE TEMP TABLE playlist_item_votes (room_id TEXT, playlist_item_id TEXT NOT NULL, user_id TEXT, created_at TIMESTAMP);
		INSERT INTO playlist_items (id, room_id, source_type, added_at, duration) VALUES
			('a', 'room', 'youtube', '2026-01-01', 180),
			('b', 'room', 'soundcloud', '2026-01-01', 180),
			('c', 'room', 'youtube', '2026-01-01', 180),
			('d', 'room', 'youtube', '2026-01-02', 180);
		INSERT INTO playlist_item_votes VALUES
			('room', 'a', 'u1', '2026-01-01'), ('room', 'd', 'u1', '2026-01-02'),
			('room', 'd', 'u2', '2026-01-03'), ('other', 'b', 'u1', '2026-01-01');
		INSERT INTO playback_state VALUES ('room', 'd');
		CREATE TEMP TABLE room_playlist_item_counts AS
		SELECT room_id, source_type, COUNT(*) AS item_count FROM playlist_items GROUP BY room_id, source_type;
	`)
	if err != nil {
		t.Fatal(err)
	}
	c := Client{DB: db, enabledProviders: []string{"youtube", "soundcloud"}}
	err = c.prepareGetItemsV3Stmt()
	if err != nil {
		t.Fatal(err)
	}

	err = c.prepareGetPlaylistItemPositionStmt()
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name   string
		search vibe.ItemSearchV3
		ids    []string
		total  int
	}{
		{name: "newer voted item leads first page", search: vibe.ItemSearchV3{From: 1, To: 1}, ids: []string{"d"}, total: 4},
		{name: "page crosses voted and unvoted items", search: vibe.ItemSearchV3{From: 2, To: 3}, ids: []string{"a", "b"}, total: 4},
		{name: "current item excluded before ranking", search: vibe.ItemSearchV3{From: 1, To: 2, ExcludeCurrent: true}, ids: []string{"a", "b"}, total: 3},
		{name: "current item outside provider filter", search: vibe.ItemSearchV3{SourceType: "soundcloud", ExcludeCurrent: true}, ids: []string{"b"}, total: 1},
		{name: "past last page retains total", search: vibe.ItemSearchV3{From: 5, To: 6}, total: 4},
		{name: "unbounded", ids: []string{"d", "a", "b", "c"}, total: 4},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := c.GetItemsV3(ctx, "room", tt.search)
			if err != nil {
				t.Fatal(err)
			}
			var ids []string
			for _, item := range result.Data {
				ids = append(ids, item.ID)
				if tt.search.SourceType == "" && !tt.search.ExcludeCurrent {
					position, err := c.GetPlaylistItemPosition(ctx, "room", item.ID)
					if err != nil {
						t.Fatal(err)
					}
					want := result.From + len(ids) - 2
					if position.Position != want || position.PlaylistItem.VoteCount != item.VoteCount {
						t.Fatalf("got position %d and %d votes for %s, want %d and %d", position.Position, position.PlaylistItem.VoteCount, item.ID, want, item.VoteCount)
					}
				}
			}
			if !slices.Equal(ids, tt.ids) || result.Total != tt.total {
				t.Fatalf("got items %v and total %d, want %v and %d", ids, result.Total, tt.ids, tt.total)
			}
		})
	}
}
