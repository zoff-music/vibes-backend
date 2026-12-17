package vibe

import (
	"context"
	"encoding/json"
	"time"
)

const MCPKeyLifetime = 30 * 24 * time.Hour
const MCPNetworkWindow = 24 * time.Hour
const MCPProvider = "mcp"
const MCPKeyPrefix = "zoff_mcp_"

// MCPKeyResponse is shown once in the browser. MCP tools never receive it.
type MCPKeyResponse struct {
	Key       string    `json:"key"`
	ExpiresAt time.Time `json:"expiresAt"`
}

type MCPKeyStatus struct {
	Active bool `json:"active"`
}

// MCPSession is internal to one request. Its cookie is only for the local API.
type MCPSession struct {
	Cookie      string `json:"-"`
	IP          string `json:"-"`
	Established bool   `json:"-"`
}

// MCPOperation is a closed set of room operations, never a client-supplied URL.
type MCPOperation string

const MCPCreateRoom MCPOperation = "create_room"
const MCPListRooms MCPOperation = "list_rooms"
const MCPFindRoom MCPOperation = "find_room"
const MCPGetRooms MCPOperation = "get_rooms"
const MCPGetRoom MCPOperation = "get_room"
const MCPAuthenticateRoom MCPOperation = "authenticate_room"
const MCPLogoutRoom MCPOperation = "logout_room"
const MCPUpdateRoom MCPOperation = "update_room_settings"
const MCPListSongs MCPOperation = "list_songs"
const MCPAddSong MCPOperation = "add_song"
const MCPAddSongs MCPOperation = "add_songs"
const MCPAddPlaylist MCPOperation = "add_playlist"
const MCPRemoveSong MCPOperation = "remove_song"
const MCPVoteSong MCPOperation = "vote_song"
const MCPGetPlayback MCPOperation = "get_playback"
const MCPUpdatePlayback MCPOperation = "control_playback"
const MCPSkipSong MCPOperation = "skip_song"

// These two provider lookups are internal steps of additions, never tools.
const MCPVerifyItem MCPOperation = "verify_item"
const MCPVerifyPlaylist MCPOperation = "verify_playlist"

type MCPRequest struct {
	Operation   MCPOperation
	RoomID      string
	RoomIDs     []string
	Name        string
	Live        bool
	ItemID      string
	SourceType  string
	SourceID    string
	ProviderURL string
	RoomType    RoomType
	From        int
	To          int
	Body        json.RawMessage
}

type MCPRequester interface {
	Request(ctx context.Context, session MCPSession, request MCPRequest) (json.RawMessage, error)
}

// MCPMedia accepts a link or a provider and ID. Only the backend supplies metadata.
type MCPMedia struct {
	URL        string `json:"url,omitempty"`
	SourceType string `json:"sourceType,omitempty"`
	SourceID   string `json:"sourceId,omitempty"`
}

// MCPArguments contains only the fields advertised by individual tool schemas.
type MCPArguments struct {
	RoomID     string          `json:"roomId,omitempty"`
	RoomIDs    []string        `json:"roomIds,omitempty"`
	Query      string          `json:"query,omitempty"`
	Live       bool            `json:"live,omitempty"`
	Offset     int             `json:"offset,omitempty"`
	Name       string          `json:"name,omitempty"`
	RoomType   RoomType        `json:"roomType,omitempty"`
	Mode       string          `json:"mode,omitempty"`
	Password   string          `json:"password,omitempty"`
	Settings   json.RawMessage `json:"settings,omitempty"`
	ItemID     string          `json:"itemId,omitempty"`
	SourceType string          `json:"sourceType,omitempty"`
	SourceID   string          `json:"sourceId,omitempty"`
	URL        string          `json:"url,omitempty"`
	PlaylistID string          `json:"playlistId,omitempty"`
	Items      []MCPMedia      `json:"items,omitempty"`
	From       int             `json:"from,omitempty"`
	Limit      int             `json:"limit,omitempty"`
	Action     string          `json:"action,omitempty"`
	PositionMs *int            `json:"positionMs,omitempty"`
}

type MCPRoom struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	RoomType    RoomType       `json:"roomType"`
	Mode        string         `json:"mode"`
	IsAdmin     bool           `json:"isAdmin"`
	IsHost      bool           `json:"isHost"`
	HasPassword bool           `json:"hasPassword"`
	Settings    RoomSettingsV2 `json:"settings"`
}

type MCPItemResult struct {
	RoomID    string       `json:"roomId"`
	ItemID    string       `json:"itemId"`
	Operation MCPOperation `json:"operation"`
}

type MCPImportResult struct {
	AddPlaylistResult
	Truncated bool `json:"truncated"`
}

