package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/google/uuid"
	"github.com/zoff-music/vibes-backend/vibe"
)

type analyticsRecorder struct {
	event   vibe.AnalyticsEvent
	visitor vibe.AnalyticsVisitor
	dropped bool
}

func (a *analyticsRecorder) CreateAnalyticsEvent(_ context.Context, event vibe.AnalyticsEvent, visitor vibe.AnalyticsVisitor) (*vibe.AnalyticsResult, error) {
	a.event = event
	a.visitor = visitor
	return &vibe.AnalyticsResult{Dropped: a.dropped}, nil
}

type analyticsRequestCase struct {
	name         string
	path         string
	eventName    string
	version      int
	properties   map[string]string
	wantSurface  string
	wantPlatform string
	optOut       string
	dropped      bool
	status       int
}

type trackerPayload struct {
	Name        string            `json:"n"`
	URL         string            `json:"u"`
	Domain      string            `json:"d"`
	Version     int               `json:"v,omitempty"`
	Interactive *bool             `json:"i,omitempty"`
	Properties  map[string]string `json:"p,omitempty"`
}

func TestCreateActivities(t *testing.T) {
	tests := []analyticsRequestCase{
		{name: "old browser tab", path: "/music", version: 37, wantSurface: "web", wantPlatform: "browser", status: 202},
		{name: "blank surface", path: "/music", version: 37, properties: map[string]string{"surface": " ", "app_platform": "browser"}, wantSurface: "web", wantPlatform: "browser", status: 202},
		{name: "old desktop retains surface", path: "/music", version: 37, properties: map[string]string{"surface": "desktop"}, wantSurface: "desktop", status: 202},
		{name: "other platform is not web", path: "/music", version: 37, properties: map[string]string{"app_platform": "tauri"}, wantPlatform: "tauri", status: 202},
		{name: "old admin tab", path: "/admin/rooms", version: 37, wantSurface: "admin", wantPlatform: "browser", status: 202},
		{name: "admin prefix in room name", path: "/administrator", version: 37, wantSurface: "web", wantPlatform: "browser", status: 202},
		{name: "old outbound event", path: "/admin?tab=users", eventName: "Outbound Link: Click", version: 37, properties: map[string]string{"url": "https://example.org"}, wantSurface: "admin", wantPlatform: "browser", status: 202},
		{name: "desktop playback", path: "/music", eventName: "Playback", version: 37, properties: map[string]string{"surface": "desktop", "app_platform": "tauri"}, wantSurface: "desktop", wantPlatform: "tauri", status: 202},
		{name: "native pageview", path: "/music", properties: map[string]string{"surface": "mobile", "app_platform": "ios"}, wantSurface: "mobile", wantPlatform: "ios", status: 202},
		{name: "unrecognized client stays unattributed", path: "/music", status: 202},
		{name: "filtered upstream", path: "/music", version: 37, wantSurface: "web", wantPlatform: "browser", dropped: true, status: 202},
		{name: "wrong origin", path: ".example.org/music", version: 37, status: 400},
		{name: "do not track", optOut: "DNT", status: 204},
		{name: "global privacy control", optOut: "Sec-GPC", status: 204},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			event := trackerPayload{Name: "pageview", URL: "https://zoff.me" + tt.path, Domain: "zoff.me", Version: tt.version, Properties: tt.properties}
			if tt.eventName != "" {
				event.Name = tt.eventName
			}
			if event.Name == "Playback" {
				nonInteractive := false
				event.Interactive = &nonInteractive
			}
			body, err := json.Marshal(event)
			if err != nil {
				t.Fatal(err)
			}
			request := httptest.NewRequest(http.MethodPost, "/api/v1/activities", bytes.NewReader(body))
			request.Header.Set("Content-Type", "text/plain")
			request.Header.Set("User-Agent", "test browser")
			request.Header.Set("X-Forwarded-For", "192.0.2.5, 2001:db8::1")
			request.Header.Set("X-Plausible-IP", "192.0.2.6")
			if tt.optOut != "" {
				request.Header.Set(tt.optOut, "1")
			}
			recorder := analyticsRecorder{dropped: tt.dropped}
			response := httptest.NewRecorder()
			CreateActivities(&recorder, "zoff.me").ServeHTTP(response, request)
			if response.Code != tt.status || response.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("status %d, headers %v, want status %d and no-store", response.Code, response.Header(), tt.status)
			}
			if tt.status != http.StatusAccepted {
				if recorder.event.Name != "" {
					t.Fatal("unexpected forwarded event")
				}
				return
			}
			if recorder.visitor.IP != "2001:db8::1" || recorder.visitor.UserAgent != "test browser" {
				t.Fatalf("unexpected visitor: %+v", recorder.visitor)
			}
			if (response.Header().Get("X-Plausible-Dropped") == "1") != tt.dropped {
				t.Fatal("incorrect drop status")
			}
			if recorder.event.Name != event.Name || recorder.event.URL != event.URL || !reflect.DeepEqual(recorder.event.Interactive, event.Interactive) {
				t.Fatalf("unexpected event: %+v", recorder.event)
			}
			want := make(map[string]string)
			maps.Copy(want, tt.properties)
			if tt.wantSurface != "" {
				want["surface"] = tt.wantSurface
			}
			if tt.wantPlatform != "" {
				want["app_platform"] = tt.wantPlatform
			}
			got := make(map[string]string)
			for key, raw := range recorder.event.Properties {
				var value string
				err = json.Unmarshal(raw, &value)
				if err != nil {
					t.Fatal(err)
				}
				got[key] = value
			}
			if !maps.Equal(got, want) || recorder.event.HasSurface() != (tt.wantSurface != "") {
				t.Errorf("properties %v, want %v", got, want)
			}
		})
	}
}

