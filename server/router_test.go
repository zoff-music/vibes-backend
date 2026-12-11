package server

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gorilla/mux"
	"github.com/zoff-music/vibes-backend/config"
)

func TestAdminChangelogReactionsProtection(t *testing.T) {
	tests := []struct {
		name   string
		pepper string
		status int
	}{
		{"admin disabled", "", http.StatusNotFound},
		{"listener without an admin session", "test", http.StatusUnauthorized},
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
			req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/changelogs/reactions?platform=unknown", nil)
			s.Router.ServeHTTP(response, req)
			if response.Code != tt.status {
				t.Fatalf("status = %d, want %d", response.Code, tt.status)
			}
		})
	}
}
