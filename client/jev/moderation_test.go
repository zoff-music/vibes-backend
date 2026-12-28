package jev

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/zoff-music/vibes-backend/client"
	"github.com/zoff-music/vibes-backend/vibe"
)

func TestReviewRoomNames(t *testing.T) {
	type reviewTest struct {
		name      string
		answers   map[string]reviewAnswer
		wantError bool
	}
	low, high := 0.1, 0.9
	tests := []reviewTest{
		{name: "ordered decisions at threshold", answers: map[string]reviewAnswer{
			"1": {Type: "noul", Probability: &high},
			"0": {Type: "noul", Probability: &low},
		}},
		{name: "missing answer", answers: map[string]reviewAnswer{"0": {Type: "noul", Probability: &low}}, wantError: true},
		{name: "missing probability", answers: map[string]reviewAnswer{"0": {Type: "noul"}, "1": {Type: "noul", Probability: &low}}, wantError: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var input reviewRequest
				err := json.NewDecoder(r.Body).Decode(&input)
				if err != nil {
					t.Error(err)
					return
				}
				if input.State["0"] != "Alpha" || input.State["1"] != "Beta" || len(input.Questions) != 2 {
					t.Error("unexpected room review batch")
				}
				w.Header().Set("Content-Type", "application/json")
				err = json.NewEncoder(w).Encode(reviewResponse{Answers: tt.answers})
				if err != nil {
					t.Error(err)
				}
			}))
			t.Cleanup(upstream.Close)
			c := Client{Enabled: true, Endpoint: upstream.URL, threshold: 0.9, HTTPClient: client.HTTPClient{Client: upstream.Client()}}
			claimed := vibe.RoomNameReview{
				StartedAt: time.Now().UTC(),
				Rooms:     []vibe.RoomNameDecision{{ID: "a", Name: "Alpha"}, {ID: "b", Name: "Beta"}},
			}
			result, err := c.ReviewRoomNames(t.Context(), claimed)
			if tt.wantError {
				if err == nil || result != nil {
					t.Fatal("incomplete review returned as a success")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !result.StartedAt.Equal(claimed.StartedAt) || len(result.Rooms) != 2 || result.Rooms[0].ID != "a" || result.Rooms[1].ID != "b" {
				t.Fatal("lost claim time or room identity")
			}
			if result.Rooms[0].Flagged || !result.Rooms[1].Flagged || claimed.Rooms[1].Flagged {
				t.Fatal("unexpected review decision or mutated input")
			}
		})
	}
}
