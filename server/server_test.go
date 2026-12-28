package server

import (
	"os"
	"strings"
	"testing"

	"github.com/zoff-music/vibes-backend/config"
	"github.com/zoff-music/vibes-backend/vibe"
)

func TestStartupCleanup(t *testing.T) {
	databaseURL := os.Getenv("VIBES_TEST_DATABASE_URL")
	redisURL := os.Getenv("VIBES_TEST_REDIS_URL")
	if databaseURL == "" || redisURL == "" {
		t.Skip("Postgres and Redis integration URLs are required")
	}
	type startupTest struct {
		name        string
		youtubeKey  string
		wantFailure string
	}
	tests := []startupTest{
		{name: "first provider failed", wantFailure: "initializing youtube client"},
		{name: "later provider failed", youtubeKey: "fixture", wantFailure: "initializing JEV client"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := t.Context()
			cfg := config.Config{
				DatabaseURL: databaseURL, DatabaseMaxConns: 2, DatabaseMaxIdleConns: 1,
				RedisURL: redisURL, YouTubeAPIKey: tt.youtubeKey, YouTubeEndpoint: "https://example.invalid",
			}
			s := Server{}
			err := s.Create(ctx, &cfg)
			if err == nil || !strings.Contains(err.Error(), tt.wantFailure) {
				t.Fatalf("unexpected startup result: %v", err)
			}
			if s.DB == nil || s.Redis == nil {
				t.Fatal("startup never initialized both clients")
			}
			_, err = s.DB.RoomExists(ctx, "startup-test")
			if err == nil {
				t.Error("database remained open after startup failure")
			}
			_, err = s.Redis.GetCachedStatsV2(ctx, vibe.RoomTypeMusic)
			if err == nil {
				t.Error("Redis pool remained open after startup failure")
			}
		})
	}
}
