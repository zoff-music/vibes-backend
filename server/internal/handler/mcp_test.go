package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/zoff-music/vibes-backend/internalerror"
	"github.com/zoff-music/vibes-backend/server/internal/helper"
	"github.com/zoff-music/vibes-backend/vibe"
)

type toolRequest struct {
	Version string                `json:"jsonrpc"`
	ID      int                   `json:"id"`
	Method  string                `json:"method"`
	Params  mcp.CallToolParamsRaw `json:"params"`
}

type toolResponse struct {
	Result *mcp.CallToolResult `json:"result"`
}

type toolAPI struct {
	operations []vibe.MCPOperation
	status     int
	roomID     string
}

func (a *toolAPI) Request(ctx context.Context, session vibe.MCPSession, request vibe.MCPRequest) (json.RawMessage, error) {
	a.operations = append(a.operations, request.Operation)
	_, bounded := ctx.Deadline()
	if !bounded || session.Cookie != "private-session" {
		return nil, fmt.Errorf("error missing request deadline or session")
	}
	if a.status != 0 {
		return nil, internalerror.HTTPStatusCodeError{StatusCode: a.status, Message: "private-provider-diagnostic"}
	}
	room := vibe.RoomV2{
		ID: a.roomID, Name: "Music", UserID: "private-user", HostID: "private-user", Mode: vibe.RoomModeHost,
		RoomType: vibe.RoomTypeMusic, Settings: vibe.RoomSettingsV2{EnabledSources: []string{vibe.SourceTypeYouTube}},
	}
	var data []byte
	var err error
	switch request.Operation {
	case vibe.MCPGetRoom:
		data, err = json.Marshal(room)
	case vibe.MCPVerifyItem:
		data, err = json.Marshal(vibe.ProviderItem{ID: request.SourceID, Source: request.SourceType, DurationSeconds: 123})
	case vibe.MCPAddSong:
		var item vibe.AddPlaylistItemRequest
		err = json.Unmarshal(request.Body, &item)
		if err != nil {
			return nil, fmt.Errorf("error decoding add request: %w", err)
		}
		if item.Duration != 123 || item.SourceID != "abcDEFG1234" || item.SourceType != vibe.SourceTypeYouTube {
			return nil, fmt.Errorf("error missing verified metadata")
		}
		data, err = json.Marshal(vibe.AddPlaylistItemResult{})
	default:
		return nil, fmt.Errorf("error unexpected tool operation: %s", request.Operation)
	}
	if err != nil {
		return nil, fmt.Errorf("error encoding test data: %w", err)
	}
	return data, nil
}

type toolCache struct {
	empty bool
}

func (c *toolCache) GetCachedProviderItems(_ context.Context, keys []vibe.CachedProviderItemKey) (map[vibe.CachedProviderItemKey]vibe.ProviderMetadata, error) {
	items := make(map[vibe.CachedProviderItemKey]vibe.ProviderMetadata)
	if c.empty {
		return items, nil
	}
	for _, key := range keys {
		items[key] = vibe.ProviderMetadata{Item: vibe.ProviderItem{ID: key.ID, Source: key.Provider, DurationSeconds: 123}}
	}
	return items, nil
}

func TestMCPToolRequests(t *testing.T) {
	type toolTest struct {
		name           string
		operation      vibe.MCPOperation
		args           vibe.MCPArguments
		key, cacheMiss bool
		headerRoom     string
		status         int
		message        string
		calls          []vibe.MCPOperation
	}
	room := vibe.MCPArguments{RoomID: "music"}
	song := vibe.MCPArguments{RoomID: "music", SourceType: vibe.SourceTypeYouTube, SourceID: "abcDEFG1234"}
	read := []vibe.MCPOperation{vibe.MCPGetRoom}
	tests := []toolTest{
		{name: "public room without private identity", operation: vibe.MCPGetRoom, args: room, calls: read},
		{name: "missing required ID", operation: vibe.MCPGetRoom, message: "Invalid arguments"},
		{name: "untrusted input", operation: vibe.MCPGetRoom, args: vibe.MCPArguments{RoomID: "music", Password: "private-password"}, message: "Invalid arguments"},
		{name: "write without credentials", operation: vibe.MCPAddSong, args: song, message: "/settings/agents"},
		{name: "room password scoped to another room", operation: vibe.MCPAuthenticateRoom, args: room, headerRoom: "other", key: true, message: "must match"},
		{name: "denied by room", operation: vibe.MCPGetRoom, args: room, status: http.StatusForbidden, message: "Permission denied", calls: read},
		{name: "rate limited", operation: vibe.MCPGetRoom, args: room, status: http.StatusTooManyRequests, message: "Rate limited", calls: read},
		{name: "provider failure", operation: vibe.MCPGetRoom, args: room, status: http.StatusBadGateway, message: "unavailable", calls: read},
		{name: "verified cached item", operation: vibe.MCPAddSong, args: song, key: true, calls: []vibe.MCPOperation{vibe.MCPGetRoom, vibe.MCPAddSong}},
		{name: "verified after cache eviction", operation: vibe.MCPAddSong, args: song, key: true, cacheMiss: true, calls: []vibe.MCPOperation{vibe.MCPGetRoom, vibe.MCPVerifyItem, vibe.MCPAddSong}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			api := &toolAPI{roomID: "music", status: tt.status}
			handler := MCP(api, &toolCache{empty: tt.cacheMiss})
			args, err := json.Marshal(tt.args)
			if err != nil {
				t.Fatal(err)
			}
			body, err := json.Marshal(toolRequest{
				Version: "2.0", ID: 1, Method: "tools/call",
				Params: mcp.CallToolParamsRaw{Name: string(tt.operation), Arguments: args},
			})
			if err != nil {
				t.Fatal(err)
			}
			session := vibe.MCPSession{Cookie: "private-session", Established: tt.key}
			ctx := context.WithValue(t.Context(), helper.MCPSessionKey, session)
			req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/v1/mcp", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Accept", "application/json, text/event-stream")
			if tt.headerRoom != "" {
				req.Header.Set("X-Zoff-Room-Id", tt.headerRoom)
				req.Header.Set("X-Zoff-Room-Password", "private-password")
			}
			resp := httptest.NewRecorder()
			handler(resp, req)
			if resp.Code != http.StatusOK || strings.Contains(resp.Body.String(), "private-") {
				t.Fatalf("unexpected status %d or disclosure of private fields", resp.Code)
			}
			var envelope toolResponse
			err = json.Unmarshal(resp.Body.Bytes(), &envelope)
			if err != nil {
				t.Fatal(err)
			}
			result := envelope.Result
			if result == nil || result.IsError != (tt.message != "") || len(result.Content) != 1 {
				t.Fatalf("unexpected MCP result: %s", resp.Body.String())
			}
			message, ok := result.Content[0].(*mcp.TextContent)
			if !ok || !strings.Contains(message.Text, tt.message) || (result.StructuredContent == nil) != result.IsError {
				t.Fatalf("unexpected tool content: %s", resp.Body.String())
			}
			if !slices.Equal(api.operations, tt.calls) {
				t.Fatalf("operations = %v, want %v", api.operations, tt.calls)
			}
		})
	}
}
