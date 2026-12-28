package database

import (
	"context"
	"fmt"
	"time"

	"github.com/zoff-music/vibes-backend/monitoring/tracing"
	"github.com/zoff-music/vibes-backend/vibe"
)

func (c *Client) prepareGetChangelogReactionsStmt() error {
	stmt, err := c.DB.Prepare(`
		SELECT emoji, COUNT(*), BOOL_OR(user_id = $3)
		FROM changelog_reactions
		WHERE platform = $1 AND version = $2
		GROUP BY emoji
	`)
	if err != nil {
		return fmt.Errorf("error preparing GetChangelogReactionsStatement: %w", err)
	}
	c.GetChangelogReactionsStatement = stmt
	return nil
}

func (c *Client) GetChangelogReactions(ctx context.Context, release vibe.ChangelogRelease, userID string) (*vibe.ChangelogReactions, error) {
	span, ctx := tracing.StartSpanFromContext(ctx, "GetChangelogReactions")
	defer span.End()
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	rows, err := c.GetChangelogReactionsStatement.QueryContext(cctx, release.Platform, release.Version, userID)
	if err != nil {
		return nil, fmt.Errorf("error getting changelog reactions: %w", err)
	}
	defer closeRows(rows)
	result := vibe.ChangelogReactions{Counts: make(map[string]int64)}
	for rows.Next() {
		var emoji string
		var count int64
		var selected bool
		err = rows.Scan(&emoji, &count, &selected)
		if err != nil {
			return nil, fmt.Errorf("error scanning changelog reactions: %w", err)
		}
		result.Counts[emoji] = count
		if selected {
			result.Selected = &emoji
		}
	}
	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("error iterating changelog reactions: %w", err)
	}
	return &result, nil
}

func (c *Client) prepareSetChangelogReactionStmt() error {
	stmt, err := c.DB.Prepare(`
		INSERT INTO changelog_reactions (platform, version, user_id, emoji)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (platform, version, user_id) DO UPDATE
		SET emoji = EXCLUDED.emoji, updated_at = now()
		WHERE changelog_reactions.emoji <> EXCLUDED.emoji
	`)
	if err != nil {
		return fmt.Errorf("error preparing SetChangelogReactionStatement: %w", err)
	}
	c.SetChangelogReactionStatement = stmt
	return nil
}

func (c *Client) SetChangelogReaction(ctx context.Context, release vibe.ChangelogRelease, userID string, emoji string) error {
	span, ctx := tracing.StartSpanFromContext(ctx, "SetChangelogReaction")
	defer span.End()
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	_, err := c.SetChangelogReactionStatement.ExecContext(cctx, release.Platform, release.Version, userID, emoji)
	if err != nil {
		return fmt.Errorf("error saving changelog reaction: %w", err)
	}
	return nil
}
