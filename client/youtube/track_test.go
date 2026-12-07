package youtube

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/zoff-music/vibes-backend/client"
	"github.com/zoff-music/vibes-backend/internalerror"
	"github.com/zoff-music/vibes-backend/vibe"
)

func TestWorldwideBlockedVideos(t *testing.T) {
	countries := strings.Fields(youtubeCountryCodes)
	tests := []struct {
		name        string
		restriction *videoRegionRestriction
		unavailable bool
	}{
		{name: "no restriction"},
		{name: "empty blocked list", restriction: &videoRegionRestriction{Blocked: []string{}}},
		{name: "explicitly empty allowed list", restriction: &videoRegionRestriction{Allowed: []string{}}, unavailable: true},
		{name: "all countries blocked despite embeddable status", restriction: &videoRegionRestriction{Blocked: countries}, unavailable: true},
		{name: "one country still available", restriction: &videoRegionRestriction{Blocked: countries[1:]}},
		{name: "duplicate codes do not imply worldwide block", restriction: &videoRegionRestriction{Blocked: append(append([]string{}, countries[1:]...), countries[1])}},
		{name: "regional allowed list", restriction: &videoRegionRestriction{Allowed: []string{"NO"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			item := videoItem{ID: "video", Snippet: videoSnippet{CategoryID: youtubeMusicCategoryID}, Status: videoStatus{Embeddable: true}, ContentDetails: videoContentDetails{Duration: "PT4M4S", RegionRestriction: tt.restriction}}
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/search" {
					err := json.NewEncoder(w).Encode(searchResponse{Items: []searchItem{{ID: searchID{VideoID: "video"}}}})
					if err != nil {
						t.Error(err)
					}
					return
				}
				err := json.NewEncoder(w).Encode(videoResponse{Items: []videoItem{item}})
				if err != nil {
					t.Error(err)
				}
			}))
			t.Cleanup(upstream.Close)
			c := Client{apiKey: "test-key", Endpoint: upstream.URL, HTTPClient: client.HTTPClient{Client: upstream.Client()}}
			_, err := c.GetProviderItem(t.Context(), "video")
			var unavailable internalerror.ErrProviderItemNotFound
			if errors.As(err, &unavailable) != tt.unavailable || (err != nil) != tt.unavailable {
				t.Fatalf("provider error = %v, unavailable = %v", err, tt.unavailable)
			}
			items, err := c.SearchProviderItems(t.Context(), "video", vibe.RoomTypeMusic)
			if err != nil {
				t.Fatal(err)
			}
			if (len(items) == 0) != tt.unavailable {
				t.Fatalf("search returned %d items", len(items))
			}
			generated, err := c.getGeneratedPlaylistItems(t.Context(), []string{"video"}, vibe.RoomTypeMusic)
			if err != nil {
				t.Fatal(err)
			}
			if (len(generated) == 0) != tt.unavailable {
				t.Fatalf("generation returned %d items", len(generated))
			}
		})
	}
}
