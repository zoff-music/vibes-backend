package vibe

import (
	"context"
	"time"
)

type PlaybackStateV2 struct {
	RoomID              string        `json:"-"`
	CurrentPlaylistItem *PlaylistItem `json:"currentPlaylistItem"`
	IsPlaying           bool          `json:"isPlaying"`
	PositionMs          int           `json:"positionMs"`
	UpdatedAt           time.Time     `json:"updatedAt"`
	ServerTimeMs        int           `json:"serverTimeMs"`
}

func (p *PlaybackStateV2) IsEmpty() bool {
	return p.RoomID == ""
}

// SetIdle supplies the initial playback state for a room with no stored player.
func (p *PlaybackStateV2) SetIdle(roomID string) {
	now := time.Now().UTC()
	*p = PlaybackStateV2{RoomID: roomID, UpdatedAt: now, ServerTimeMs: int(now.UnixMilli())}
}

type PlaybackAdvanceV2 struct {
	Playback               *PlaybackStateV2
	PreviousPlaylistItemID string
}

type PlaybackV2Fetcher interface {
	GetPlaybackStateV2(ctx context.Context, roomID string) (*PlaybackStateV2, error)
}

type PlaybackV2Starter interface {
	TryStartPlaybackV2(ctx context.Context, roomID string) (*PlaybackStateV2, error)
}

type RoomV2GetterPlaybackUpdater interface {
	PlaybackV2Fetcher
	RoomV2Fetcher
	UpdatePlaybackV2(ctx context.Context, roomID, userID, action string, positionMs int) (*PlaybackStateV2, error)
}

type PlaybackFailureRequestV2 struct {
	PlaylistItemID string `json:"playlistItemId"`
}

type PlaybackFailureV2Storage interface {
	SchedulePlaylistItemMetadataRefresh(ctx context.Context, roomID, playlistItemID string) error
	PlaybackV2Fetcher
	PlaylistItemPositionFetcher
	PlaylistItemPlaybackRestrictionUpdater
	SkipRestrictedPlaylistItem(ctx context.Context, roomID, playlistItemID string) (*PlaybackAdvanceV2, error)
}

type PlaybackReview struct {
	Playback               *PlaybackStateV2
	PreviousPlaylistItemID string
	RequeuedItem           PlaylistItemPositionUpdate
}

type ExpiredPlaybackProcessor interface {
	ProcessNextExpiredPlaybackV2(ctx context.Context) (*PlaybackReview, error)
}
