package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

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
