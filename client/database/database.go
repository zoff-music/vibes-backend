// Package database contains a Postgres client for Vibes.
package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/zoff-music/vibes-backend/config"
	"github.com/zoff-music/vibes-backend/monitoring/tracing"
)

// Client holds the database client and prepared statements.
type Client struct {
	DB *sql.DB

	maxNameLength                          int
	maxQueueLength                         int
	enabledProviders                       []string
	roomNameReservationTTL                 time.Duration
	roomGenerationMaxAttempts              int
	roomGenerationMaxDailyCount            int
	roomGenerationMaxExistingPlaylistItems int

	// Measurement statements
	RecordMeasurementStatement         *sql.Stmt
	ListMeasurementsStatement          *sql.Stmt
	DeleteExpiredMeasurementsStatement *sql.Stmt

	// Room statements
	GetRoomV2Statement                         *sql.Stmt
	GetRoomByNameV2Statement                   *sql.Stmt
	SearchPublicRoomsV3Statement               *sql.Stmt
	GetRoomsV3Statement                        *sql.Stmt
	ReserveRoomNameStatement                   *sql.Stmt
	ReserveSuggestedRoomNameStatement          *sql.Stmt
	DeleteExpiredRoomNameReservationsStatement *sql.Stmt
	RoomExistsStatement                        *sql.Stmt
	ResolveRoomStatement                       *sql.Stmt
	CreateRoomV2Statement                      *sql.Stmt
	UpdateRoomV2Statement                      *sql.Stmt
	ProcessNextAbandonedHostStatement          *sql.Stmt

	// Room generation statements
	HasActiveRoomGenerationStatement      *sql.Stmt
	CreateGenerationStatement             *sql.Stmt
	CreateGenerationRoomStatement         *sql.Stmt
	GetGenerationStatement                *sql.Stmt
	CreateRoomGenerationStatement         *sql.Stmt
	ProcessNextRoomGenerationStatement    *sql.Stmt
	CompleteRoomGenerationStatement       *sql.Stmt
	FailRoomGenerationStatement           *sql.Stmt
	DeleteExpiredRoomGenerationsStatement *sql.Stmt

	// PlaylistItem statements
	GetPlaylistItemsStatement                      *sql.Stmt
	GetPlaylistItemPositionStatement               *sql.Stmt
	GetItemsV3Statement                            *sql.Stmt
	GetPlaylistItemStatement                       *sql.Stmt
	InsertPlaylistItemStatement                    *sql.Stmt
	RemovePlaylistItemStatement                    *sql.Stmt
	VotePlaylistItemStatement                      *sql.Stmt
	ClaimPlaylistItemMetadataRefreshStatement      *sql.Stmt
	SchedulePlaylistItemMetadataRefreshStatement   *sql.Stmt
	ApplyProviderMetadataStatement                 *sql.Stmt
	DeferPlaylistItemMetadataRefreshStatement      *sql.Stmt
	ExpirePlaylistItemMetadataStatement            *sql.Stmt
	UpdatePlaylistItemPlaybackRestrictionStatement *sql.Stmt

	// Playlist import statements
	CreatePlaylistImportStatement               *sql.Stmt
	CreatePlaylistImportItemsStatement          *sql.Stmt
	DeleteAbandonedPlaylistImportItemsStatement *sql.Stmt
	ProcessNextPlaylistImportStatement          *sql.Stmt
	CompletePlaylistImportItemStatement         *sql.Stmt
	DeletePlaylistImportStatement               *sql.Stmt

	// Playback statements
	GetStoredPlaybackStateV2Statement     *sql.Stmt
	UpsertPlaybackStateV2Statement        *sql.Stmt
	AdvancePlaybackV2Statement            *sql.Stmt
	ProcessNextExpiredPlaybackV2Statement *sql.Stmt
	TryStartPlaybackV2Statement           *sql.Stmt

	// User statements
	GetUserStatement           *sql.Stmt
	GetRoomPasswordStatement   *sql.Stmt
	ClaimRoomPasswordStatement *sql.Stmt
	GrantRoomAdminStatement    *sql.Stmt
	ClearRoomAdminStatement    *sql.Stmt

	// Session statements
	GetSessionRoomsStatement               *sql.Stmt
	GetChangelogReactionsStatement         *sql.Stmt
	SearchAdminChangelogReactionsStatement *sql.Stmt
	SetChangelogReactionStatement          *sql.Stmt
	GetOrCreateSessionProfileStatement     *sql.Stmt
	UpdateSessionProfileStatement          *sql.Stmt

	// Skip vote statements
	GetSkipVotesStatement *sql.Stmt
	HasUserVotedStatement *sql.Stmt
	AddSkipVoteStatement  *sql.Stmt

	// Auth token statements
	UpsertAuthTokenStatement         *sql.Stmt
	GetAuthProvidersStatement        *sql.Stmt
	DeleteExpiredAuthTokensStatement *sql.Stmt

	// Access token statements
	UpsertAccessTokenStatement         *sql.Stmt
	GetAccessTokenStatement            *sql.Stmt
	DeleteExpiredAccessTokensStatement *sql.Stmt

	// Pending OAuth state statements
	SavePlaylistAuthorizationStatement       *sql.Stmt
	ConsumePlaylistAuthorizationStatement    *sql.Stmt
	SavePendingOAuthStateStatement           *sql.Stmt
	ConsumePendingOAuthStateStatement        *sql.Stmt
	DeleteExpiredPendingOAuthStatesStatement *sql.Stmt

	// Token cleanup statements
	ClaimAndGetExpiredTokenForRefreshStatement *sql.Stmt

	// Participant statements
	UpdateParticipantStatement         *sql.Stmt
	HasActiveParticipantStatement      *sql.Stmt
	GetActiveParticipantsStatement     *sql.Stmt
	GetActiveListenerCountsStatement   *sql.Stmt
	GetRoomPresenceStatement           *sql.Stmt
	SetRoomHostStatement               *sql.Stmt
	RemoveParticipantStatement         *sql.Stmt
	CleanInactiveParticipantsStatement *sql.Stmt
	GetStatsV2Statement                *sql.Stmt

	// Additional room statements
	SearchAdminRoomsV2Statement     *sql.Stmt
	GetAdminRoomSummaryStatement    *sql.Stmt
	GetNextRoomNameReviewStatement  *sql.Stmt
	CompleteRoomNameReviewStatement *sql.Stmt
	UpdateAdminRoomStatement        *sql.Stmt
	DeleteAdminRoomStatement        *sql.Stmt

	// Admin user statements
	GetAdminUserStatement            *sql.Stmt
	GetAdminSessionStatement         *sql.Stmt
	UpdateSessionModeratorStatement  *sql.Stmt
	DeleteSessionModeratorStatement  *sql.Stmt
	GetAdminUserByUsernameStatement  *sql.Stmt
	ListAdminUsersStatement          *sql.Stmt
	CreateAdminUserStatement         *sql.Stmt
	UpdateAdminUserPasswordStatement *sql.Stmt
	DeleteAdminUserStatement         *sql.Stmt

	// Search usage statements
	CreateSearchUsagesStatement       *sql.Stmt
	ListAdminSearchUsageStatement     *sql.Stmt
	ListAdminRoomSearchUsageStatement *sql.Stmt

	// Message usage statements
	ModerateRoomStatement          *sql.Stmt
	GetRestrictionStatement        *sql.Stmt
	ListRoomRestrictionsStatement  *sql.Stmt
	ListModerationStatement        *sql.Stmt
	CreateMessageUsageStatement    *sql.Stmt
	ListAdminMessageUsageStatement *sql.Stmt

	// Listener usage statements
	CreateListenerUsageStatement        *sql.Stmt
	ListAdminListenersStatement         *sql.Stmt
	ListAdminListenerUsageStatement     *sql.Stmt
	ListAdminRoomListenerUsageStatement *sql.Stmt

	// Remote control statements
	CreateRemoteControlV2Statement       *sql.Stmt
	GetRemoteControlByOwnerV2Statement   *sql.Stmt
	GetRemoteControlV2Statement          *sql.Stmt
	PairRemoteControlV2Statement         *sql.Stmt
	AuthenticateRemoteControlV2Statement *sql.Stmt
	UpdateOwnedRemoteControlV2Statement  *sql.Stmt
	UpdatePairedRemoteControlV2Statement *sql.Stmt
	DeleteRemoteControlStatement         *sql.Stmt
}

