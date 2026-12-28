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

const ListenerOkHTTP ListenerClient = "okhttp"

type ListenerDevice string

const DeviceUnknown ListenerDevice = "unknown"
const DeviceIOS ListenerDevice = "ios"
const DeviceAndroid ListenerDevice = "android"
const DeviceAndroidTV ListenerDevice = "android-tv"
const DeviceTizen ListenerDevice = "tizen"
const DeviceMacOS ListenerDevice = "macos"
const DeviceWindows ListenerDevice = "windows"
const DeviceLinux ListenerDevice = "linux"
const DeviceChromeOS ListenerDevice = "chromeos"

type ListenerConnection struct {
	Client ListenerClient
	Device ListenerDevice
}

// ClassifyListener uses the authenticated transport first. Browser and device
// hints are estimates for display only and must never grant permissions.
func ClassifyListener(session SessionPayload, agent string) ListenerConnection {
	connection := ListenerConnection{Client: ListenerUnknown, Device: DeviceUnknown}
	if session.AuthType == "cast" {
		connection.Client = ListenerCast
		return connection
	}
	if session.MCP {
		connection.Client = ListenerMCP
		return connection
	}
	ua := strings.ToLower(agent)
	switch {
	case strings.Contains(ua, "tizen"):
		connection.Device = DeviceTizen
	case strings.Contains(ua, "android tv"), strings.Contains(ua, "androidtv"), strings.Contains(ua, "google tv"):
		connection.Device = DeviceAndroidTV
	case strings.Contains(ua, "android"):
		connection.Device = DeviceAndroid
	case strings.Contains(ua, "iphone"), strings.Contains(ua, "ipad"), strings.Contains(ua, "ipod"):
		connection.Device = DeviceIOS
	case strings.Contains(ua, "windows nt"):
		connection.Device = DeviceWindows
	case strings.Contains(ua, "macintosh"):
		connection.Device = DeviceMacOS
	case strings.Contains(ua, "cros "):
		connection.Device = DeviceChromeOS
	case strings.Contains(ua, "linux"):
		connection.Device = DeviceLinux
	}
	switch {
	case session.Embed:
		connection.Client = ListenerEmbed
	case strings.Contains(ua, "zoffdesktop/"):
		connection.Client = ListenerDesktop
	case strings.Contains(ua, "zofftv/"), strings.HasPrefix(ua, "me.zoff.tv/"), connection.Device == DeviceTizen, connection.Device == DeviceAndroidTV:
		connection.Client = ListenerTV
	case strings.Contains(ua, "zoffmobile/"), strings.HasPrefix(ua, "me.zoff.mobile/"):
		connection.Client = ListenerMobile
	case strings.HasPrefix(ua, "zoff") && strings.Contains(ua, "cfnetwork/"):
		connection.Client = ListenerMobile
		connection.Device = DeviceIOS
	case strings.HasPrefix(ua, "okhttp/"):
		connection.Client = ListenerOkHTTP
	case strings.HasPrefix(ua, "mozilla/"):
		connection.Client = ListenerWeb
	}
	return connection
}

type AdminListener struct {
	Device   ListenerDevice `json:"device"`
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
