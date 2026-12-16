package plausible

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/zoff-music/vibes-backend/client"
	"github.com/zoff-music/vibes-backend/vibe"
)

type analyticsEventCase struct {
	name        string
	eventName   string
	interactive *bool
	ip          string
	dropped     bool
}

func TestCreateAnalyticsEvent(t *testing.T) {
	nonInteractive := false
	tests := []analyticsEventCase{
		{name: "normal pageview", eventName: "pageview", ip: "192.0.2.1"},
		{name: "active playback", eventName: "Playback", interactive: &nonInteractive, ip: "192.0.2.1"},
		{name: "filtered", eventName: "Playback", interactive: &nonInteractive, ip: "2001:db8::1", dropped: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			surface, err := json.Marshal("web")
			if err != nil {
				t.Fatal(err)
			}
			event := vibe.AnalyticsEvent{
				Name:        tt.eventName,
				URL:         "https://zoff.me/music",
				Domain:      "zoff.me",
				Properties:  map[string]json.RawMessage{"surface": surface},
				Interactive: tt.interactive,
				Version:     37,
			}
			visitor := vibe.AnalyticsVisitor{IP: tt.ip, UserAgent: "test browser"}
			upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/api/event" {
					t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
				}
				if r.Header.Get("X-Forwarded-For") != visitor.IP || r.Header.Get("X-Plausible-IP") != visitor.IP || r.UserAgent() != visitor.UserAgent {
					t.Error("visitor identity changed en route to Plausible")
				}
				if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
					t.Error("unexpected credentials on analytics request")
				}
				var got eventRequest
				err := json.NewDecoder(r.Body).Decode(&got)
				if err != nil || !reflect.DeepEqual(got.AnalyticsEvent, event) {
					t.Errorf("unexpected event: %+v, error: %v", got, err)
				}
				if !reflect.DeepEqual(got.InteractiveLong, tt.interactive) {
					t.Error("incorrect interactive flag for Plausible CE")
				}
				if tt.dropped {
					w.Header().Set("X-Plausible-Dropped", "1")
				}
				w.WriteHeader(http.StatusAccepted)
			}))
			t.Cleanup(upstream.Close)

			c := Client{Endpoint: upstream.URL + "/api/event", HTTPClient: client.HTTPClient{Client: upstream.Client()}}
			result, err := c.CreateAnalyticsEvent(t.Context(), event, visitor)
			if err != nil {
				t.Fatal(err)
			}
			if result.Dropped != tt.dropped {
				t.Errorf("dropped = %t, want %t", result.Dropped, tt.dropped)
			}
		})
	}
}
