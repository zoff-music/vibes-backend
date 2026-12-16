package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/zoff-music/vibes-backend/vibe"
)

type moderationLogFixture struct {
	called   bool
	from, to int
}

func (f *moderationLogFixture) ListModeration(_ context.Context, from, to int) (*vibe.ModerationLog, error) {
	f.called = true
	f.from = from
	f.to = to
	return &vibe.ModerationLog{Entries: []vibe.ModerationEntry{}}, nil
}

func TestAdminModeration(t *testing.T) {
	type pageTest struct {
		name, query string
		from, to    int
		invalid     bool
	}
	tests := []pageTest{
		{name: "first page", to: 14},
		{name: "second page", query: "from=15", from: 15, to: 29},
		{name: "inclusive range", query: "from=30&to=30", from: 30, to: 30},
		{name: "negative", query: "from=-1", invalid: true},
		{name: "malformed", query: "to=x", invalid: true},
		{name: "overflow", query: "from=9223372036854775807", invalid: true},
		{name: "reversed", query: "from=10&to=9", invalid: true},
		{name: "too many", query: "from=15&to=30", invalid: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fixture := moderationLogFixture{}
			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodGet, "/api/v1/admin/restrictions?"+tt.query, nil)
			AdminModeration(&fixture).ServeHTTP(w, r)
			if tt.invalid {
				if w.Code != http.StatusBadRequest || fixture.called {
					t.Fatalf("invalid range returned %d, called=%t", w.Code, fixture.called)
				}
				return
			}
			if w.Code != http.StatusOK || !fixture.called || fixture.from != tt.from || fixture.to != tt.to {
				t.Fatalf("status %d, query %+v", w.Code, fixture)
			}
		})
	}
}
