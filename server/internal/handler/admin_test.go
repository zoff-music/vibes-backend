package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/zoff-music/vibes-backend/server/internal/helper"
	"github.com/zoff-music/vibes-backend/vibe"
)

type adminReactionsFixture struct {
	search *vibe.AdminChangelogReactionSearch
}

func (f *adminReactionsFixture) SearchAdminChangelogReactions(_ context.Context, search vibe.AdminChangelogReactionSearch) (*vibe.AdminChangelogReactionResult, error) {
	f.search = &search
	return &vibe.AdminChangelogReactionResult{Releases: []vibe.AdminChangelogReactionSummary{}}, nil
}

func TestAdminChangelogReactions(t *testing.T) {
	type testCase struct {
		name  string
		query string
		want  *vibe.AdminChangelogReactionSearch
	}
	tests := []testCase{
		{"default page", "", &vibe.AdminChangelogReactionSearch{To: 9}},
		{"filtered inclusive page", "platform=mobile&q=+1.2+&from=10&to=12", &vibe.AdminChangelogReactionSearch{Platform: "mobile", Query: "1.2", From: 10, To: 12}},
		{"unknown platform", "platform=web", nil},
		{"negative start", "from=-1", nil},
		{"invalid end", "to=x", nil},
		{"reversed range", "from=9&to=3", nil},
		{"page too large", "to=50", nil},
		{"start would overflow default end", "from=9223372036854775807", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fixture := adminReactionsFixture{}
			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodGet, "/api/v1/admin/changelogs/reactions?"+tt.query, nil)
			AdminChangelogReactions(&fixture).ServeHTTP(w, r)
			if tt.want == nil {
				if w.Code != http.StatusBadRequest || fixture.search != nil {
					t.Fatalf("expected rejected query, got status %d and search %+v", w.Code, fixture.search)
				}
				return
			}
			if w.Code != http.StatusOK || fixture.search == nil || *fixture.search != *tt.want {
				t.Fatalf("status %d, search %+v, want %+v", w.Code, fixture.search, tt.want)
			}
		})
	}
}

type measurementFixture struct {
	search *vibe.MeasurementSearch
}

func (f *measurementFixture) ListMeasurements(_ context.Context, search vibe.MeasurementSearch) ([]vibe.MeasurementGroup, error) {
	f.search = &search
	return []vibe.MeasurementGroup{}, nil
}

func TestAdminMeasurements(t *testing.T) {
	type testCase struct {
		name       string
		query      string
		authorized bool
		status     int
		want       *vibe.MeasurementSearch
	}
	tests := []testCase{
		{"requires verified admin", "", false, 401, nil},
		{"complete week", "", true, 200, &vibe.MeasurementSearch{Days: 7, Offset: 1}},
		{"google cohort", "?entry=listening&source=google&device=narrow&days=28&offset=29", true, 200, &vibe.MeasurementSearch{Days: 28, Offset: 29, Entry: "listening", Source: "google", Device: "narrow"}},
		{"too long", "?days=365", true, 400, nil},
		{"unknown page", "?entry=secret", true, 400, nil},
		{"negative offset", "?offset=-1", true, 400, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fixture := &measurementFixture{}
			req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/measurements"+tt.query, nil)
			if tt.authorized {
				ctx := context.WithValue(req.Context(), helper.AdminUserKey, &vibe.AdminUser{ID: "fixture"})
				req = req.WithContext(ctx)
			}
			w := httptest.NewRecorder()
			AdminMeasurements(fixture).ServeHTTP(w, req)
			if w.Code != tt.status || (tt.want == nil) != (fixture.search == nil) || tt.want != nil && *fixture.search != *tt.want {
				t.Fatalf("code %d search %+v", w.Code, fixture.search)
			}
		})
	}
}
