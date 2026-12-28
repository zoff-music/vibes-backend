package vibe

import (
	"context"
	"time"
)

type Restriction struct {
	UserID     string `json:"userId"`
	Name       string `json:"name"`
	Action     string `json:"action"`
	ExpiresAt  int64  `json:"expiresAt"`
	RedactedAt int64  `json:"redactedAt"`
	BannedAt   int64  `json:"bannedAt"`
}

func (r *Restriction) IsEmpty() bool {
	return r.UserID == ""
}

func (r Restriction) Redact(m *RoomMessage) {
	if r.IsEmpty() || m.Kind != MessageKindChat || m.UserID != r.UserID {
		return
	}
	if m.CreatedAt <= r.RedactedAt || r.Action == "ban" || r.Action == "timeout" && m.CreatedAt < r.ExpiresAt {
		m.Text = "these messages has been redacted"
		if m.CreatedAt <= r.BannedAt || r.Action == "ban" {
			m.Name = "BANNED"
		}
	}
}

type ModerationRequest struct {
	UserID string `json:"userId"`
	Action string `json:"action"`
}
type ModerationEntry struct {
	RoomName  string `json:"roomName"`
	ActorName string `json:"actorName"`
	Name      string `json:"name"`
	ID        int64  `json:"id"`
	RoomID    string `json:"roomId"`
	ActorID   string `json:"actorId"`
	UserID    string `json:"userId"`
	Action    string `json:"action"`
	CreatedAt int64  `json:"createdAt"`
}
type RestrictionFetcher interface {
	GetRestriction(ctx context.Context, roomID, userID string) (*Restriction, error)
}
type MessageRoomFetcher interface {
	RoomV2Fetcher
	RestrictionFetcher
}
type ModerationUpdater interface {
	ModerateRoom(ctx context.Context, roomID, actorID string, req ModerationRequest) (bool, error)
	GetRoomPresence(ctx context.Context, roomID string, activeWithin time.Duration) (*RoomPresence, error)
}
type ModerationLog struct {
	Entries []ModerationEntry `json:"entries"`
	From    int               `json:"from"`
	To      int               `json:"to"`
	Total   int               `json:"total"`
	Count   int               `json:"count"`
}

type ModerationLister interface {
	ListModeration(ctx context.Context, from, to int) (*ModerationLog, error)
}