type measurementRecorder struct{ count int }

func (f *measurementRecorder) RecordMeasurement(_ context.Context, _ vibe.Measurement) error {
	f.count++
	return nil
}

func TestCreateMeasurements(t *testing.T) {
	valid := vibe.Measurement{
		VisitID: uuid.New(), ViewID: uuid.New(), Page: "listening", Entry: "listening", Source: "google", Device: "narrow",
	}
	private := valid
	private.Page = "private-room-name"
	impossible := valid
	impossible.Created = true
	unseen := valid
	unseen.Clicked = 1
	duplicate := valid
	duplicate.VisitID = valid.ViewID
	first := valid
	first.Page = "create"
	first.Variant = "start-v1-control"
	another := first
	another.Variant = "start-v1-shortcut"
	wrongPage := first
	wrongPage.Page = "home"
	unlisted := first
	unlisted.Variant = "start-v1-other"
	type testCase struct {
		name   string
		value  vibe.Measurement
		optOut string
		status int
		writes int
	}
	tests := []testCase{
		{"valid", valid, "", 204, 1},
		{"do not track", valid, "DNT", 204, 0},
		{"global privacy control", valid, "Sec-GPC", 204, 0},
		{"unlisted page", private, "", 400, 0},
		{"invalid funnel", impossible, "", 400, 0},
		{"click without impression", unseen, "", 400, 0},
		{"reused identifier", duplicate, "", 400, 0},
		{"first setup A", first, "", 204, 1},
		{"first setup B", another, "", 204, 1},
		{"wrong experiment page", wrongPage, "", 400, 0},
		{"invalid assignment", unlisted, "", 400, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body, err := json.Marshal(tt.value)
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(http.MethodPost, "/api/v1/measurements", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			if tt.optOut != "" {
				req.Header.Set(tt.optOut, "1")
			}
			w := httptest.NewRecorder()
			db := &measurementRecorder{}
			CreateMeasurements(db).ServeHTTP(w, req)
			if w.Code != tt.status || db.count != tt.writes {
				t.Fatalf("status %d writes %d", w.Code, db.count)
			}
		})
	}
}
