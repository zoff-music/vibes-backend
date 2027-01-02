package database

import (
	"database/sql"
	"os"
	"slices"
	"testing"
	"time"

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
	closeFixtureDatabase(t, db)
	db.SetMaxOpenConns(1)
	ctx := t.Context()
	executeFixtures(t, db,
		`CREATE TEMP TABLE playlist_items (
				id TEXT PRIMARY KEY, room_id TEXT, source_type TEXT, source_id TEXT, provider_url TEXT,
				playback_restriction TEXT, title TEXT, publisher TEXT, thumbnail_url TEXT,
				duration INT, added_by TEXT, added_by_nickname TEXT, added_at TIMESTAMP
			)`,
		"CREATE TEMP TABLE sessions (id TEXT PRIMARY KEY, name TEXT)",
		"CREATE TEMP TABLE playback_state (room_id TEXT PRIMARY KEY, current_playlist_item_id TEXT)",
		"CREATE TEMP TABLE playlist_item_votes (room_id TEXT, playlist_item_id TEXT NOT NULL, user_id TEXT, created_at TIMESTAMP)",
		`INSERT INTO playlist_items (id, room_id, source_type, added_at, duration) VALUES
			('a', 'room', 'youtube', '2026-01-01', 180),
			('b', 'room', 'soundcloud', '2026-01-01', 180),
			('c', 'room', 'youtube', '2026-01-01', 180),
			('d', 'room', 'youtube', '2026-01-02', 180)`,
		`INSERT INTO playlist_item_votes VALUES
			('room', 'a', 'u1', '2026-01-01'), ('room', 'd', 'u1', '2026-01-02'),
			('room', 'd', 'u2', '2026-01-03'), ('other', 'b', 'u1', '2026-01-01')`,
		"INSERT INTO playback_state VALUES ('room', 'd')",
		`CREATE TEMP TABLE room_playlist_item_counts AS
			SELECT room_id, source_type, COUNT(*) AS item_count FROM playlist_items GROUP BY room_id, source_type`,
	)
	c := Client{DB: db, enabledProviders: []string{"youtube", "soundcloud"}}
	err = c.prepareGetPlaylistItemsStmt()
	if err != nil {
		t.Fatal(err)
	}
	err = c.prepareGetItemsV3Stmt()
	if err != nil {
		t.Fatal(err)
	}

	err = c.prepareGetPlaylistItemPositionStmt()
	if err != nil {
		t.Fatal(err)
	}

	type testCase struct {
		name   string
		search vibe.ItemSearchV3
		ids    []string
		total  int
	}
	tests := []testCase{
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
					if position.QueueSize != result.Total {
						t.Fatalf("queue size = %d, want %d", position.QueueSize, result.Total)
					}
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

func TestPublicRoomRowToPublicRoomV3(t *testing.T) {
	addedAt := time.Date(2026, 12, 10, 1, 0, 0, 0, time.UTC)

	type testCase struct {
		name      string
		row       publicRoomRow
		isPlaying bool
		itemID    string
		itemTitle string
	}
	tests := []testCase{
		{
			name: "maps room with current playing item",
			row: publicRoomRow{
				ID:                      sql.NullString{String: "electro", Valid: true},
				Name:                    sql.NullString{String: "Electro", Valid: true},
				RoomType:                sql.NullString{String: string(vibe.RoomTypeMusic), Valid: true},
				ListenerCount:           sql.NullInt64{Int64: 4, Valid: true},
				PlaylistItemCount:       sql.NullInt64{Int64: 28, Valid: true},
				IsPlaying:               sql.NullBool{Bool: true, Valid: true},
				CurrentItemID:           sql.NullString{String: "item-1", Valid: true},
				CurrentItemSourceType:   sql.NullString{String: vibe.SourceTypeYouTube, Valid: true},
				CurrentItemSourceID:     sql.NullString{String: "dQw4w9WgXcQ", Valid: true},
				CurrentItemTitle:        sql.NullString{String: "Midnight City", Valid: true},
				CurrentItemPublisher:    sql.NullString{String: "M83", Valid: true},
				CurrentItemThumbnailURL: sql.NullString{String: "https://img.youtube.com/vi/dQw4w9WgXcQ/hqdefault.jpg", Valid: true},
				CurrentItemDuration:     sql.NullInt64{Int64: 243, Valid: true},
				CurrentItemAddedAt:      sql.NullTime{Time: addedAt, Valid: true},
			},
			isPlaying: true,
			itemID:    "item-1",
			itemTitle: "Midnight City",
		},
		{
			name: "omits current item when playback state is empty",
			row: publicRoomRow{
				ID:                sql.NullString{String: "chill", Valid: true},
				Name:              sql.NullString{String: "Chill", Valid: true},
				RoomType:          sql.NullString{String: string(vibe.RoomTypeWatch), Valid: true},
				ListenerCount:     sql.NullInt64{Int64: 0, Valid: true},
				PlaylistItemCount: sql.NullInt64{Int64: 12, Valid: true},
			},
			isPlaying: false,
			itemID:    "",
			itemTitle: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			room, err := tt.row.toPublicRoomV3()
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if room.IsPlaying != tt.isPlaying {
				t.Fatalf("got isPlaying %v, want %v", room.IsPlaying, tt.isPlaying)
			}
			if tt.itemID == "" {
				if room.CurrentPlaylistItem != nil {
					t.Fatalf("expected nil currentPlaylistItem, got %+v", room.CurrentPlaylistItem)
				}
				return
			}
			if room.CurrentPlaylistItem == nil {
				t.Fatalf("expected currentPlaylistItem %q, got nil", tt.itemID)
			}
			if room.CurrentPlaylistItem.ID != tt.itemID || room.CurrentPlaylistItem.Title != tt.itemTitle {
				t.Fatalf("got item %+v, want id=%q title=%q", room.CurrentPlaylistItem, tt.itemID, tt.itemTitle)
			}
		})
	}
}

func TestSearchPublicRoomsV3AndGetRoomsV3WithEnumRoomType(t *testing.T) {
	url := os.Getenv("VIBES_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("VIBES_TEST_DATABASE_URL is required for Postgres integration tests")
	}

	db, err := sql.Open("pgx", url)
	if err != nil {
		t.Fatal(err)
	}
	closeFixtureDatabase(t, db)
	db.SetMaxOpenConns(1)
	ctx := t.Context()
	executeFixtures(t, db,
		"CREATE TYPE pg_temp.room_type AS ENUM ('MUSIC', 'WATCH')",
		`CREATE TEMP TABLE rooms (
				id TEXT PRIMARY KEY,
				name TEXT NOT NULL,
				room_type pg_temp.room_type NOT NULL,
				flagged BOOLEAN NOT NULL DEFAULT FALSE,
				admin_password_hash TEXT
			)`,
		`CREATE TEMP TABLE room_settings (
				room_id TEXT PRIMARY KEY,
				is_public BOOLEAN NOT NULL DEFAULT TRUE
			)`,
		`CREATE TEMP TABLE room_users (
				room_id TEXT NOT NULL,
				is_active_listener BOOLEAN NOT NULL DEFAULT TRUE,
				is_cast_receiver BOOLEAN NOT NULL DEFAULT FALSE,
				last_seen_at TIMESTAMP NOT NULL DEFAULT NOW()
			)`,
		`CREATE TEMP TABLE playlist_items (
				id TEXT PRIMARY KEY,
				room_id TEXT NOT NULL,
				source_type TEXT NOT NULL,
				source_id TEXT NOT NULL,
				provider_url TEXT NOT NULL DEFAULT '',
				playback_restriction TEXT NOT NULL DEFAULT '',
				title TEXT NOT NULL,
				publisher TEXT NOT NULL,
				thumbnail_url TEXT NOT NULL,
				duration INT NOT NULL,
				added_at TIMESTAMP NOT NULL DEFAULT NOW()
			)`,
		`CREATE TEMP TABLE playback_state (
				room_id TEXT PRIMARY KEY,
				current_playlist_item_id TEXT,
				is_playing BOOLEAN NOT NULL DEFAULT FALSE
			)`,
		`CREATE TEMP TABLE room_playlist_item_counts (
				room_id TEXT NOT NULL,
				source_type TEXT NOT NULL,
				item_count INT NOT NULL
			)`,
		`INSERT INTO rooms VALUES
			('electro', 'electro', 'MUSIC', FALSE, 'hash'),
			('cinema', 'cinema', 'WATCH', FALSE, 'hash')`,
		"INSERT INTO room_settings VALUES ('electro', TRUE), ('cinema', TRUE)",
		`INSERT INTO playlist_items (id, room_id, source_type, source_id, title, publisher, thumbnail_url, duration) VALUES
			('item-1', 'electro', 'youtube', 'abc123', 'Mirage', 'Schrotthagen', 'https://img.youtube.com/vi/abc123/hqdefault.jpg', 155),
			('item-2', 'cinema', 'youtube', 'def456', 'Blade Runner', 'Studio', 'https://img.youtube.com/vi/def456/hqdefault.jpg', 240)`,
		"INSERT INTO playback_state VALUES ('electro', 'item-1', TRUE), ('cinema', 'item-2', FALSE)",
		"INSERT INTO room_playlist_item_counts VALUES ('electro', 'youtube', 5), ('cinema', 'youtube', 3)",
	)

	c := Client{DB: db, enabledProviders: []string{"youtube", "soundcloud"}}
	err = c.prepareSearchPublicRoomsV3Stmt()
	if err != nil {
		t.Fatal(err)
	}
	err = c.prepareGetRoomsV3Stmt()
	if err != nil {
		t.Fatal(err)
	}

	type searchTest struct {
		name      string
		roomType  vibe.RoomType
		ids, want []string
		playing   bool
		title     string
	}
	tests := []searchTest{
		{name: "public rooms", want: []string{"electro", "cinema"}, playing: true, title: "Mirage"},
		{name: "public watch rooms", roomType: vibe.RoomTypeWatch, want: []string{"cinema"}},
		{name: "room IDs", ids: []string{"electro"}, want: []string{"electro"}, playing: true, title: "Mirage"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var result *vibe.PublicRoomResultV3
			var err error
			if tt.ids == nil {
				result, err = c.SearchPublicRoomsV3(ctx, vibe.PublicRoomSearch{To: 10, RoomType: tt.roomType})
			} else {
				result, err = c.GetRoomsV3(ctx, vibe.RoomsSearchV3{IDs: tt.ids, To: 10})
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(result.Rooms) != len(tt.want) {
				t.Fatalf("got %d rooms, want %d", len(result.Rooms), len(tt.want))
			}
			for i, id := range tt.want {
				if result.Rooms[i].ID != id {
					t.Fatalf("room %d = %s, want %s", i, result.Rooms[i].ID, id)
				}
			}
			first := result.Rooms[0]
			if first.IsPlaying != tt.playing || tt.title != "" && (first.CurrentPlaylistItem == nil || first.CurrentPlaylistItem.Title != tt.title) {
				t.Fatalf("unexpected playback in %s: %+v", first.ID, first)
			}
		})
	}
}
