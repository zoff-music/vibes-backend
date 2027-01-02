package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/zoff-music/vibes-backend/config"
	"github.com/zoff-music/vibes-backend/vibe"
)

func TestAdminReadProtection(t *testing.T) {
	type protectionTest struct {
		path   string
		name   string
		pepper string
		status int
	}
	tests := []protectionTest{
		{"/api/v1/admin/measurements", "measurements disabled", "", http.StatusNotFound},
		{"/api/v1/admin/measurements", "measurements unauthorized", "test", http.StatusUnauthorized},
		{"/api/v1/admin/changelogs/reactions?platform=unknown", "reactions disabled", "", http.StatusNotFound},
		{"/api/v1/admin/changelogs/reactions?platform=unknown", "reactions unauthorized", "test", http.StatusUnauthorized},
		{"/api/v1/admin/listeners?from=-1", "listeners disabled", "", http.StatusNotFound},
		{"/api/v1/admin/listeners?from=-1", "listeners unauthorized", "test", http.StatusUnauthorized},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := Server{
				Config: &config.Config{AdminPasswordPepper: tt.pepper, CookieSecret: "test"},
				Router: mux.NewRouter(),
			}
			s.setupRoutes()
			response := httptest.NewRecorder()
			// An unsupported filter would return 400 if the handler ran before authentication.
			req := httptest.NewRequest(http.MethodGet, tt.path, nil)
			s.Router.ServeHTTP(response, req)
			if response.Code != tt.status {
				t.Fatalf("status = %d, want %d", response.Code, tt.status)
			}
		})
	}
}

type routeLimitRecorder struct {
	request vibe.RateLimitRequest
}

func (r *routeLimitRecorder) CheckRateLimit(_ context.Context, request vibe.RateLimitRequest) (*vibe.RateLimitResult, error) {
	r.request = request
	return &vibe.RateLimitResult{Allowed: true}, nil
}

func TestProviderAndActivityRoutes(t *testing.T) {
	type routeTest struct {
		name, method, path, route, bucket string
		limit                             int
		rate                              time.Duration
	}
	tests := []routeTest{
		{"SoundCloud token", http.MethodGet, "/api/v1/tokens/soundcloud", "GetToken", "GetSoundCloudToken", 60, time.Minute},
		{"YouTube token", http.MethodGet, "/api/v1/tokens/youtube", "GetToken", "GetYouTubeToken", 60, time.Minute},
		{"SoundCloud callback", http.MethodGet, "/api/v1/callbacks/soundcloud", "OAuthCallback", "SoundCloudCallback", 30, 10 * time.Minute},
		{"YouTube callback", http.MethodGet, "/api/v1/callbacks/youtube", "OAuthCallback", "YouTubeCallback", 30, 10 * time.Minute},
		{"SoundCloud authorization", http.MethodGet, "/api/v1/authorizations/soundcloud", "Authorize", "Authorize", 20, 10 * time.Minute},
		{"YouTube authorization", http.MethodGet, "/api/v1/authorizations/youtube", "Authorize", "Authorize", 20, 10 * time.Minute},
		{"measurements", http.MethodPost, "/api/v1/measurements", "CreateMeasurements", "CreateMeasurements", 60, time.Minute},
		{"current activity", http.MethodPost, "/api/v1/activities", "CreateActivities", "CreateAnalyticsEvent", 120, time.Minute},
		{"legacy activity", http.MethodPost, "/api/v1/usage-events", "CreateActivities", "CreateAnalyticsEvent", 120, time.Minute},
		{name: "unsupported provider", method: http.MethodGet, path: "/api/v1/tokens/unknown"},
		{name: "unsupported activity", method: http.MethodPost, path: "/api/v1/activity"},
	}
	s := Server{Config: &config.Config{}, Router: mux.NewRouter()}
	s.setupRoutes()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, tt.path, nil)
			var match mux.RouteMatch
			matched := s.Router.Match(req, &match)
			if tt.route == "" {
				if matched {
					t.Fatal("unexpected match")
				}
				return
			}
			if !matched || match.Route.GetName() != tt.route {
				t.Fatalf("expected route %s", tt.route)
			}

			// Exercise the actual template and policies without invoking a provider.
			template, err := match.Route.GetPathTemplate()
			if err != nil {
				t.Fatal(err)
			}
			router := mux.NewRouter()
			router.HandleFunc(template, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusNoContent)
			}).Methods(tt.method).Name(tt.route)
			checker := &routeLimitRecorder{}
			s.Config.RateLimitEnabled = tt.route != "CreateActivities" && tt.route != "CreateMeasurements"
			s.addRateLimitMiddleware(checker, router)
			response := httptest.NewRecorder()
			router.ServeHTTP(response, req)
			got := checker.request
			if response.Code != http.StatusNoContent || got.RouteName != tt.bucket || got.Limit != tt.limit || got.Rate != tt.rate {
				t.Fatalf("status %d, bucket %q, limit %d per %s", response.Code, got.RouteName, got.Limit, got.Rate)
			}
		})
	}
}

func TestInternalHealth(t *testing.T) {
	type healthTest struct {
		name, method string
		status       int
	}
	tests := []healthTest{
		{"readiness", http.MethodGet, http.StatusOK},
		{"unsupported method", http.MethodPost, http.StatusMethodNotAllowed},
	}
	s := Server{InternalRouter: mux.NewRouter()}
	s.setupInternalRoutes()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp := httptest.NewRecorder()
			req := httptest.NewRequest(tt.method, "/_healthz", nil)
			s.InternalRouter.ServeHTTP(resp, req)
			if resp.Code != tt.status || tt.status == http.StatusOK && resp.Body.String() != "OK" {
				t.Fatalf("unexpected probe response: %d %q", resp.Code, resp.Body.String())
			}
		})
	}
}
