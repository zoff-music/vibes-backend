package database

import (
	"database/sql"
	"os"
	"reflect"
	"testing"

	"github.com/zoff-music/vibes-backend/vibe"
)

func TestSearchAdminChangelogReactions(t *testing.T) {
	url := os.Getenv("VIBES_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("VIBES_TEST_DATABASE_URL is required")
	}
	ctx := t.Context()
	db, err := sql.Open("pgx", url)
	if err != nil {
		t.Fatal(err)
	}
	closeFixtureDatabase(t, db)
	db.SetMaxOpenConns(1)
	executeFixtures(t, db, "CREATE TEMP TABLE changelog_reactions (LIKE public.changelog_reactions INCLUDING ALL)")
	executeFixtures(t, db, `INSERT INTO changelog_reactions (platform, version, user_id, emoji) VALUES
			('desktop','1.2.0',gen_random_uuid(),'👏'),
			('desktop','1.10.0',gen_random_uuid(),'👏'),
			('desktop','1.10.0',gen_random_uuid(),'👏'),
			('desktop','1.10.0',gen_random_uuid(),'👩🏽‍🚀'),
			('mobile','1.10.0',gen_random_uuid(),'💜')`)
	client := Client{DB: db}
	err = client.prepareSearchAdminChangelogReactionsStmt()
	if err != nil {
		t.Fatal(err)
	}
	desktop := vibe.AdminChangelogReactionSummary{Platform: "desktop", Version: "1.10.0", Total: 3, Counts: map[string]int64{"👏": 2, "👩🏽‍🚀": 1}}
	mobile := vibe.AdminChangelogReactionSummary{Platform: "mobile", Version: "1.10.0", Total: 1, Counts: map[string]int64{"💜": 1}}
	type testCase struct {
		name   string
		search vibe.AdminChangelogReactionSearch
		total  int
		to     int
		want   []vibe.AdminChangelogReactionSummary
	}
	tests := []testCase{
		{"numeric versions and complete counts on one-row page", vibe.AdminChangelogReactionSearch{}, 3, 0, []vibe.AdminChangelogReactionSummary{desktop}},
		{"same version across platforms", vibe.AdminChangelogReactionSearch{Query: "1.10", To: 9}, 2, 1, []vibe.AdminChangelogReactionSummary{desktop, mobile}},
		{"combined filters", vibe.AdminChangelogReactionSearch{Platform: "mobile", Query: ".10", To: 9}, 1, 0, []vibe.AdminChangelogReactionSummary{mobile}},
		{"last page", vibe.AdminChangelogReactionSearch{From: 2, To: 3}, 3, 2, []vibe.AdminChangelogReactionSummary{mobile}},
		{"past end retains total", vibe.AdminChangelogReactionSearch{From: 5, To: 6}, 3, 5, []vibe.AdminChangelogReactionSummary{}},
		{"literal search", vibe.AdminChangelogReactionSearch{Query: "%", To: 9}, 0, 0, []vibe.AdminChangelogReactionSummary{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := client.SearchAdminChangelogReactions(ctx, tt.search)
			if err != nil {
				t.Fatal(err)
			}
			if result.Total != tt.total || result.Count != len(tt.want) || result.From != tt.search.From || result.To != tt.to || !reflect.DeepEqual(result.Releases, tt.want) {
				t.Fatalf("unexpected release page: %+v", result)
			}
		})
	}
}
