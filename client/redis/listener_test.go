package redis

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/gomodule/redigo/redis"
	"github.com/google/uuid"
	"github.com/zoff-music/vibes-backend/vibe"
)

func TestListenerClients(t *testing.T) {
	url := os.Getenv("VIBES_TEST_REDIS_URL")
	if url == "" {
		t.Skip("VIBES_TEST_REDIS_URL is required for Redis integration tests")
	}
	pool := &redis.Pool{Dial: func() (redis.Conn, error) {
		conn, err := redis.DialURL(url)
		if err != nil {
			return nil, fmt.Errorf("error dialing test redis: %w", err)
		}
		return conn, nil
	}}
	defer pool.Close()
	c := Client{Redis: pool, Prefix: uuid.NewString()}
	ctx := context.Background()
	type clientTest struct {
		room     string
		expected vibe.ListenerClient
	}
	tests := []clientTest{{"room", vibe.ListenerMobile}, {"other", vibe.ListenerUnknown}}
	for _, tt := range tests {
		t.Run(tt.room, func(t *testing.T) {
			err := c.CacheListenerClient(ctx, "room", "user", vibe.ListenerMobile)
			if err != nil {
				t.Fatal(err)
			}
			entries := []vibe.AdminListener{{RoomID: tt.room, UserID: "user", Client: vibe.ListenerUnknown}, {RoomID: "room", UserID: "receiver", Client: vibe.ListenerCast}}
			err = c.LoadListenerClients(ctx, entries)
			if err != nil {
				t.Fatal(err)
			}
			if entries[0].Client != tt.expected || entries[1].Client != vibe.ListenerCast {
				t.Fatalf("unexpected clients: %+v", entries)
			}
		})
	}
}
