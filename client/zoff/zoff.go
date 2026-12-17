// Package zoff calls the local room API so MCP uses the same middleware,
// permission checks, rate limits and notifications as every other client.
package zoff

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/mux"
	"github.com/zoff-music/vibes-backend/client"
	"github.com/zoff-music/vibes-backend/config"
	"github.com/zoff-music/vibes-backend/internalerror"
	"github.com/zoff-music/vibes-backend/monitoring/tracing"
	"github.com/zoff-music/vibes-backend/vibe"
)

type Client struct {
	Router     *mux.Router
	routes     map[vibe.MCPOperation]string
	Endpoint   string
	HTTPClient client.HTTPClient
}

func (c *Client) Init(ctx context.Context, cfg *config.Config) error {
	span, _ := tracing.StartSpanFromContext(ctx, "Init")
	defer span.End()

	// Use the public router as the single source of API paths and verbs.
	// No route name, method or HTTP destination is supplied by the agent.
	if c.Router == nil {
		return fmt.Errorf("error initializing MCP client: room API router required")
	}
	c.routes = map[vibe.MCPOperation]string{
		vibe.MCPListRooms:        "GetPublicRoomsV3",
		vibe.MCPGetRooms:         "GetRoomsV3",
		vibe.MCPFindRoom:         "ResolveRoom",
		vibe.MCPGetRoom:          "GetRoomV2",
		vibe.MCPCreateRoom:       "CreateRoomV2",
		vibe.MCPAuthenticateRoom: "CreateSessionV2",
		vibe.MCPLogoutRoom:       "DeleteRoomAdminSessionV2",
		vibe.MCPUpdateRoom:       "UpdateRoomSettingsV2",
		vibe.MCPListSongs:        "GetItemsV3",
		vibe.MCPAddSong:          "AddItemV3",
		vibe.MCPAddSongs:         "AddPlaylistV2",
		vibe.MCPAddPlaylist:      "AddPlaylistV2",
		vibe.MCPRemoveSong:       "RemoveItemV3",
		vibe.MCPVoteSong:         "VoteItemV3",
		vibe.MCPGetPlayback:      "GetPlaybackStateV2",
		vibe.MCPUpdatePlayback:   "UpdatePlaybackStateV2",
		vibe.MCPSkipSong:         "SkipPlaylistItem",
	}
	c.Endpoint = "http://" + net.JoinHostPort("127.0.0.1", cfg.Port)
	c.HTTPClient = client.HTTPClient{Client: &http.Client{
		Transport: client.InstrumentedTransport(),
		Timeout:   2 * time.Minute,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return fmt.Errorf("error redirecting a local room API request")
		},
	}}

	return nil
}

func (c *Client) Request(ctx context.Context, session vibe.MCPSession, request vibe.MCPRequest) (json.RawMessage, error) {
	span, ctx := tracing.StartSpanFromContext(ctx, "Request")
	defer span.End()

	if session.Cookie == "" {
		return nil, fmt.Errorf("error requesting room operation without an agent session")
	}

	name := c.routes[request.Operation]
	id := request.RoomID
	query := url.Values{}
	switch request.Operation {
	case vibe.MCPFindRoom:
		query.Set("name", request.Name)
	case vibe.MCPListRooms, vibe.MCPGetRooms, vibe.MCPListSongs:
		query.Set("from", strconv.Itoa(request.From))
		query.Set("to", strconv.Itoa(request.To))
		if request.Operation == vibe.MCPGetRooms {
			query.Set("ids", strings.Join(request.RoomIDs, ","))
		}
		if request.Operation == vibe.MCPListRooms {
			if request.Name != "" {
				query.Set("q", request.Name)
			}
			if request.Live {
				query.Set("live", "true")
			}
			if request.RoomType != "" {
				query.Set("roomType", string(request.RoomType))
			}
		}
	case vibe.MCPVerifyItem, vibe.MCPVerifyPlaylist:
		id = request.SourceID
		switch {
		case request.SourceType == vibe.SourceTypeYouTube && request.Operation == vibe.MCPVerifyPlaylist:
			name = "GetYouTubePlaylistV2"
			query.Set("roomType", string(request.RoomType))
		case request.SourceType == vibe.SourceTypeYouTube:
			name = "GetYouTubeItemV2"
		case request.SourceType == vibe.SourceTypeSoundCloud && request.ProviderURL != "":
			name = "ResolveSoundCloudItemV2"
			if request.Operation == vibe.MCPVerifyPlaylist {
				name = "ResolveSoundCloudPlaylistV2"
			}
			query.Set("url", request.ProviderURL)
		case request.SourceType == vibe.SourceTypeSoundCloud && request.Operation == vibe.MCPVerifyItem:
			name = "GetSoundCloudItemV2"
		}
	}

	route := c.Router.Get(name)
	if name == "" || route == nil {
		return nil, fmt.Errorf("error unsupported room operation in Request")
	}
	path, err := route.URLPath("id", id, "itemId", request.ItemID)
	if err != nil {
		return nil, fmt.Errorf("error building %s path in Request: %w", name, err)
	}
	methods, err := route.GetMethods()
	if err != nil {
		return nil, fmt.Errorf("error getting %s method in Request: %w", name, err)
	}
	var method string
	for _, m := range methods {
		if m == http.MethodOptions {
			continue
		}
		if method != "" {
			return nil, fmt.Errorf("error ambiguous method for %s in Request", name)
		}
		method = m
	}
	if method == "" {
		return nil, fmt.Errorf("error missing method for %s in Request", name)
	}

	if !session.Established && (method != http.MethodGet || request.Operation == vibe.MCPVerifyItem || request.Operation == vibe.MCPVerifyPlaylist) {
		return nil, fmt.Errorf("error requesting a mutation or media lookup without an agent key")
	}

	reqData := client.HTTPRequestData{
		Method:  method,
		URL:     c.Endpoint + path.EscapedPath(),
		Payload: &query,
		Body:    request.Body,
		Headers: map[string]string{
			"Content-Type":    "application/json",
			"Cookie":          session.Cookie,
			"X-Forwarded-For": session.IP,
		},
	}

	body, err := c.HTTPClient.RequestBytes(ctx, reqData)
	// A single list can exceed the local permalink resolver's one-second
	// window. Allow for Redis to expire the counters before retrying this
	// GET once. Never retry writes.
	var status internalerror.HTTPStatusCodeError
	if name == "ResolveSoundCloudItemV2" && method == http.MethodGet &&
		errors.As(err, &status) && status.StatusCode == http.StatusTooManyRequests {
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("error waiting for SoundCloud link resolution in Request: %w", ctx.Err())
		case <-time.After(time.Second + 250*time.Millisecond):
			body, err = c.HTTPClient.RequestBytes(ctx, reqData)
		}
	}
	if err != nil {
		return nil, fmt.Errorf("error performing %s in Request: %w", request.Operation, err)
	}

	return body, nil
}
