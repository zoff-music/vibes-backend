package vibe

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

type ListenerUsagePoint struct {
	Window    string    `json:"window"`
	Timestamp time.Time `json:"timestamp"`
	Listeners int       `json:"listeners"`
}

type AdminListenerUsage struct {
	RoomPoints  []RoomListenerUsagePoint `json:"roomPoints"`
	Points      []ListenerUsagePoint     `json:"points"`
	GeneratedAt time.Time                `json:"generatedAt"`
}

// MarshalJSON preserves empty collections in the public JSON contract.
func (v AdminListenerUsage) MarshalJSON() ([]byte, error) {
	type payload AdminListenerUsage
	result := payload(v)

	if result.RoomPoints == nil {
		result.RoomPoints = make([]RoomListenerUsagePoint, 0)
	}

	if result.Points == nil {
		result.Points = make([]ListenerUsagePoint, 0)
	}

	body, err := json.Marshal(result)
	if err != nil {
		return nil, fmt.Errorf("error marshaling AdminListenerUsage: %w", err)
	}

	return body, nil
}

type RoomListenerUsagePoint struct {
	RoomName string `json:"roomName,omitempty"`
	ListenerUsagePoint
	RoomType RoomType `json:"roomType,omitempty"`
	RoomID   string   `json:"roomId"`
}

type CachedAdminListenerUsage struct {
	Usage AdminListenerUsage
	Found bool
}

func (u *CachedAdminListenerUsage) IsEmpty() bool {
	return !u.Found
}

type ListenerUsageCreator interface {
	CreateListenerUsage(ctx context.Context) error
}

type AdminListenerUsageLister interface {
	ListAdminRoomListenerUsage(ctx context.Context) ([]RoomListenerUsagePoint, error)
	ListAdminListenerUsage(ctx context.Context) ([]ListenerUsagePoint, error)
}

type CachedAdminListenerUsageFetcher interface {
	GetCachedAdminListenerUsage(ctx context.Context) (*CachedAdminListenerUsage, error)
}

type CachedAdminListenerUsageCreator interface {
	CacheAdminListenerUsage(ctx context.Context, usage AdminListenerUsage) error
}

type CachedAdminListenerUsageFetcherCreator interface {
	CachedAdminListenerUsageFetcher
	CachedAdminListenerUsageCreator
}

type ListenerClient string

const ListenerUnknown ListenerClient = "unknown"
const ListenerCast ListenerClient = "cast"
const ListenerMCP ListenerClient = "mcp"
const ListenerDesktop ListenerClient = "desktop"
const ListenerMobile ListenerClient = "mobile"
const ListenerWeb ListenerClient = "web"
const ListenerTV ListenerClient = "tv"
const ListenerEmbed ListenerClient = "embed"

// ListenerClientForStream is display metadata only. Reserved clients require a signed session.
func ListenerClientForStream(session SessionPayload, reported string, agent string) ListenerClient {
	switch {
	case session.AuthType == "cast":
		return ListenerCast
	case session.MCP:
		return ListenerMCP
	}
	switch client := ListenerClient(reported); client {
	case ListenerWeb, ListenerMobile, ListenerDesktop, ListenerTV, ListenerEmbed:
		return client
	}
	switch {
	case strings.Contains(agent, "ZoffDesktop/"):
		return ListenerDesktop
	case strings.Contains(agent, "ZoffMobile/"):
		return ListenerMobile
	case strings.Contains(agent, "ZoffTV/"):
		return ListenerTV
	default:
		return ListenerUnknown
	}
}

type ListenerClientCacher interface {
	CacheListenerClient(ctx context.Context, roomID, userID string, client ListenerClient) error
}

type ListenerClientFetcher interface {
	LoadListenerClients(ctx context.Context, entries []AdminListener) error
}

type AdminListener struct {
	UserID   string         `json:"-"`
	Client   ListenerClient `json:"client"`
	Name     string         `json:"name"`
	RoomName string         `json:"roomName"`
	RoomID   string         `json:"roomId"`
}

type AdminListenerPage struct {
	Entries []AdminListener `json:"entries"`
	From    int             `json:"from"`
	To      int             `json:"to"`
	Count   int             `json:"count"`
	Total   int             `json:"total"`
}

type AdminListenerLister interface {
	ListAdminListeners(ctx context.Context, from, to int) (*AdminListenerPage, error)
}
