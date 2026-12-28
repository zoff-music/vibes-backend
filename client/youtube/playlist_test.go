package youtube

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/zoff-music/vibes-backend/client"
	"github.com/zoff-music/vibes-backend/internalerror"
	"github.com/zoff-music/vibes-backend/vibe"
)

func TestPlaylistAuthorization(t *testing.T) {
	type testCase struct {
		name, token, reason string
		status              int
		wantAccessError     bool
	}
	tests := []testCase{
		{"public", "", "", 200, false},
		{"private", "", "playlistItemsNotAccessible", 403, true},
		{"hidden or missing", "", "playlistNotFound", 404, true},
		{"quota", "", "quotaExceeded", 403, false},
		{"authenticated", "test-token", "", 200, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				wantHeader := ""
				if tt.token != "" {
					wantHeader = "Bearer " + tt.token
				}
				if r.Header.Get("Authorization") != wantHeader {
					t.Error("unexpected authorization header")
				}
				w.WriteHeader(tt.status)
				if tt.reason != "" {
					err := json.NewEncoder(w).Encode(searchErrorResponse{Error: searchError{Errors: []searchErrorReason{{Reason: tt.reason}}}})
					if err != nil {
						t.Errorf("error encoding provider fixture: %v", err)
					}
					return
				}
				err := json.NewEncoder(w).Encode(youtubePlaylistItemsResponse{Items: []youtubePlaylistItem{}})
				if err != nil {
					t.Errorf("error encoding provider fixture: %v", err)
				}
			}))
			t.Cleanup(upstream.Close)
			c := Client{apiKey: "test-key", Endpoint: upstream.URL, HTTPClient: client.HTTPClient{Client: upstream.Client()}}
			_, err := c.GetProviderPlaylist(t.Context(), "list", vibe.RoomTypeMusic, tt.token)
			var accessError internalerror.ErrPlaylistAccess
			if errors.As(err, &accessError) != tt.wantAccessError || (err == nil) != (tt.status == 200) {
				t.Fatalf("unexpected error: %v", err)
			}
			if tt.wantAccessError {
				var status internalerror.HTTPStatusCodeError
				if !errors.As(err, &status) || status.StatusCode != tt.status || err.Error() != "error accessing provider playlist" {
					t.Fatalf("missing provider status or exposed upstream cause: %v", err)
				}
			}
		})
	}
}

func TestPlaylistRegionalAvailability(t *testing.T) {
	type testCase struct {
		name        string
		restriction *videoRegionRestriction
		wantItems   int
	}
	tests := []testCase{
		{"available everywhere", nil, 1},
		{"available in one region", &videoRegionRestriction{Allowed: []string{"NO"}}, 1},
		{"unavailable everywhere", &videoRegionRestriction{Allowed: []string{}}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/playlistItems":
					page := youtubePlaylistItemsResponse{Items: []youtubePlaylistItem{
						{ContentDetails: youtubePlaylistItemContentDetails{VideoID: "video"}},
					}}
					err := json.NewEncoder(w).Encode(page)
					if err != nil {
						t.Errorf("error encoding provider fixture: %v", err)
					}
				case "/videos":
					video := videoItem{
						ID:             "video",
						Snippet:        videoSnippet{CategoryID: youtubeMusicCategoryID},
						Status:         videoStatus{Embeddable: true},
						ContentDetails: videoContentDetails{Duration: "PT1M", RegionRestriction: tt.restriction},
					}
					err := json.NewEncoder(w).Encode(videoResponse{Items: []videoItem{video}})
					if err != nil {
						t.Errorf("error encoding provider fixture: %v", err)
					}
				default:
					http.NotFound(w, r)
				}
			}))
			t.Cleanup(upstream.Close)
			c := Client{apiKey: "test-key", Endpoint: upstream.URL, HTTPClient: client.HTTPClient{Client: upstream.Client()}}
			playlist, err := c.GetProviderPlaylist(t.Context(), "list", vibe.RoomTypeMusic, "")
			if err != nil {
				t.Fatal(err)
			}
			if len(playlist.Items) != tt.wantItems {
				t.Fatalf("got %d items, want %d", len(playlist.Items), tt.wantItems)
			}
		})
	}
}
