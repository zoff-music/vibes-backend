package handler

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/zoff-music/vibes-backend/server/internal/helper"
	"github.com/zoff-music/vibes-backend/vibe"
)

type playlistOAuthFixture struct {
	authProvider, tokenProvider string
	state                       string
	verifier                    string
	sourceHash                  string
	grantKey                    string
	storedToken                 string
	deadline                    time.Time
}

func (f *playlistOAuthFixture) SavePendingOAuthState(_ context.Context, _, state, verifier string) error {
	f.state = state
	f.verifier = verifier
	return nil
}

func (f *playlistOAuthFixture) GetOAuthURL(state, _ string) string {
	return "https://provider.example/authorize?state=" + url.QueryEscape(state)
}

func (f *playlistOAuthFixture) ConsumePendingOAuthState(_ context.Context, user, state string) (*vibe.PendingOAuthState, error) {
	if state != f.state || user != "initiator" {
		return &vibe.PendingOAuthState{}, nil
	}
	f.state = ""
	return &vibe.PendingOAuthState{UserID: user, CodeVerifier: f.verifier}, nil
}

func (f *playlistOAuthFixture) ExchangeCode(_ context.Context, _, _ string) (*vibe.TokenResponse, error) {
	return &vibe.TokenResponse{AccessToken: "provider-access", RefreshToken: "provider-refresh", ExpiresIn: 3600}, nil
}

func (f *playlistOAuthFixture) SavePlaylistAuthorization(_ context.Context, grantKey, sourceHash, accessToken string, deadline time.Time) error {
	f.grantKey = grantKey
	f.sourceHash = sourceHash
	f.storedToken = accessToken
	f.deadline = deadline
	return nil
}

func TestPlaylistOAuthCallback(t *testing.T) {
	const channel = "64c87dc5-d635-4805-9c2c-3ff3d8850257"
	const verifier = "7332b8c5-2866-4181-9acf-6cc58178d5d5"
	digest := sha256.Sum256([]byte(verifier))
	challenge := hex.EncodeToString(digest[:])
	type testCase struct {
		name, provider, source, callbackUser, flow string
		status                                     int
	}
	tests := []testCase{
		{"youtube", "youtube", "PL123", "initiator", "web", http.StatusOK},
		{"soundcloud", "soundcloud", "https://soundcloud.com/artist/sets/music", "initiator", "native", http.StatusSeeOther},
		{"different browser", "youtube", "PL123", "other", "web", http.StatusBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &playlistOAuthFixture{}
			ctx := context.WithValue(t.Context(), helper.SessionKey, vibe.SessionPayload{UserID: "initiator", AuthType: "cookie"})
			start := httptest.NewRequestWithContext(ctx, http.MethodGet, "/?playlist="+url.QueryEscape(tt.source)+"&channel="+channel+"&flow="+tt.flow+"&challenge="+challenge, nil)
			vars := map[string]string{"provider": tt.provider}
			start = mux.SetURLVars(start, vars)
			redirect := httptest.NewRecorder()
			Authorize(f, map[string]vibe.OAuthAuthorizer{tt.provider: f})(redirect, start)
			if redirect.Code != http.StatusTemporaryRedirect || f.state == "" {
				t.Fatal("authorization did not start")
			}
			state := f.state
			callbackCtx := context.WithValue(t.Context(), helper.SessionKey, vibe.SessionPayload{UserID: tt.callbackUser, AuthType: "cookie"})
			callback := httptest.NewRequestWithContext(callbackCtx, http.MethodGet, "/?code=provider-code&state="+url.QueryEscape(state), nil)
			callback = mux.SetURLVars(callback, vars)
			result := httptest.NewRecorder()
			OAuthCallback(f, map[string]vibe.OAuthExchanger{tt.provider: f})(result, callback)
			if result.Code != tt.status || strings.Contains(result.Body.String(), "provider-access") || strings.Contains(result.Body.String(), "provider-refresh") {
				t.Fatal("unexpected callback response")
			}
			if tt.status == http.StatusBadRequest {
				if f.storedToken != "" {
					t.Fatal("another session stored a credential")
				}
				return
			}
			if f.authProvider != "" || f.tokenProvider != "" {
				t.Fatal("playlist-only grant persisted account credentials")
			}
			if f.sourceHash != playlistHash(tt.provider+"."+tt.source) || f.storedToken != "provider-access" || time.Until(f.deadline) > 5*time.Minute || result.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("invalid import authorization")
			}
			if tt.flow == "web" {
				if f.grantKey != playlistGrantKey("web-"+channel, "initiator") || f.grantKey == playlistGrantKey("web-"+channel, "other") || strings.Contains(result.Body.String(), "<code") || strings.Contains(result.Body.String(), "paste") {
					t.Fatal("browser grant must resume within the initiating session without code entry")
				}
			} else {
				receipt, ok := strings.CutPrefix(result.Header().Get("Location"), "zoff://playlist-import#")
				if !ok || receipt == "" || f.grantKey != playlistGrantKey(receipt+"."+verifier, "") || f.grantKey == playlistGrantKey(receipt+".incorrect", "") {
					t.Fatal("native return must require the initiating app verifier")
				}
			}
			replay := httptest.NewRecorder()
			OAuthCallback(f, map[string]vibe.OAuthExchanger{tt.provider: f})(replay, callback)
			if replay.Code != http.StatusBadRequest {
				t.Fatal("callback accepted a replay")
			}
		})
	}
}

func (f *playlistOAuthFixture) UpsertAuthToken(_ context.Context, _, provider, _, _ string, _ time.Time) error {
	f.authProvider = provider
	return nil
}

func (f *playlistOAuthFixture) UpsertAccessToken(_ context.Context, _, provider, _, _ string, _, _ time.Time) error {
	f.tokenProvider = provider
	return nil
}

func TestAccountOAuthCallback(t *testing.T) {
	type callbackTest struct {
		name, provider, destination string
		status                      int
	}
	tests := []callbackTest{
		{"YouTube", "youtube", "/callback?status=success&provider=youtube", http.StatusTemporaryRedirect},
		{"SoundCloud", "soundcloud", "/callback?status=success&provider=soundcloud", http.StatusTemporaryRedirect},
		{"unsupported provider", "unknown", "", http.StatusNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &playlistOAuthFixture{state: tt.provider + ".state"}
			ctx := context.WithValue(t.Context(), helper.SessionKey, vibe.SessionPayload{UserID: "initiator", AuthType: "cookie"})
			req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/?code=provider-code&state="+url.QueryEscape(f.state), nil)
			req = mux.SetURLVars(req, map[string]string{"provider": tt.provider})
			response := httptest.NewRecorder()
			callback := OAuthCallback(f, map[string]vibe.OAuthExchanger{tt.provider: f})
			callback(response, req)
			if response.Code != tt.status || response.Header().Get("Location") != tt.destination {
				t.Fatalf("unexpected callback status or destination: %d %s", response.Code, response.Header().Get("Location"))
			}
			if tt.status == http.StatusNotFound {
				if f.authProvider != "" || f.tokenProvider != "" {
					t.Fatal("unknown provider wrote credentials")
				}
				return
			}
			if f.authProvider != tt.provider || f.tokenProvider != tt.provider {
				t.Fatal("credential provider mismatch")
			}
		})
	}
}
