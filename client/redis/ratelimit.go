package redis

import (
	"context"
	"fmt"
	"time"

	"github.com/gomodule/redigo/redis"
	"github.com/google/uuid"
	"github.com/zoff-music/vibes-backend/monitoring/tracing"
	"github.com/zoff-music/vibes-backend/vibe"
)

func (c *Client) CheckRateLimit(ctx context.Context, request vibe.RateLimitRequest) (*vibe.RateLimitResult, error) {
	span, ctx := tracing.StartSpanFromContext(ctx, "CheckRateLimit")
	defer span.End()

	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	connection, err := c.Redis.GetContext(cctx)
	if err != nil {
		return nil, fmt.Errorf("error getting redis connection: %w", err)
	}
	defer closeConnection(connection)

	identityKey := c.getKeyWithPrefix(fmt.Sprintf("ratelimit:identity:{%s}:%s", request.IdentityHash, request.RouteName))
	ipKey := c.getKeyWithPrefix(fmt.Sprintf("ratelimit:ip:{%s}:%s", request.IPIdentityHash, request.RouteName))

	allowed, err := redis.Bool(redis.DoContext(
		connection, cctx, "EVAL", checkRateLimitScript, 2, identityKey, ipKey,
		request.Limit, request.IPLimit, max(request.Rate.Milliseconds(), int64(1)), uuid.NewString(),
	))
	if err != nil {
		return nil, fmt.Errorf("error checking redis rate limits in CheckRateLimit: %w", err)
	}
	if !allowed {
		return &vibe.RateLimitResult{RetryAfter: request.Rate}, nil
	}

	return &vibe.RateLimitResult{Allowed: true}, nil
}

// Check both budgets before consuming either. One field per accepted request
// keeps the rolling window and works with counters from older backend pods.
const checkRateLimitScript = `
local limit = tonumber(ARGV[1])
if redis.call('HLEN', KEYS[2]) >= tonumber(ARGV[2]) then return 0 end
if limit == 1 then
    if redis.call('HSETEX', KEYS[1], 'FNX', 'PX', ARGV[3], 'FIELDS', 1, 'request', 1) == 0 then return 0 end
else
    if redis.call('HLEN', KEYS[1]) >= limit then return 0 end
    redis.call('HSETEX', KEYS[1], 'PX', ARGV[3], 'FIELDS', 1, ARGV[4], 1)
end
redis.call('HSETEX', KEYS[2], 'PX', ARGV[3], 'FIELDS', 1, ARGV[4], 1)
return 1
`
