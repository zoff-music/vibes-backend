package helper

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/zoff-music/vibes-backend/internalerror"
	"github.com/zoff-music/vibes-backend/vibe"
)

// MCPNetwork groups IPv6 privacy addresses on the same network. IPv4 uses
// the client address selected by the platform's trusted reverse proxy.
func MCPNetwork(r *http.Request) string {
	ip := ClientIP(r)
	address, err := netip.ParseAddr(ip)
	if err != nil || !address.Is6() {
		return ip
	}
	network := netip.PrefixFrom(address, 64).Masked().String()
	return network
}

func MCPKeyHash(key string) string {
	digest := sha256.Sum256([]byte(key))
	hash := hex.EncodeToString(digest[:])
	return hash
}

func mcpEnum(values ...string) *jsonschema.Schema {
	field := &jsonschema.Schema{Type: "string"}
	for _, value := range values {
		field.Enum = append(field.Enum, value)
	}
	return field
}

func MCPFields() map[string]*jsonschema.Schema {
	source := mcpEnum(vibe.SourceTypeYouTube, vibe.SourceTypeSoundCloud)
	link := &jsonschema.Schema{Type: "string", Pattern: "^https://", MaxLength: new(2048), Description: "Public YouTube or SoundCloud share link. Omit sourceType and ID when using a link."}
	id := &jsonschema.Schema{Type: "string", Pattern: "^[A-Za-z0-9_-]+$", MaxLength: new(18), Description: "11-character YouTube video ID or numeric SoundCloud track ID. Include sourceType."}
	properties := map[string]*jsonschema.Schema{
		"roomId":   {Type: "string", Pattern: "^[a-z0-9_-]+$", MaxLength: new(799), Description: "Exact room ID from the Zoff URL or create_room."},
		"query":    {Type: "string", MaxLength: new(100), Description: "Part of a public room name, matched case-insensitively."},
		"live":     {Type: "boolean", Description: "Only show rooms with active listeners."},
		"offset":   {Type: "integer", Minimum: new(0.0), Maximum: new(2147483548.0), Description: "Number of rooms to skip, default 0."},
		"name":     {Type: "string", MinLength: new(1), MaxLength: new(vibe.RoomNameMaxLength)},
		"roomType": mcpEnum(string(vibe.RoomTypeMusic), string(vibe.RoomTypeWatch)),
		"mode":     mcpEnum(vibe.RoomModeServer, vibe.RoomModeHost),
		"password": {Type: "string", MinLength: new(1), MaxLength: new(72), WriteOnly: true, Description: "Room administrator password. Omit when using matching X-Zoff-Room-Id and X-Zoff-Room-Password headers."},
		"settings": {
			Type:                 "object",
			MinProperties:        new(1),
			AdditionalProperties: &jsonschema.Schema{Not: &jsonschema.Schema{}},
			Properties: map[string]*jsonschema.Schema{
				"skipAllowed":               {Type: "boolean"},
				"democraticSkip":            {Type: "boolean"},
				"removeOnPlay":              {Type: "boolean"},
				"allowDuplicates":           {Type: "boolean"},
				"onlyAdminAddPlaylistItems": {Type: "boolean"},
				"public":                    {Type: "boolean"},
				"playlistImport":            {Type: "boolean"},
				"skipVoteThreshold":         {Type: "number", Minimum: new(0.0), Maximum: new(1.0)},
				"maxContinuousAdds":         {Type: "integer", Minimum: new(0.0), Maximum: new(2147483647.0)},
				"enabledSources":            {Type: "array", Items: source, MinItems: new(1), MaxItems: new(2)},
			},
		},
		"url":        link,
		"sourceType": source,
		"sourceId":   id,
		"playlistId": {Type: "string", Pattern: "^[A-Za-z0-9_-]+$", MaxLength: new(128), Description: "YouTube list parameter. For a SoundCloud playlist use url."},
		"itemId":     {Type: "string", Pattern: "^[A-Za-z0-9_-]+$", MaxLength: new(128), Description: "Queue entry id returned by list_songs."},
		"items": {Type: "array", MinItems: new(1), MaxItems: new(50), Items: &jsonschema.Schema{
			Type: "object", MinProperties: new(1), AdditionalProperties: &jsonschema.Schema{Not: &jsonschema.Schema{}},
			Properties: map[string]*jsonschema.Schema{"sourceType": source, "sourceId": id, "url": link},
			OneOf:      []*jsonschema.Schema{{Required: []string{"url"}, MaxProperties: new(1)}, {Required: []string{"sourceType", "sourceId"}}},
		}},
		"from":       {Type: "integer", Minimum: new(1.0), Maximum: new(2147483548.0), Description: "First row, starting at 1."},
		"limit":      {Type: "integer", Minimum: new(1.0), Maximum: new(100.0), Description: "Number of rows, default 20."},
		"action":     mcpEnum(vibe.RoomActionPlay, vibe.RoomActionPause, vibe.RoomActionSeek),
		"positionMs": {Type: "integer", Minimum: new(0.0), Maximum: new(2147483647.0)},
	}

	properties["roomIds"] = &jsonschema.Schema{
		Type:     "array",
		MinItems: new(1),
		MaxItems: new(20),
		Items:    properties["roomId"],
	}
	return properties
}