type MCPTool struct {
	Operation   MCPOperation
	Description string
	Required    []string
	Optional    []string
	ReadOnly    bool
	Destructive bool
}

func MCPTools() []MCPTool {
	catalog := []MCPTool{
		{
			Operation:   MCPListRooms,
			Description: "Browse public Zoff rooms. Filter by part of a room name with query, by roomType, or set live for rooms with listeners. Returns room IDs, counts and current items. Use offset and limit to page.",
			Optional:    []string{"query", "roomType", "live", "offset", "limit"},
			ReadOnly:    true,
		},
		{
			Operation:   MCPFindRoom,
			Description: "Resolve an exact Zoff room name or ID, including a known unlisted room. For partial public names use list_rooms.",
			Required:    []string{"name"},
			ReadOnly:    true,
		},
		{
			Operation:   MCPGetRooms,
			Description: "Get summaries for up to 20 known Zoff room IDs in request order. Missing or flagged rooms are omitted. Use list_rooms for discovery.",
			Required:    []string{"roomIds"},
			ReadOnly:    true,
		},
		{
			Operation:   MCPGetRoom,
			ReadOnly:    true,
			Description: "Inspect a known room by its ID from the Zoff URL. Returns the shared session's permissions, room type, enabled providers and settings.",
			Required:    []string{"roomId"},
		},
		{
			Operation:   MCPCreateRoom,
			Description: "Create a room and return its ID. Defaults to a private, server-controlled MUSIC room. Set an admin password at creation to allow later administration.",
			Required:    []string{"name"},
			Optional:    []string{"roomType", "mode", "password", "settings"},
		},
		{
			Operation:   MCPAuthenticateRoom,
			Description: "Grant the shared browser session admin access to a password-protected room. Does not claim unprotected rooms. Prefer a configured room secret over a password argument.",
			Required:    []string{"roomId"},
			Optional:    []string{"password"},
		},
		{
			Operation:   MCPLogoutRoom,
			Destructive: true,
			Description: "End room administrator access for this session, including the browser that issued the key.",
			Required:    []string{"roomId"},
		},
		{
			Operation:   MCPUpdateRoom,
			Destructive: true,
			Description: "Change playback mode or selected room settings. Omitted settings are preserved. Changing public visibility affects room discovery.",
			Required:    []string{"roomId"},
			Optional:    []string{"mode", "settings"},
		},
		{
			Operation:   MCPListSongs,
			ReadOnly:    true,
			Description: "Read a page of the queue, including the current song or video. Use each entry's id as itemId for voting or removal. The sourceId identifies provider media instead.",
			Required:    []string{"roomId"},
			Optional:    []string{"from", "limit"},
		},
		{
			Operation:   MCPAddSong,
			Description: "Find a YouTube video or SoundCloud track elsewhere first. Add it using url alone or sourceType and sourceId. A duplicate may count as a vote. Check the outcome.",
			Required:    []string{"roomId"},
			Optional:    []string{"url", "sourceType", "sourceId"},
		},
		{
			Operation:   MCPAddSongs,
			Description: "Import an ordered list of tracks found elsewhere. Each item takes url alone or sourceType and sourceId. Returns importId and queuedCount. Check list_songs later for completed additions.",
			Required:    []string{"roomId", "items"},
		},
		{
			Operation:   MCPAddPlaylist,
			Description: "Import a public YouTube or SoundCloud playlist by url, or pass sourceType youtube and playlistId. The import runs asynchronously.",
			Required:    []string{"roomId"},
			Optional:    []string{"url", "sourceType", "playlistId"},
		},
		{
			Operation:   MCPVoteSong,
			Description: "Upvote one queue entry by its itemId from list_songs.",
			Required:    []string{"roomId", "itemId"},
		},
		{
			Operation:   MCPRemoveSong,
			Destructive: true,
			Description: "Delete one specific queue entry as a room admin. Verify the room and itemId with list_songs before removal. Never pass a provider ID.",
			Required:    []string{"roomId", "itemId"},
		},
		{
			Operation:   MCPGetPlayback,
			ReadOnly:    true,
			Description: "Get the current song or video, play state and position in milliseconds.",
			Required:    []string{"roomId"},
		},
		{
			Operation:   MCPUpdatePlayback,
			Destructive: true,
			Description: "Play, pause or seek shared playback in a host-controlled room. Seek requires positionMs. The backend checks host access.",
			Required:    []string{"roomId", "action"},
			Optional:    []string{"positionMs"},
		},
		{
			Operation:   MCPSkipSong,
			Destructive: true,
			Description: "Skip the current item or cast a skip vote, depending on permissions and room settings. Check skipped and voted before reporting success.",
			Required:    []string{"roomId"},
		},
	}

	return catalog
}
