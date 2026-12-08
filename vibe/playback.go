package vibe

import (
	"context"
	"fmt"
	"math"
)

// RoomActionRequest is the request payload for room actions.
type RoomActionRequest struct {
	Action     string  `json:"action"`
	PositionMs float64 `json:"positionMs,omitzero"`
}

// Milliseconds rounds a player position to the precision of playback_state.position_ms.
func (r RoomActionRequest) Milliseconds() (int, error) {
	position := math.Floor(r.PositionMs + 0.5)
	if position < math.MinInt32 || position > math.MaxInt32 {
		return 0, fmt.Errorf("error playback position outside supported millisecond range")
	}
	return int(position), nil
}

type PlaylistItemPlaybackRestrictionUpdater interface {
	UpdatePlaylistItemPlaybackRestriction(
		ctx context.Context,
		roomID string,
		songID string,
		restriction string,
	) error
}

// AbandonedHostProcessor defines interfaces needed for background host management
type AbandonedHostProcessor interface {
	ProcessNextAbandonedHost(ctx context.Context) (*RoomHostInfo, error)
}

type AbandonedHostProcessorProfileFetcher interface {
	AbandonedHostProcessor
	SessionProfileFetcherCreator
}

const RoomActionPlay = "play"
const RoomActionPause = "pause"
const RoomActionSeek = "seek"
const RoomActionSkip = "skip"
const RoomActionVote = "vote"
