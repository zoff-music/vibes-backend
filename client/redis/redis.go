package redis

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/gomodule/redigo/redis"
	"github.com/zoff-music/vibes-backend/config"
	"github.com/zoff-music/vibes-backend/monitoring/tracing"
)

type Client struct {
	Prefix string
	Redis  *redis.Pool
	events *eventStreams
}

func (c *Client) Init(ctx context.Context, cfg *config.Config) error {
	span, ctx := tracing.StartSpanFromContext(ctx, "Init")
	defer span.End()

	c.Prefix = redisPrefix
	c.Redis = &redis.Pool{
		MaxIdle:   80,
		MaxActive: 1200,
		Dial: func() (redis.Conn, error) {
			connection, err := redis.DialURL(
				cfg.RedisURL,
				redis.DialConnectTimeout(5*time.Second),
				redis.DialReadTimeout(5*time.Second),
				redis.DialWriteTimeout(5*time.Second),
			)
			if err != nil {
				return nil, fmt.Errorf("error dialing redis in Init: %w", err)
			}

			return connection, nil
		},
		TestOnBorrow: func(connection redis.Conn, lastUsed time.Time) error {
			if time.Since(lastUsed) < time.Minute {
				return nil
			}

			_, err := connection.Do("PING")
			if err != nil {
				return fmt.Errorf("error pinging redis connection: %w", err)
			}
			return nil
		},
	}

	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	connection, err := c.Redis.GetContext(cctx)
	if err != nil {
		closeErr := c.Redis.Close()
		if closeErr != nil {
			return fmt.Errorf("error getting redis connection: %w, error closing redis pool: %w", err, closeErr)
		}
		return fmt.Errorf("error getting redis connection: %w", err)
	}
	defer closeConnection(connection)

	_, err = redis.DoContext(connection, cctx, "PING")
	if err != nil {
		closeErr := c.Redis.Close()
		if closeErr != nil {
			return fmt.Errorf("error pinging redis: %w, error closing redis pool: %w", err, closeErr)
		}
		return fmt.Errorf("error pinging redis: %w", err)
	}
	c.events = &eventStreams{
		prefix:    c.Prefix,
		pool:      c.Redis,
		maxEvents: cfg.RoomEventReplayMaxEvents,
		maxAge:    cfg.RoomEventReplayMaxAge,
	}

	return nil
}

func (c *Client) Close() error {
	if c.Redis == nil {
		return nil
	}

	err := c.Redis.Close()
	if err != nil {
		return fmt.Errorf("error closing redis pool: %w", err)
	}

	return nil
}

func (c *Client) getKeyWithPrefix(key string) string {
	result := fmt.Sprintf("%s:%s", c.Prefix, key)
	return result
}

const redisPrefix = "vibes"

func closeConnection(connection redis.Conn) {
	err := connection.Close()
	if err != nil {
		log.Printf("error releasing Redis connection: %v", err)
	}
}

// Check the cache and elect at most one provider lookup in a single round trip.
// Only forced metadata checks discard a previously verified value.
const claimCacheFillScript = `
if ARGV[1] == '1' then redis.call('DEL', KEYS[1]) end
local cached = redis.call('GET', KEYS[1])
if cached then return {cached, ''} end
if redis.call('SET', KEYS[2], ARGV[2], 'NX', 'PX', 60000) then
 return {'', ARGV[2]}
end
return {'', ''}
`
