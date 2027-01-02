package redis

import (
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/zoff-music/vibes-backend/config"
)

func redisFixture(t *testing.T) *Client {
	t.Helper()
	url := os.Getenv("VIBES_TEST_REDIS_URL")
	if url == "" {
		t.Skip("VIBES_TEST_REDIS_URL is required for Redis integration tests")
	}
	var c Client
	err := c.Init(t.Context(), &config.Config{
		RedisURL:                 url,
		RoomEventReplayMaxEvents: 2,
		RoomEventReplayMaxAge:    time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	c.Prefix = "test:" + uuid.NewString()
	c.events.prefix = c.Prefix
	t.Cleanup(func() {
		err := c.Close()
		if err != nil {
			t.Error(err)
		}
	})
	return &c
}
