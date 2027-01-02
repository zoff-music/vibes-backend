package database

import (
	"context"
	"database/sql"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/zoff-music/vibes-backend/vibe"
)

func TestMeasurements(t *testing.T) {
	url := os.Getenv("VIBES_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("VIBES_TEST_DATABASE_URL with the measurements migration is required")
	}
	type testCase struct {
		name    string
		variant string
	}
	tests := []testCase{{"control retries", "control"}, {"shortcut retries", "shortcut"}}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db, err := sql.Open("pgx", url)
			if err != nil {
				t.Fatal(err)
			}
			closeFixtureDatabase(t, db)
			db.SetMaxOpenConns(1)
			ctx := t.Context()
			executeFixtures(t, db, "CREATE TEMP TABLE measurements (LIKE public.measurements INCLUDING ALL)")
			c := Client{DB: db}
			for _, prepare := range []func() error{c.prepareRecordMeasurementStmt, c.prepareListMeasurementsStmt, c.prepareDeleteExpiredMeasurementsStmt} {
				err = prepare()
				if err != nil {
					t.Fatal(err)
				}
			}
			first := vibe.Measurement{VisitID: uuid.New(), ViewID: uuid.New(), Entry: "listening", Page: "listening", Device: "narrow", Source: "google", Present: 3, Seen: 1, Clicked: 1, Clicks: 2, Depth: 50, ActiveMS: 4200}
			setup := first
			setup.Page = "create"
			setup.ViewID = uuid.New()
			setup.Variant = tt.variant
			setup.Present = 32
			setup.Seen = 32
			setup.Clicked = 0
			setup.Clicks = 0
			completed := setup
			completed.Submitted = true
			completed.Created = true
			completed.Depth = 100
			completed.ActiveMS = 10000
			again := completed
			again.ViewID = uuid.New()
			for _, m := range []vibe.Measurement{first, completed, setup, completed, again} {
				err = c.RecordMeasurement(ctx, m)
				if err != nil {
					t.Fatal(err)
				}
			}
			filter := vibe.MeasurementSearch{Days: 1, Entry: "listening", Source: "google", Device: "narrow"}
			groups, err := c.ListMeasurements(ctx, filter)
			if err != nil {
				t.Fatal(err)
			}
			found := 0
			for _, g := range groups {
				if g.Kind == "total" || g.Kind == "entry" || g.Kind == "variant" {
					found++
					if g.Visits != 1 || g.Created != 1 || g.Submitted != 1 || g.Setup != 1 || g.End != 2 || g.Kind == "variant" && g.Label != tt.variant {
						t.Fatalf("invalid funnel %+v", g)
					}
				}
				if g.Kind == "placement" && g.Label == "listening" && g.Slot == 1 && g.Impressions == 0 && g.Views == 1 {
					found++
				}
				if g.Kind == "day" && g.Visits == 1 && g.Created == 1 {
					found++
				}
				if g.Kind == "variant" && (g.Impressions != 2 || g.Clicked != 0) {
					t.Fatalf("invalid variant engagement %+v", g)
				}
				if g.Kind == "total" && (g.Views != 3 || g.ActiveMS != 24200 || g.Clicks != 2) {
					t.Fatalf("invalid totals %+v", g)
				}
				if g.Kind == "placement" && g.Label == "listening" && g.Impressions == 1 && g.Clicked == 1 && g.Slot == 0 {
					found++
				}
			}
			if found != 6 {
				t.Fatalf("missing groups %+v", groups)
			}
			// Mark two setup views from one first visit, followed by a repeat.
			// Keep the original all-visit report and the funnel unchanged.
			initial := setup
			initial.VisitID = uuid.New()
			initial.ViewID = uuid.New()
			initial.Variant = "start-v1-" + tt.variant
			second := initial
			second.ViewID = uuid.New()
			second.Submitted = true
			second.Created = true
			repeat := setup
			repeat.VisitID = uuid.New()
			repeat.ViewID = uuid.New()
			for _, m := range []vibe.Measurement{initial, second, second, repeat} {
				err = c.RecordMeasurement(ctx, m)
				if err != nil {
					t.Fatal(err)
				}
			}
			groups, err = c.ListMeasurements(ctx, filter)
			if err != nil {
				t.Fatal(err)
			}
			found = 0
			for _, g := range groups {
				switch g.Kind {
				case "variant":
					switch g.Label {
					case initial.Variant:
						if g.Visits != 1 || g.Created != 1 || g.Views != 2 {
							t.Fatalf("unexpected first visit %+v", g)
						}
					case tt.variant:
						if g.Visits != 3 || g.Created != 2 || g.Views != 5 {
							t.Fatalf("unexpected all visits %+v", g)
						}
					default:
						t.Fatalf("unexpected variant %+v", g)
					}
					found++
				case "total":
					if g.Visits != 3 || g.Views != 6 || g.Created != 2 {
						t.Fatalf("unexpected funnel %+v", g)
					}
					found++
				}
			}
			if found != 3 {
				t.Fatalf("incomplete report %+v", groups)
			}
			filter.Device = "wide"
			groups, err = c.ListMeasurements(ctx, filter)
			if err != nil || len(groups) != 1 || groups[0].Visits != 0 {
				t.Fatalf("device filter: %+v, %v", groups, err)
			}
			executeFixtures(t, db, `
                INSERT INTO measurements (
                    view_id, visit_id, received_at, entry, page, source, device, variant,
                    active_ms, depth, present, seen, clicked, clicks, submitted, created
                )
                SELECT gen_random_uuid(), gen_random_uuid(), now()-interval '61 days',
                    'home', 'home', 'google', 'wide', '', 0, 0, 0, 0, 0, 0, false, false
                FROM generate_series(1,5001) a
            `)
			counts := prepareFixture(t, db, `
				SELECT COUNT(*) FILTER (WHERE a.received_at < NOW() - INTERVAL '60 days'), COUNT(*)
				FROM measurements a
			`)
			cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			for _, wantExpired := range []int{1, 0, 0} {
				err = c.DeleteExpiredMeasurements(ctx)
				if err != nil {
					t.Fatal(err)
				}
				var expired, total int
				err = counts.QueryRowContext(cctx).Scan(&expired, &total)
				if err != nil || expired != wantExpired || total != wantExpired+6 {
					t.Fatalf("retention: expired=%d total=%d err=%v", expired, total, err)
				}
			}
		})
	}
}