// MCPMediaReference converts a YouTube link to an ID locally. SoundCloud
// permalinks go only to the backend's existing provider resolver. The
// caller never controls the destination of an HTTP request.
func MCPMediaReference(input vibe.MCPMedia, operation vibe.MCPOperation) (*vibe.MCPMedia, error) {
	if input.URL == "" {
		if input.SourceType == vibe.SourceTypeSoundCloud && operation == vibe.MCPAddPlaylist {
			return nil, internalerror.ErrMCPInput{Message: "Use a public SoundCloud playlist link for this import."}
		}
		if !validMCPMediaID(input.SourceType, input.SourceID, operation) {
			return nil, internalerror.ErrMCPInput{Message: "Supply a public YouTube or SoundCloud link, or the provider and its ID."}
		}
		return &input, nil
	}

	link, err := url.Parse(input.URL)
	if err != nil {
		return nil, internalerror.ErrMCPInput{
			Message: "Supply one public HTTPS link on its own, or use the provider and ID fields.",
			Err:     fmt.Errorf("error parsing media URL in MCPMediaReference: %w", err),
		}
	}
	if link.Scheme != "https" || link.User != nil || link.RawPath != "" || input.SourceID != "" || input.SourceType != "" {
		return nil, internalerror.ErrMCPInput{Message: "Supply one public HTTPS link on its own, or use the provider and ID fields."}
	}

	host := strings.ToLower(link.Host)
	parts := strings.Split(strings.Trim(link.Path, "/"), "/")
	for _, part := range parts {
		if part == "" || part == "." || part == ".." || strings.ContainsAny(part, "\\?#") {
			return nil, internalerror.ErrMCPInput{Message: "Use a direct track or playlist link."}
		}
	}

	switch host {
	case "youtube.com", "www.youtube.com", "music.youtube.com", "m.youtube.com", "youtu.be", "www.youtube-nocookie.com", "youtube-nocookie.com":
		var id string
		query := link.Query()
		switch {
		case operation == vibe.MCPAddPlaylist:
			if len(query["list"]) == 1 {
				id = query.Get("list")
			}
		case host == "youtu.be" && len(parts) == 1:
			id = parts[0]
		case parts[0] == "watch" && len(parts) == 1 && len(query["v"]) == 1:
			id = query.Get("v")
		case len(parts) == 2 && (parts[0] == "shorts" || parts[0] == "embed" || parts[0] == "live"):
			id = parts[1]
		}
		if !validMCPMediaID(vibe.SourceTypeYouTube, id, operation) {
			return nil, internalerror.ErrMCPInput{Message: "Use a YouTube video link for a song or a link containing a list ID for a playlist."}
		}
		return &vibe.MCPMedia{SourceType: vibe.SourceTypeYouTube, SourceID: id}, nil
	case "soundcloud.com", "www.soundcloud.com", "m.soundcloud.com", "on.soundcloud.com":
		short := host == "on.soundcloud.com" && len(parts) == 1
		track := len(parts) == 2 && parts[0] != "search"
		playlist := len(parts) == 3 && parts[1] == "sets"
		if operation == vibe.MCPAddPlaylist && !short && !playlist {
			return nil, internalerror.ErrMCPInput{Message: "Use a SoundCloud playlist link containing /sets/ or its short share link."}
		}
		if operation != vibe.MCPAddPlaylist && !short && !track {
			return nil, internalerror.ErrMCPInput{Message: "Use a public SoundCloud track link."}
		}

		var canonical string
		if operation == vibe.MCPAddPlaylist {
			canonical, err = vibe.ResolveSoundCloudPlaylistURL(input.URL)
		} else {
			canonical, err = vibe.ResolveSoundCloudTrackURL(input.URL)
		}
		if err != nil {
			return nil, fmt.Errorf("error validating SoundCloud link in MCPMediaReference: %w", err)
		}
		return &vibe.MCPMedia{SourceType: vibe.SourceTypeSoundCloud, URL: canonical}, nil
	default:
		return nil, internalerror.ErrMCPInput{Message: "Use a direct YouTube or SoundCloud link."}
	}
}

func validMCPMediaID(source, id string, operation vibe.MCPOperation) bool {
	if source == vibe.SourceTypeSoundCloud {
		n, err := strconv.ParseUint(id, 10, 63)
		return err == nil && n > 0 && len(id) <= 18 && !strings.HasPrefix(id, "0")
	}

	if source != vibe.SourceTypeYouTube || id == "" || len(id) > 128 || (operation != vibe.MCPAddPlaylist && len(id) != 11) {
		return false
	}

	for _, character := range id {
		if character != '-' && character != '_' && !(character >= 'a' && character <= 'z') &&
			!(character >= 'A' && character <= 'Z') && !(character >= '0' && character <= '9') {
			return false
		}
	}

	return true
}
