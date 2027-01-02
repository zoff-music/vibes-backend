package redis

import (
	"testing"

	"github.com/zoff-music/vibes-backend/vibe"
)

func TestReplayAfterQueueChanges(t *testing.T) {
	type testCase struct {
		name     string
		changes  int
		snapshot bool
	}
	tests := []testCase{
		{name: "resume from retained cursor", changes: 1},
		{name: "rebuild after missing a change", changes: 3, snapshot: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := redisFixture(t)
			ctx := t.Context()
			err := c.NotifyRoomUpdateV3(ctx, "r", vibe.RoomEventV3{Type: vibe.PlaybackUpdate})
			if err != nil {
				t.Fatal(err)
			}
			cursor, err := c.PrepareReplay(ctx, roomTopicName("r"), "")
			if err != nil {
				t.Fatal(err)
			}
			var events []vibe.RoomEventV3
			for range tt.changes {
				events = append(events, vibe.RoomEventV3{Type: vibe.PlaylistChanged})
			}
			err = c.NotifyRoomUpdatesV3(ctx, "r", events)
			if err != nil {
				t.Fatal(err)
			}
			replay, err := c.PrepareReplay(ctx, roomTopicName("r"), cursor.AfterID)
			if err != nil {
				t.Fatal(err)
			}
			if replay.RequiresSnapshot != tt.snapshot {
				t.Fatalf("snapshot = %v, want %v", replay.RequiresSnapshot, tt.snapshot)
			}
		})
	}
}
