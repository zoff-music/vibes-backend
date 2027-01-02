package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/zoff-music/vibes-backend/vibe"
)

type roomStreamFixture struct {
	vibe.RoomEventV3ReplayNotifier
	vibe.RoomEventV3StateFetcherUpdater
	snapshot   bool
	queueReads int
	events     chan []byte
}

func (f *roomStreamFixture) PrepareReplay(context.Context, string, string) (*vibe.ReplaySubscription, error) {
	return &vibe.ReplaySubscription{AfterID: "1700-0", RequiresSnapshot: f.snapshot}, nil
}

func (f *roomStreamFixture) SubscribeFrom(context.Context, string, string) (*vibe.SubscriptionContainer, error) {
	return &vibe.SubscriptionContainer{Subscription: f}, nil
}

func (f *roomStreamFixture) Listen() chan []byte { return f.events }
func (f *roomStreamFixture) Destroy()            {}

func (f *roomStreamFixture) NotifyRoomUpdatesV3(context.Context, string, []vibe.RoomEventV3) error {
	return nil
}

func (f *roomStreamFixture) GetRoomV2(context.Context, string, string) (*vibe.RoomV2, error) {
	return &vibe.RoomV2{ID: "room"}, nil
}

func (f *roomStreamFixture) GetPlaylistItems(context.Context, string) ([]vibe.PlaylistItem, error) {
	f.queueReads++
	return []vibe.PlaylistItem{{Title: "queued track"}}, nil
}

func (f *roomStreamFixture) GetPlaybackStateV2(context.Context, string) (*vibe.PlaybackStateV2, error) {
	return &vibe.PlaybackStateV2{CurrentPlaylistItem: &vibe.PlaylistItem{Title: "current track"}}, nil
}

func (f *roomStreamFixture) GetRoomPresence(context.Context, string, time.Duration) (*vibe.RoomPresence, error) {
	return &vibe.RoomPresence{}, nil
}

type roomStreamCase struct {
	name    string
	query   string
	replay  bool
	full    bool
	members bool
	signals int
	invalid bool
}

func TestRoomEventsV3Selection(t *testing.T) {
	tests := []roomStreamCase{
		{name: "default snapshot and item events", full: true, members: true},
		{name: "full replay without members", query: "playlist=full&members=false", full: true, replay: true},
		{name: "paged queue", query: "playlist=changes&members=false", signals: 6},
		{name: "paged replay with members", query: "playlist=changes", replay: true, signals: 5, members: true},
		{name: "playback only", query: "playlist=none&members=false"},
		{name: "playback replay", query: "playlist=none&members=true", replay: true, members: true},
		{name: "unknown playlist selection", query: "playlist=other", invalid: true},
		{name: "invalid members flag", query: "members=sometimes", invalid: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			queue, err := json.Marshal([]vibe.PlaylistItem{{Title: "bulk update"}})
			if err != nil {
				t.Fatal(err)
			}
			item, err := json.Marshal(vibe.PlaylistItem{Title: "single update"})
			if err != nil {
				t.Fatal(err)
			}
			members, err := json.Marshal(vibe.RoomPresence{Members: []vibe.RoomMember{{Name: "member name"}}})
			if err != nil {
				t.Fatal(err)
			}
			count, err := json.Marshal(3)
			if err != nil {
				t.Fatal(err)
			}
			changed, err := json.Marshal(true)
			if err != nil {
				t.Fatal(err)
			}
			events := []vibe.RoomEventV3{
				{ID: "1701-0", Type: vibe.PlaylistItemsUpdate, Payload: queue},
				{ID: "1702-0", Type: vibe.PlaylistItemsUpdate, Payload: queue, Compact: &vibe.RoomEventV3Payload{Type: vibe.PlaylistItemUpdated, Payload: item}},
				{ID: "1703-0", Type: vibe.PlaylistItemAdded, Payload: item},
				{ID: "1704-0", Type: vibe.PlaylistItemRemoved, Payload: item},
				{ID: "1705-0", Type: vibe.UsersUpdate, Payload: count},
				{ID: "1706-0", Type: vibe.MembersUpdate, Payload: members},
				{ID: "1707-0", Type: vibe.PlaylistChanged, Payload: changed},
			}
			f := &roomStreamFixture{snapshot: !tt.replay, events: make(chan []byte, len(events))}
			for _, event := range events {
				event.Version = 3
				data, marshalErr := json.Marshal(event)
				if marshalErr != nil {
					t.Fatal(marshalErr)
				}
				f.events <- data
			}
			close(f.events)
			req := httptest.NewRequest(http.MethodGet, "/api/v3/rooms/room/events?"+tt.query, nil)
			req = mux.SetURLVars(req, map[string]string{"id": "room"})
			rec := httptest.NewRecorder()
			RoomEventsV3(f, f).ServeHTTP(rec, req)
			if tt.invalid {
				if rec.Code != http.StatusBadRequest || f.queueReads != 0 {
					t.Fatalf("invalid selection returned %d with %d reads", rec.Code, f.queueReads)
				}
				return
			}
			body := rec.Body.String()
			if rec.Code != http.StatusOK || !rec.Flushed || !strings.Contains(body, "event: users_update\ndata: 3") {
				t.Fatalf("missing listener count in stream: %s", body)
			}
			if strings.Contains(body, "current track") == tt.replay || strings.Contains(body, "member name") != tt.members {
				t.Fatalf("unexpected playback or member delivery: %s", body)
			}
			if (f.queueReads > 0) != tt.full || strings.Contains(body, "queued track") != tt.full ||
				strings.Contains(body, "bulk update") != tt.full || strings.Contains(body, "single update") != tt.full ||
				strings.Count(body, "event: playlist_changed\ndata: true\n\n") != tt.signals {
				t.Fatalf("unexpected queue delivery with %d reads: %s", f.queueReads, body)
			}
			for _, event := range events {
				if !strings.Contains(body, "id: "+event.ID+"\nevent: event_cursor\n") {
					t.Fatalf("missing cursor for %s", event.Type)
				}
			}
		})
	}
}
