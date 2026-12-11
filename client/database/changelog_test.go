package database

import (
	"context"
	"database/sql"
	"maps"
	"os"
	"testing"

	"github.com/zoff-music/vibes-backend/vibe"
)

func TestChangelogReactions(t *testing.T) {
	url := os.Getenv("VIBES_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("VIBES_TEST_DATABASE_URL is required")
	}
	const listener = "7fe8e671-aa9a-4384-bb61-c32c14886aff"
	const other = "1bf26439-8144-4d12-9ac7-06fa83ee1b8b"
	current := vibe.ChangelogRelease{Platform: "mobile", Version: "1.0.0"}
	tests := []struct {
		name     string
		release  vibe.ChangelogRelease
		userID   string
		selected string
		counts   map[string]int64
	}{
		{"repeated picks count once and edits replace the previous emoji", current, listener, "👩🏽‍🚀", map[string]int64{"👩🏽‍🚀": 1, "💜": 1}},
		{"another listener sees their own pick", current, other, "💜", map[string]int64{"👩🏽‍🚀": 1, "💜": 1}},
		{"the next version starts empty", vibe.ChangelogRelease{Platform: "mobile", Version: "1.0.1"}, listener, "", map[string]int64{}},
		{"desktop has separate releases", vibe.ChangelogRelease{Platform: "desktop", Version: "1.0.0"}, listener, "", map[string]int64{}},
	}
	ctx := context.Background()
	db, err := sql.Open("pgx", url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	db.SetMaxOpenConns(1)
	_, err = db.ExecContext(ctx, "CREATE TEMP TABLE changelog_reactions (LIKE public.changelog_reactions INCLUDING ALL)")
	if err != nil {
		t.Fatal(err)
	}
	client := Client{DB: db}
	err = client.prepareSetChangelogReactionStmt()
	if err != nil {
		t.Fatal(err)
	}
	err = client.prepareGetChangelogReactionsStmt()
	if err != nil {
		t.Fatal(err)
	}
	for _, emoji := range []string{"👏", "👏", "👩🏽‍🚀"} {
		err = client.SetChangelogReaction(ctx, current, listener, emoji)
		if err != nil {
			t.Fatal(err)
		}
	}
	err = client.SetChangelogReaction(ctx, current, other, "💜")
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := client.GetChangelogReactions(ctx, tt.release, tt.userID)
			if err != nil {
				t.Fatal(err)
			}
			if !maps.Equal(result.Counts, tt.counts) {
				t.Fatalf("counts = %v, want %v", result.Counts, tt.counts)
			}
			if tt.selected == "" && result.Selected != nil || tt.selected != "" && (result.Selected == nil || *result.Selected != tt.selected) {
				t.Fatalf("unexpected selection, wanted %q", tt.selected)
			}
		})
	}
}
