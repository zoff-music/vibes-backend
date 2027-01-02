// Package config handles environment variables.
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
	"github.com/kelseyhightower/envconfig"
	"github.com/zoff-music/vibes-backend/internalerror"
)

// Config contains environment variables.
type Config struct {
	Debug                  bool   `envconfig:"DEBUG" default:"false"`
	PlausibleEndpoint      string `envconfig:"PLAUSIBLE_ENDPOINT" default:"https://analytics.zoff.me/api/event"`
	PlausibleDomain        string `envconfig:"PLAUSIBLE_DOMAIN" default:"zoff.me"`
	DocumentationDirectory string `envconfig:"DOCUMENTATION_DIRECTORY" default:"./static/swagger"`

	Port                string        `envconfig:"PORT" default:"8080"`
	InternalPort        string        `envconfig:"INTERNAL_PORT" default:"8081"`
	OtelEndpoint        string        `envconfig:"OTEL_ENDPOINT" default:"alloy.monitoring.svc.cluster.local:4317"`
	OtelServiceName     string        `envconfig:"OTEL_SERVICE_NAME" default:"vibes-backend"`
	OtelResourceAttrs   string        `envconfig:"OTEL_RESOURCE_ATTRIBUTES" default:""`
	OtelSamplerParam    float64       `envconfig:"OTEL_SAMPLER_PARAM" default:"1"`
	OtelExporterTimeout time.Duration `envconfig:"OTEL_EXPORTER_TIMEOUT" default:"1s"`
	OtelBatchInterval   time.Duration `envconfig:"OTEL_BATCH_INTERVAL" default:"5s"`
	OtelBatchSize       int           `envconfig:"OTEL_BATCH_SIZE" default:"512"`

	DatabaseURL              string        `envconfig:"DATABASE_URL" required:"true"`
	DatabaseMaxConns         int           `envconfig:"DATABASE_MAX_CONNECTIONS" default:"10"`
	DatabaseMaxIdleConns     int           `envconfig:"DATABASE_MAX_IDLE_CONNECTIONS"`
	DatabaseMaxIdleTime      time.Duration `envconfig:"DATABASE_MAX_IDLE_TIME" default:"5m"`
	DatabaseMaxLifetime      time.Duration `envconfig:"DATABASE_MAX_LIFETIME" default:"30m"`
	RedisURL                 string        `envconfig:"REDIS_URL" required:"true"`
	RateLimitEnabled         bool          `envconfig:"RATE_LIMIT_ENABLED" default:"false"`
	RequestBodyMaxBytes      int           `envconfig:"REQUEST_BODY_MAX_BYTES" default:"8388608"`
	RoomEventReplayMaxEvents int           `envconfig:"ROOM_EVENT_REPLAY_MAX_EVENTS" default:"100"`
	RoomEventReplayMaxAge    time.Duration `envconfig:"ROOM_EVENT_REPLAY_MAX_AGE" default:"15m"`
	MaxNameLength            int           `envconfig:"MAX_NAME_LENGTH" default:"100"`
	MaxQueueLength           int           `envconfig:"MAX_QUEUE_LENGTH" default:"200"`
	RoomNameReservationTTL   time.Duration `envconfig:"ROOM_NAME_RESERVATION_TTL" default:"2m"`
	YouTubeAPIKey            string        `envconfig:"YOUTUBE_API_KEY" default:""`
	YouTubeEndpoint          string        `envconfig:"YOUTUBE_ENDPOINT" default:"https://www.googleapis.com/youtube/v3"`
	YouTubeClientID          string        `envconfig:"YOUTUBE_CLIENT_ID" default:""`
	YouTubeClientSecret      string        `envconfig:"YOUTUBE_CLIENT_SECRET" default:""`
	YouTubeRedirectURI       string        `envconfig:"YOUTUBE_REDIRECT_URI" default:"https://localhost/api/v1/callbacks/youtube"`

	// SoundCloud configuration
	SoundCloudEndpoint     string `envconfig:"SOUNDCLOUD_ENDPOINT" default:"https://api.soundcloud.com"`
	SoundCloudClientID     string `envconfig:"SOUNDCLOUD_CLIENT_ID" default:""`
	SoundCloudClientSecret string `envconfig:"SOUNDCLOUD_CLIENT_SECRET" default:""`
	SoundCloudRedirectURI  string `envconfig:"SOUNDCLOUD_REDIRECT_URI" default:"https://localhost/api/v1/callbacks/soundcloud"`

	// AI configuration
	PlaylistGenerationModel                string `envconfig:"PLAYLIST_GENERATION_MODEL" default:"gemini-3.8-flash"`
	ModerationModel                        string `envconfig:"MODERATION_MODEL" default:"jev-latest"`
	GeneratedPlaylistItemCount             int    `envconfig:"GENERATED_PLAYLIST_ITEM_COUNT" default:"80"`
	GeneratedPlaylistSelectedItemCount     int    `envconfig:"GENERATED_PLAYLIST_SELECTED_ITEM_COUNT" default:"30"`
	RoomGenerationMaxAttempts              int    `envconfig:"ROOM_GENERATION_MAX_ATTEMPTS" default:"5"`
	RoomGenerationMaxDailyCount            int    `envconfig:"ROOM_GENERATION_MAX_DAILY_COUNT" default:"2"`
	RoomGenerationMaxExistingPlaylistItems int    `envconfig:"ROOM_GENERATION_MAX_EXISTING_PLAYLIST_ITEMS" default:"59"`

	// JEV configuration
	JEVAPIKey              string  `envconfig:"JEV_API_KEY" default:""`
	JEVEndpoint            string  `envconfig:"JEV_ENDPOINT" default:"https://api.typesafe.ai/v1"`
	JEVModerationThreshold float64 `envconfig:"JEV_MODERATION_THRESHOLD" default:"90"`

	// Gemini configuration
	GeminiAPIKey   string `envconfig:"GEMINI_API_KEY" default:""`
	GeminiEndpoint string `envconfig:"GEMINI_ENDPOINT" default:"https://generativelanguage.googleapis.com/v1beta/openai"`

	// User session settings
	UserInactivityTimeout time.Duration `envconfig:"USER_INACTIVITY_TIMEOUT" default:"30m"`
	SessionCookieMaxAge   time.Duration `envconfig:"SESSION_COOKIE_MAX_AGE" default:"87600h"`
	CookieSecret          string        `envconfig:"COOKIE_SECRET" required:"true"`
	AdminPasswordPepper   string        `envconfig:"ADMIN_PASSWORD_PEPPER" default:""`
	EmbedBasePath         string        `envconfig:"EMBED_BASE_PATH" default:"/embed"`
	RemotePairingTTL      time.Duration `envconfig:"REMOTE_PAIRING_TTL" default:"5m"`

	// Cast auth
	CastTokenSecret string `envconfig:"CAST_TOKEN_SECRET" default:""`

	// CORS
	CORSAllowedOrigins string `envconfig:"CORS_ALLOWED_ORIGINS" default:""`
}

