package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/zoff-music/vibes-backend/server/internal/helper"
	"github.com/zoff-music/vibes-backend/vibe"
)

func TestSessionCookies(t *testing.T) {
	type sessionTest struct {
		name                                       string
		payload                                    vibe.SessionPayload
		embed, invalid, missing, manageKeys, fresh bool
		status                                     int
	}
	existing := vibe.SessionPayload{UserID: "known", AuthType: "cookie"}
	tests := []sessionTest{
		{name: "new session", missing: true, fresh: true, status: http.StatusNoContent},
		{name: "bad signature gets a new identity", invalid: true, fresh: true, status: http.StatusNoContent},
		{name: "empty identity", fresh: true, status: http.StatusNoContent},
		{name: "renew existing", payload: existing, status: http.StatusNoContent},
		{name: "legacy cookie", payload: vibe.SessionPayload{UserID: "known"}, status: http.StatusNoContent},
		{name: "isolated embed", payload: existing, embed: true, status: http.StatusNoContent},
		{name: "key management", payload: existing, manageKeys: true, status: http.StatusNoContent},
		{name: "no cookie for key management", missing: true, manageKeys: true, status: http.StatusUnauthorized},
		{name: "invalid key management cookie", invalid: true, manageKeys: true, status: http.StatusUnauthorized},
		{name: "agent cannot issue keys", payload: vibe.SessionPayload{UserID: "known", MCP: true, AuthType: "cookie"}, manageKeys: true, status: http.StatusUnauthorized},
		{name: "embed cannot issue keys", payload: existing, embed: true, manageKeys: true, status: http.StatusForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := SessionMiddleware{Secret: "session-test", CookieMaxAge: time.Hour, EmbedBasePath: "/embed"}
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			name := sessionCookieName
			if tt.embed {
				req.Header.Set(embedRequestHeader, embedRequestHeaderValue)
				name = embedSessionCookieName
			}
			if !tt.missing {
				value, err := m.sessionValue(tt.payload)
				if err != nil {
					t.Fatal(err)
				}
				if tt.invalid {
					value = "invalid"
				}
				req.AddCookie(&http.Cookie{Name: name, Value: value})
			}
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				got, ok := helper.GetSessionFromContext(r.Context())
				if !ok || got.IsEmpty() || got.AuthType != "cookie" || got.Embed != tt.embed || got.IsNew != tt.fresh {
					t.Fatal("incorrect session in request context")
				}
				if !tt.fresh && got.UserID != tt.payload.UserID {
					t.Fatal("existing identity changed")
				}
				w.WriteHeader(http.StatusNoContent)
			})
			handler := m.Middleware(next)
			if tt.manageKeys {
				handler = m.MCPBrowser(next)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tt.status {
				t.Fatalf("status = %d, want %d", rec.Code, tt.status)
			}
			cookies := rec.Result().Cookies()
			if tt.manageKeys {
				if len(cookies) != 0 {
					t.Fatal("key management attempted to create or refresh a session")
				}
				return
			}
			if len(cookies) != 1 || cookies[0].Name != name || !cookies[0].Secure || !cookies[0].HttpOnly {
				t.Fatal("unexpected cookie scope")
			}
		})
	}
}
