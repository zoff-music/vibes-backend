package vibe

import (
	"context"
	"time"
)

// OAuthAuthorizer handles OAuth authorization URL generation.
type OAuthAuthorizer interface {
	GetOAuthURL(state, codeVerifier string) string
}

type AccessTokenUpserter interface {
	UpsertAccessToken(ctx context.Context, userID, provider, accessToken, refreshToken string, expiresAt, refreshExpiresAt time.Time) error
}

type AccessTokenFetcher interface {
	GetAccessToken(ctx context.Context, userID, provider string) (*AccessToken, error)
}

type AccessTokenUpserterGetter interface {
	AccessTokenUpserter
	AccessTokenFetcher
}

// AuthTokenCleaner handles cleaning up expired auth and access tokens.
type AuthTokenCleaner interface {
	DeleteExpiredAuthTokens(ctx context.Context) (int, error)
	DeleteExpiredAccessTokens(ctx context.Context) (int, error)
}

// AuthToken represents a user's initial auth code/state
type AuthToken struct {
	UserID    string    `json:"userId"`
	Provider  string    `json:"provider"`
	Code      string    `json:"-"`
	State     string    `json:"-"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// AccessToken represents a user's OAuth tokens
type AccessToken struct {
	UserID           string    `json:"userId"`
	Provider         string    `json:"provider"`
	AccessToken      string    `json:"-"`
	RefreshToken     string    `json:"-"`
	ExpiresAt        time.Time `json:"expiresAt"`
	RefreshExpiresAt time.Time `json:"-"`
}

func (a *AccessToken) IsEmpty() bool {
	return a.UserID == ""
}

// PendingOAuthState represents a stored OAuth state waiting for provider callback validation.
type PendingOAuthState struct {
	UserID       string
	CodeVerifier string
}

func (p *PendingOAuthState) IsEmpty() bool {
	return p == nil || p.UserID == ""
}

// PendingOAuthStateSaver handles saving pending OAuth state
type PendingOAuthStateSaver interface {
	SavePendingOAuthState(ctx context.Context, userID, state, codeVerifier string) error
}

// CodeValidatorUpserter handles database operations for OAuth callbacks
type CodeValidatorUpserter interface {
	SavePlaylistAuthorization(ctx context.Context, codeHash, sourceHash, accessToken string, expiresAt time.Time) error
	ConsumePendingOAuthState(ctx context.Context, userID, state string) (*PendingOAuthState, error)
	UpsertAuthToken(ctx context.Context, userID, provider, code, state string, expiresAt time.Time) error
	UpsertAccessToken(ctx context.Context, userID, provider, accessToken, refreshToken string, expiresAt, refreshExpiresAt time.Time) error
}

// OAuthExchanger handles exchanging auth codes for tokens
type OAuthExchanger interface {
	ExchangeCode(ctx context.Context, code, codeVerifier string) (*TokenResponse, error)
}

// ExpiredTokenClaimUpdater claims and returns an expired token for refresh
type ExpiredTokenClaimUpdater interface {
	ClaimAndGetExpiredTokenForRefresh(ctx context.Context, provider string) (*AccessToken, error)
	UpsertAccessToken(ctx context.Context, userID, provider, accessToken, refreshToken string, expiresAt, refreshExpiresAt time.Time) error
}

// ExpiredPendingOAuthStateCleaner deletes expired pending OAuth states
type ExpiredPendingOAuthStateCleaner interface {
	DeleteExpiredPendingOAuthStates(ctx context.Context) (int, error)
}

type PlaylistAuthorizationConsumer interface {
	ConsumePlaylistAuthorization(ctx context.Context, codeHash, sourceHash string) (string, error)
}