// EnabledProviders returns the music providers configured for use.
func (c *Config) EnabledProviders() []string {
	providers := []string{}

	if c.YouTubeAPIKey != "" {
		providers = append(providers, "youtube")
	}
	if c.SoundCloudClientID != "" {
		providers = append(providers, "soundcloud")
	}

	return providers
}

// LoadConfig reads environment variables and populates Config.
func LoadConfig() (*Config, error) {
	// Both files are optional. Existing process variables take precedence.
	for _, path := range []string{".env", "../.env"} {
		err := godotenv.Load(path)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return nil, internalerror.ErrEnvironmentFile{
				Path: path,
				Err:  fmt.Errorf("error loading environment in LoadConfig: %w", err),
			}
		}
	}

	var c Config

	err := envconfig.Process("", &c)
	if err != nil {
		return nil, fmt.Errorf("error processing env: %w", err)
	}

	// Retain the previous deployment variable until deployments have migrated.
	_, configured := os.LookupEnv("ROOM_GENERATION_MAX_EXISTING_PLAYLIST_ITEMS")
	legacyLimit, legacyConfigured := os.LookupEnv("ROOM_GENERATION_MAX_EXISTING_SONGS")
	if !configured && legacyConfigured {
		limit, parseErr := strconv.Atoi(legacyLimit)
		if parseErr != nil {
			return nil, fmt.Errorf("error parsing legacy room generation limit: %w", parseErr)
		}

		c.RoomGenerationMaxExistingPlaylistItems = limit
	}

	_, itemCountConfigured := os.LookupEnv("GENERATED_PLAYLIST_ITEM_COUNT")
	legacyItemCount, legacyItemCountConfigured := os.LookupEnv("GENERATED_PLAYLIST_TRACK_COUNT")
	if !itemCountConfigured && legacyItemCountConfigured {
		count, parseErr := strconv.Atoi(legacyItemCount)
		if parseErr != nil {
			return nil, fmt.Errorf("error parsing legacy generated playlist item count: %w", parseErr)
		}

		c.GeneratedPlaylistItemCount = count
	}

	_, selectedCountConfigured := os.LookupEnv("GENERATED_PLAYLIST_SELECTED_ITEM_COUNT")
	legacySelectedCount, legacySelectedCountConfigured := os.LookupEnv("GENERATED_PLAYLIST_SELECTED_TRACK_COUNT")
	if !selectedCountConfigured && legacySelectedCountConfigured {
		count, parseErr := strconv.Atoi(legacySelectedCount)
		if parseErr != nil {
			return nil, fmt.Errorf("error parsing legacy selected playlist item count: %w", parseErr)
		}

		c.GeneratedPlaylistSelectedItemCount = count
	}

	if len(strings.TrimSpace(c.CookieSecret)) < 32 || c.CookieSecret == "vibes-default-secret-change-me" {
		return nil, fmt.Errorf("error validating cookie secret: configure a random secret of at least 32 bytes")
	}
	if c.CastTokenSecret != "" && len(strings.TrimSpace(c.CastTokenSecret)) < 32 {
		return nil, fmt.Errorf("error validating cast token secret: configure a random secret of at least 32 bytes")
	}
	if c.DatabaseMaxConns < 1 {
		return nil, fmt.Errorf("error validating database maximum connections: must be positive")
	}
	// Keep connections for parallel room, playback and queue reads plus workers.
	// Smaller pools and explicitly configured idle budgets still take precedence.
	_, idleConfigured := os.LookupEnv("DATABASE_MAX_IDLE_CONNECTIONS")
	if !idleConfigured {
		c.DatabaseMaxIdleConns = min(5, c.DatabaseMaxConns)
	}
	if c.DatabaseMaxIdleConns < 0 || c.DatabaseMaxIdleConns > c.DatabaseMaxConns {
		return nil, fmt.Errorf("error validating database idle connections: must be between zero and maximum connections")
	}
	if c.DatabaseMaxIdleTime < 0 {
		return nil, fmt.Errorf("error validating database idle time: must not be negative")
	}
	if c.DatabaseMaxLifetime < 0 {
		return nil, fmt.Errorf("error validating database lifetime: must not be negative")
	}
	if c.RequestBodyMaxBytes < 1 {
		return nil, fmt.Errorf("error validating request body limit: must be greater than zero")
	}
	if c.GeneratedPlaylistItemCount < 1 {
		return nil, fmt.Errorf("error validating generated playlist item count: must be greater than zero")
	}
	if c.GeneratedPlaylistSelectedItemCount < 1 {
		return nil, fmt.Errorf("error validating generated playlist selected item count: must be greater than zero")
	}
	if c.GeneratedPlaylistSelectedItemCount > c.GeneratedPlaylistItemCount {
		return nil, fmt.Errorf(
			"error validating generated playlist selected item count: must not exceed generated playlist item count",
		)
	}
	if c.RoomGenerationMaxAttempts < 1 {
		return nil, fmt.Errorf("error validating room generation max attempts: must be greater than zero")
	}
	if c.RoomGenerationMaxDailyCount < 1 {
		return nil, fmt.Errorf("error validating room generation max daily count: must be greater than zero")
	}
	if c.RoomGenerationMaxExistingPlaylistItems < 0 {
		return nil, fmt.Errorf("error validating room generation max existing playlist items: must not be negative")
	}
	if c.RemotePairingTTL <= 0 {
		return nil, fmt.Errorf("error validating remote pairing ttl: must be greater than zero")
	}
	if c.SessionCookieMaxAge <= 0 {
		return nil, fmt.Errorf("error validating session cookie max age: must be greater than zero")
	}
	if c.RoomEventReplayMaxEvents < 1 {
		return nil, fmt.Errorf("error validating room event replay max events: must be greater than zero")
	}
	if c.RoomEventReplayMaxAge <= 0 {
		return nil, fmt.Errorf("error validating room event replay max age: must be greater than zero")
	}

	return &c, nil
}
