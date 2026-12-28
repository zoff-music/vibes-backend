package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gorilla/mux"
	"github.com/zoff-music/vibes-backend/server/internal/helper"
	"github.com/zoff-music/vibes-backend/vibe"
)

type remoteEventStream struct {
	messages  chan []byte
	destroyed bool
}

func (s *remoteEventStream) Subscribe(_ context.Context, topic string) (*vibe.SubscriptionContainer, error) {
	if topic != "remote:device" {
		return nil, fmt.Errorf("error unexpected test subscription")
	}
	return &vibe.SubscriptionContainer{Subscription: s}, nil
}

func (s *remoteEventStream) Listen() chan []byte {
	return s.messages
}

func (s *remoteEventStream) Destroy() {
	s.destroyed = true
}

type remoteEventFetcher struct{}

func (f *remoteEventFetcher) GetRemoteControlV2(_ context.Context, id string) (*vibe.RemoteControlV2, error) {
	return &vibe.RemoteControlV2{ID: id, OwnerUserID: "owner"}, nil
}

type remoteEventWriter struct {
	*httptest.ResponseRecorder
	failAt, writes, flushes int
}

func (w *remoteEventWriter) Write(data []byte) (int, error) {
	w.writes++
	if w.writes == w.failAt {
		return 0, fmt.Errorf("error writing event to disconnected client")
	}
	n, err := w.ResponseRecorder.Write(data)
	if err != nil {
		return n, fmt.Errorf("error recording remote event: %w", err)
	}
	return n, nil
}

func (w *remoteEventWriter) Flush() {
	w.flushes++
	w.ResponseRecorder.Flush()
}

func TestRemoteEventsV2Disconnect(t *testing.T) {
	type streamTest struct {
		name                    string
		failAt, writes, flushes int
	}
	tests := []streamTest{
		{"initial write failed", 1, 1, 0},
		{"first update failed", 2, 2, 1},
		{"subscription ended", 0, 3, 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stream := &remoteEventStream{messages: make(chan []byte, 2)}
			payload, err := json.Marshal(vibe.RemoteEventRecord{
				Version: 2, Event: vibe.RemoteEventV2{Type: vibe.RemoteStateUpdate, RoomID: "music"},
			})
			if err != nil {
				t.Fatal(err)
			}
			stream.messages <- payload
			stream.messages <- payload
			close(stream.messages)

			session := vibe.SessionPayload{UserID: "owner", AuthType: "cookie"}
			ctx := context.WithValue(t.Context(), helper.SessionKey, session)
			req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/v2/remotes/device/events", nil)
			req = mux.SetURLVars(req, map[string]string{"id": "device"})
			w := &remoteEventWriter{ResponseRecorder: httptest.NewRecorder(), failAt: tt.failAt}
			handler := RemoteEventsV2(stream, &remoteEventFetcher{})
			handler(w, req)
			if w.writes != tt.writes || w.flushes != tt.flushes || !stream.destroyed {
				t.Fatalf("writes=%d flushes=%d destroyed=%t", w.writes, w.flushes, stream.destroyed)
			}
		})
	}
}