// Init sets up a new database client.
func (c *Client) Init(ctx context.Context, cfg *config.Config) error {
	span, ctx := tracing.StartSpanFromContext(ctx, "Init")
	defer span.End()

	c.maxNameLength = cfg.MaxNameLength
	if c.maxNameLength == 0 {
		c.maxNameLength = 100
	}

	c.maxQueueLength = cfg.MaxQueueLength
	if c.maxQueueLength == 0 {
		c.maxQueueLength = 200
	}

	c.enabledProviders = cfg.EnabledProviders()
	c.roomNameReservationTTL = cfg.RoomNameReservationTTL
	c.roomGenerationMaxAttempts = cfg.RoomGenerationMaxAttempts
	c.roomGenerationMaxDailyCount = cfg.RoomGenerationMaxDailyCount
	c.roomGenerationMaxExistingPlaylistItems = cfg.RoomGenerationMaxExistingPlaylistItems
	if c.roomNameReservationTTL == 0 {
		c.roomNameReservationTTL = 2 * time.Minute
	}

	dbConfig, err := pgx.ParseConfig(cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("error parsing Postgres configuration in Init: %w", err)
	}
	// Timestamp columns without a time zone store UTC. Keep NOW() and
	// implicit timestamp conversions consistent on every pooled connection.
	dbConfig.RuntimeParams["timezone"] = "UTC"
	db := stdlib.OpenDB(*dbConfig)

	db.SetConnMaxLifetime(cfg.DatabaseMaxLifetime)
	db.SetConnMaxIdleTime(cfg.DatabaseMaxIdleTime)
	db.SetMaxOpenConns(cfg.DatabaseMaxConns)
	db.SetMaxIdleConns(cfg.DatabaseMaxIdleConns)

	c.DB = db

	prepareStatements := []func() error{
		// Room statements
		c.prepareGetRoomV2Stmt,
		c.prepareGetRoomByNameV2Stmt,
		c.prepareSearchPublicRoomsV3Stmt,
		c.prepareGetRoomsV3Stmt,
		c.prepareReserveRoomNameStmt,
		c.prepareReserveSuggestedRoomNameStmt,
		c.prepareDeleteExpiredRoomNameReservationsStmt,
		c.prepareRoomExistsStmt,
		c.prepareResolveRoomStmt,
		c.prepareCreateRoomV2Stmt,
		c.prepareUpdateRoomV2Stmt,
		c.prepareProcessNextAbandonedHostStmt,
		c.prepareSearchAdminRoomsV2Stmt,
		c.prepareGetAdminRoomSummaryStmt,
		c.prepareGetNextRoomNameReviewStmt,
		c.prepareCompleteRoomNameReviewStmt,
		c.prepareUpdateAdminRoomStmt,
		c.prepareDeleteAdminRoomStmt,
		// Measurement statements
		c.prepareRecordMeasurementStmt,
		c.prepareListMeasurementsStmt,
		c.prepareDeleteExpiredMeasurementsStmt,
		// Admin user statements
		c.prepareGetAdminUserStmt,
		c.prepareGetAdminSessionStmt,
		c.prepareUpdateSessionModeratorStmt,
		c.prepareDeleteSessionModeratorStmt,
		c.prepareGetAdminUserByUsernameStmt,
		c.prepareListAdminUsersStmt,
		c.prepareCreateAdminUserStmt,
		c.prepareUpdateAdminUserPasswordStmt,
		c.prepareDeleteAdminUserStmt,
		// Search usage statements
		c.prepareCreateSearchUsagesStmt,
		c.prepareListAdminSearchUsageStmt,
		c.prepareListAdminRoomSearchUsageStmt,
		// Message usage statements
		c.prepareModerateRoomStmt,
		c.prepareGetRestrictionStmt,
		c.prepareListRoomRestrictionsStmt,
		c.prepareListModerationStmt,
		c.prepareCreateMessageUsageStmt,
		c.prepareListAdminMessageUsageStmt,
		// Listener usage statements
		c.prepareCreateListenerUsageStmt,
		c.prepareListAdminListenersStmt,
		c.prepareListAdminListenerUsageStmt,
		c.prepareListAdminRoomListenerUsageStmt,
		// Room generation statements
		c.prepareHasActiveRoomGenerationStmt,
		c.prepareCreateGenerationStmt,
		c.prepareCreateGenerationRoomStmt,
		c.prepareGetGenerationStmt,
		c.prepareCreateRoomGenerationStmt,
		c.prepareProcessNextRoomGenerationStmt,
		c.prepareCompleteRoomGenerationStmt,
		c.prepareFailRoomGenerationStmt,
		c.prepareDeleteExpiredRoomGenerationsStmt,
		// PlaylistItem statements
		c.prepareGetPlaylistItemsStmt,
		c.prepareGetPlaylistItemPositionStmt,
		c.prepareGetItemsV3Stmt,
		c.prepareGetPlaylistItemStmt,
		c.prepareInsertPlaylistItemStmt,
		c.prepareRemovePlaylistItemStmt,
		c.prepareVotePlaylistItemStmt,
		c.prepareClaimPlaylistItemMetadataRefreshStmt,
		c.prepareSchedulePlaylistItemMetadataRefreshStmt,
		c.prepareApplyProviderMetadataStmt,
		c.prepareDeferPlaylistItemMetadataRefreshStmt,
		c.prepareExpirePlaylistItemMetadataStmt,
		c.prepareUpdatePlaylistItemPlaybackRestrictionStmt,
		// Playlist import statements
		c.prepareCreatePlaylistImportStmt,
		c.prepareCreatePlaylistImportItemsStmt,
		c.prepareDeleteAbandonedPlaylistImportItemsStmt,
		c.prepareProcessNextPlaylistImportStmt,
		c.prepareCompletePlaylistImportItemStmt,
		c.prepareDeletePlaylistImportStmt,
		// Playback statements
		c.prepareGetStoredPlaybackStateV2Stmt,
		c.prepareUpsertPlaybackStateV2Stmt,
		c.prepareAdvancePlaybackV2Stmt,
		c.prepareProcessNextExpiredPlaybackV2Stmt,
		c.prepareTryStartPlaybackV2Stmt,
		// User statements
		c.prepareGetUserStmt,
		c.prepareGetRoomPasswordStmt,
		c.prepareClaimRoomPasswordStmt,
		c.prepareGrantRoomAdminStmt,
		c.prepareClearRoomAdminStmt,
		// Session statements
		c.prepareGetSessionRoomsStmt,
		c.prepareGetChangelogReactionsStmt,
		c.prepareSearchAdminChangelogReactionsStmt,
		c.prepareSetChangelogReactionStmt,
		c.prepareGetOrCreateSessionProfileStmt,
		c.prepareUpdateSessionProfileStmt,
		// Skip vote statements
		c.prepareGetSkipVotesStmt,
		c.prepareHasUserVotedStmt,
		c.prepareAddSkipVoteStmt,
		// Auth token statements
		c.prepareUpsertAuthTokenStmt,
		c.prepareGetAuthProvidersStmt,
		c.prepareDeleteExpiredAuthTokensStmt,
		// Access token statements
		c.prepareUpsertAccessTokenStmt,
		c.prepareGetAccessTokenStmt,
		c.prepareDeleteExpiredAccessTokensStmt,
		c.prepareSavePlaylistAuthorizationStmt,
		c.prepareConsumePlaylistAuthorizationStmt,
		c.prepareSavePendingOAuthStateStmt,
		c.prepareConsumePendingOAuthStateStmt,
		c.prepareDeleteExpiredPendingOAuthStatesStmt,
		c.prepareClaimAndGetExpiredTokenForRefreshStmt,
		// Participant statements
		c.prepareUpdateParticipantStmt,
		c.prepareHasActiveParticipantStmt,
		c.prepareGetActiveParticipantsStmt,
		c.prepareGetActiveListenerCountsStmt,
		c.prepareGetRoomPresenceStmt,
		c.prepareSetRoomHostStmt,
		c.prepareRemoveParticipantStmt,
		c.prepareCleanInactiveParticipantsStmt,
		c.prepareGetStatsV2Stmt,
		// Remote control statements
		c.prepareCreateRemoteControlV2Stmt,
		c.prepareGetRemoteControlByOwnerV2Stmt,
		c.prepareGetRemoteControlV2Stmt,
		c.preparePairRemoteControlV2Stmt,
		c.prepareAuthenticateRemoteControlV2Stmt,
		c.prepareUpdateOwnedRemoteControlV2Stmt,
		c.prepareUpdatePairedRemoteControlV2Stmt,
		c.prepareDeleteRemoteControlStmt,
	}

	for _, prepareStmt := range prepareStatements {
		err := prepareStmt()
		if err != nil {
			closeErr := c.Close()
			if closeErr != nil {
				err = errors.Join(err, closeErr)
			}

			return fmt.Errorf("error preparing statements: %w", err)
		}
	}

	return nil
}

