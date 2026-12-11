package vibe

import (
	"context"
	"strings"
)

type ChangelogPlatform string

const ChangelogDesktop ChangelogPlatform = "desktop"
const ChangelogMobile ChangelogPlatform = "mobile"

func (p ChangelogPlatform) Valid() bool {
	return p == ChangelogDesktop || p == ChangelogMobile
}

type ChangelogRelease struct {
	Platform ChangelogPlatform
	Version  string
}

func (r ChangelogRelease) Valid() bool {
	if !r.Platform.Valid() || len(r.Version) > 32 {
		return false
	}
	parts := strings.Split(r.Version, ".")
	if len(parts) != 3 {
		return false
	}
	for _, part := range parts {
		if part == "" || (len(part) > 1 && part[0] == '0') || strings.Trim(part, "0123456789") != "" {
			return false
		}
	}
	return true
}

type ChangelogReactionRequest struct {
	Emoji string `json:"emoji"`
}

type ChangelogReactions struct {
	Selected *string          `json:"selected"`
	Counts   map[string]int64 `json:"counts"`
}

type ChangelogReactionsFetcher interface {
	GetChangelogReactions(context.Context, ChangelogRelease, string) (*ChangelogReactions, error)
}

type ChangelogReactionsUpdater interface {
	ChangelogReactionsFetcher
	SetChangelogReaction(context.Context, ChangelogRelease, string, string) error
}
