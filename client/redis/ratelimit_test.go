package redis

import (
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zoff-music/vibes-backend/vibe"
)

func TestConcurrentRateLimits(t *testing.T) {
	type testCase struct {
		name          string
		limit         int
		ipLimit       int
		separateUsers bool
		want          int32
	}
	tests := []testCase{
		{name: "one request at a time", limit: 1, ipLimit: 10, want: 1},
		{name: "multiple requests per identity", limit: 5, ipLimit: 10, want: 5},
		{name: "multiple users sharing one address", limit: 1, ipLimit: 7, separateUsers: true, want: 7},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := redisFixture(t)
			var accepted atomic.Int32
			var workers sync.WaitGroup
			for i := range 32 {
				workers.Go(func() {
					identity := "user"
					if tt.separateUsers {
						identity = strconv.Itoa(i)
					}
					result, err := c.CheckRateLimit(t.Context(), vibe.RateLimitRequest{
						RouteName: "room", IdentityHash: identity, IPIdentityHash: "ip",
						Limit: tt.limit, IPLimit: tt.ipLimit, Rate: time.Minute,
					})
					if err != nil {
						t.Error(err)
						return
					}
					if result.Allowed {
						accepted.Add(1)
					}
				})
			}
			workers.Wait()
			if accepted.Load() != tt.want {
				t.Fatalf("accepted %d, want %d", accepted.Load(), tt.want)
			}
		})
	}
}