// Close closes the database connection and statements.
func (c *Client) Close() error {
	statements := []*sql.Stmt{
		c.GetRoomV2Statement,
		c.GetRoomByNameV2Statement,
		c.SearchPublicRoomsV3Statement,
		c.GetRoomsV3Statement,
		c.ReserveRoomNameStatement,
		c.ReserveSuggestedRoomNameStatement,
		c.DeleteExpiredRoomNameReservationsStatement,
		c.RoomExistsStatement,
		c.ResolveRoomStatement,
		c.CreateRoomV2Statement,
		c.UpdateRoomV2Statement,
		c.ProcessNextAbandonedHostStatement,
		c.HasActiveRoomGenerationStatement,
		c.CreateGenerationStatement,
		c.CreateGenerationRoomStatement,
		c.GetGenerationStatement,
		c.CreateRoomGenerationStatement,
		c.ProcessNextRoomGenerationStatement,
		c.CompleteRoomGenerationStatement,
		c.FailRoomGenerationStatement,
		c.DeleteExpiredRoomGenerationsStatement,
		c.GetPlaylistItemsStatement,
		c.GetPlaylistItemPositionStatement,
		c.GetItemsV3Statement,
		c.GetPlaylistItemStatement,
		c.InsertPlaylistItemStatement,
		c.RemovePlaylistItemStatement,
		c.VotePlaylistItemStatement,
		c.UpdatePlaylistItemPlaybackRestrictionStatement,
		c.ClaimPlaylistItemMetadataRefreshStatement,
		c.SchedulePlaylistItemMetadataRefreshStatement,
		c.ApplyProviderMetadataStatement,
		c.DeferPlaylistItemMetadataRefreshStatement,
		c.ExpirePlaylistItemMetadataStatement,
		c.CreatePlaylistImportStatement,
		c.CreatePlaylistImportItemsStatement,
		c.DeleteAbandonedPlaylistImportItemsStatement,
		c.ProcessNextPlaylistImportStatement,
		c.CompletePlaylistImportItemStatement,
		c.DeletePlaylistImportStatement,
		c.GetStoredPlaybackStateV2Statement,
		c.UpsertPlaybackStateV2Statement,
		c.AdvancePlaybackV2Statement,
		c.ProcessNextExpiredPlaybackV2Statement,
		c.TryStartPlaybackV2Statement,
		c.GetUserStatement,
		c.GetRoomPasswordStatement,
		c.ClaimRoomPasswordStatement,
		c.GrantRoomAdminStatement,
		c.ClearRoomAdminStatement,
		c.GetSessionRoomsStatement,
		c.GetChangelogReactionsStatement,
		c.SearchAdminChangelogReactionsStatement,
		c.SetChangelogReactionStatement,
		c.GetOrCreateSessionProfileStatement,
		c.UpdateSessionProfileStatement,
		c.GetSkipVotesStatement,
		c.HasUserVotedStatement,
		c.AddSkipVoteStatement,
		c.UpsertAuthTokenStatement,
		c.GetAuthProvidersStatement,
		c.DeleteExpiredAuthTokensStatement,
		c.UpsertAccessTokenStatement,
		c.GetAccessTokenStatement,
		c.DeleteExpiredAccessTokensStatement,
		c.SavePlaylistAuthorizationStatement,
		c.ConsumePlaylistAuthorizationStatement,
		c.SavePendingOAuthStateStatement,
		c.ConsumePendingOAuthStateStatement,
		c.DeleteExpiredPendingOAuthStatesStatement,
		c.ClaimAndGetExpiredTokenForRefreshStatement,
		c.UpdateParticipantStatement,
		c.HasActiveParticipantStatement,
		c.GetActiveParticipantsStatement,
		c.GetActiveListenerCountsStatement,
		c.GetRoomPresenceStatement,
		c.SetRoomHostStatement,
		c.RemoveParticipantStatement,
		c.CleanInactiveParticipantsStatement,
		c.GetStatsV2Statement,
		c.SearchAdminRoomsV2Statement,
		c.GetAdminRoomSummaryStatement,
		c.GetNextRoomNameReviewStatement,
		c.CompleteRoomNameReviewStatement,
		c.UpdateAdminRoomStatement,
		c.DeleteAdminRoomStatement,
		c.RecordMeasurementStatement,
		c.ListMeasurementsStatement,
		c.DeleteExpiredMeasurementsStatement,
		c.GetAdminUserStatement,
		c.GetAdminSessionStatement,
		c.UpdateSessionModeratorStatement,
		c.DeleteSessionModeratorStatement,
		c.GetAdminUserByUsernameStatement,
		c.ListAdminUsersStatement,
		c.CreateAdminUserStatement,
		c.UpdateAdminUserPasswordStatement,
		c.DeleteAdminUserStatement,
		c.CreateSearchUsagesStatement,
		c.ListAdminSearchUsageStatement,
		c.ListAdminRoomSearchUsageStatement,
		c.ModerateRoomStatement,
		c.GetRestrictionStatement,
		c.ListRoomRestrictionsStatement,
		c.ListModerationStatement,
		c.CreateMessageUsageStatement,
		c.ListAdminMessageUsageStatement,
		c.CreateListenerUsageStatement,
		c.ListAdminListenersStatement,
		c.ListAdminListenerUsageStatement,
		c.ListAdminRoomListenerUsageStatement,
		c.CreateRemoteControlV2Statement,
		c.GetRemoteControlByOwnerV2Statement,
		c.GetRemoteControlV2Statement,
		c.PairRemoteControlV2Statement,
		c.AuthenticateRemoteControlV2Statement,
		c.UpdateOwnedRemoteControlV2Statement,
		c.UpdatePairedRemoteControlV2Statement,
		c.DeleteRemoteControlStatement,
	}

	var closeErrors []error

	for _, stmt := range statements {
		if stmt == nil {
			continue
		}

		err := stmt.Close()
		if err != nil {
			closeErrors = append(closeErrors, fmt.Errorf("error closing database statement: %w", err))
		}
	}

	if c.DB != nil {
		err := c.DB.Close()
		if err != nil {
			closeErrors = append(closeErrors, fmt.Errorf("error closing database connection: %w", err))
		}
	}

	err := errors.Join(closeErrors...)
	if err != nil {
		return fmt.Errorf("error closing database client: %w", err)
	}

	return nil
}

// Close on early scan failures as well as normal exhaustion. Each query also
// checks Rows.Err after iteration so driver errors reach the caller.
func closeRows(rows *sql.Rows) {
	err := rows.Close()
	if err != nil {
		log.Printf("error closing database rows: %v", err)
	}
}
