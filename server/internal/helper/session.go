package helper

import (
	"context"

	"github.com/zoff-music/vibes-backend/vibe"
)

// GetSessionFromContext extracts the session payload from the context
func GetSessionFromContext(ctx context.Context) (*vibe.SessionPayload, bool) {
	session, ok := ctx.Value(SessionKey).(vibe.SessionPayload)
	return &session, ok
}

func GetAdminUserFromContext(ctx context.Context) (*vibe.AdminUser, bool) {
	user, ok := ctx.Value(AdminUserKey).(*vibe.AdminUser)
	return user, ok
}

func GetMCPSessionFromContext(ctx context.Context) (*vibe.MCPSession, bool) {
	session, ok := ctx.Value(MCPSessionKey).(vibe.MCPSession)
	return &session, ok
}

type mcpSessionKey string

const MCPSessionKey mcpSessionKey = "mcp_agent"

const SessionKey = "session"

const AdminUserKey = "admin_user"

const AdminAuthKey = "admin_auth"

func GetAdminAuthFromContext(ctx context.Context) (*vibe.AdminAuthPayload, bool) {
	payload, ok := ctx.Value(AdminAuthKey).(vibe.AdminAuthPayload)
	return &payload, ok
}
