package vibe

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"
)

type AddPlaylistResult struct {
	ImportID    string `json:"importId"`
	QueuedCount int    `json:"queuedCount"`
}

type PlaylistImport struct {
	ID           string
	RoomID       string
	AddedBy      string
	NextPosition int
	Attempts     int
	Exhausted    bool
	PlaylistItem PlaylistItem
}

type PlaylistImportCreator interface {
	CreatePlaylistImportItems(ctx context.Context, importID string, playlistItems []PlaylistItem) error
	CreatePlaylistImport(ctx context.Context, importID string, roomID string, userID string, count int) error
	DeletePlaylistImport(ctx context.Context, importID string) error
}

type AbandonedPlaylistImportItemDeleter interface {
	DeleteAbandonedPlaylistImportItems(ctx context.Context) error
}

type PlaylistImportProcessor interface {
	GetPlaylistItems(ctx context.Context, roomID string) ([]PlaylistItem, error)
	ProcessNextPlaylistImport(
		ctx context.Context,
		retryAfter time.Duration,
	) (*PlaylistImport, error)
	CompletePlaylistImportItem(ctx context.Context, importID string, position int) error
	DeletePlaylistImport(ctx context.Context, importID string) error
	AddImportedPlaylistItem(ctx context.Context, item *PlaylistItem) (*AddPlaylistItemResult, error)
	StartPlaylistPlayback(ctx context.Context, roomID string) (*PlaybackStateV2, error)
}

func ResolveSoundCloudPlaylistURL(value string) (string, error) {
	providerURL, err := url.Parse(value)
	if err != nil {
		return "", fmt.Errorf("error parsing soundcloud playlist URL: %w", err)
	}

	hostname := strings.ToLower(providerURL.Hostname())
	isSoundCloudHost := hostname == "soundcloud.com" ||
		strings.HasSuffix(hostname, ".soundcloud.com")
	pathSegments := strings.Split(strings.Trim(providerURL.Path, "/"), "/")
	isShortLink := hostname == "on.soundcloud.com" && len(pathSegments) >= 1
	isPlaylist := len(pathSegments) >= 3 && pathSegments[1] == "sets"
	if providerURL.Scheme != "https" ||
		!isSoundCloudHost ||
		providerURL.User != nil ||
		(!isShortLink && !isPlaylist) {
		return "", fmt.Errorf("error validating soundcloud playlist URL")
	}

	providerURL.RawQuery = ""
	providerURL.Fragment = ""

	url := providerURL.String()
	return url, nil
}

type ProviderMetadata struct {
	Item        ProviderItem `json:"item"`
	Unavailable bool         `json:"unavailable"`
	CheckedAt   time.Time    `json:"checkedAt"`
}

type ProviderMetadataLookup struct {
	Metadata ProviderMetadata
	Token    string
}

type MetadataRefreshNotifier interface {
	RoomBatchEventV3Notifier
	ProviderMetadataCache
}

type ProviderMetadataCache interface {
	GetOrClaimMetadata(ctx context.Context, provider, sourceID string, force bool) (*ProviderMetadataLookup, error)
	CompleteMetadata(ctx context.Context, provider, sourceID, token string, metadata ProviderMetadata, lifetime time.Duration) (bool, error)
	ReleaseMetadata(ctx context.Context, provider, sourceID, token string) error
}

// PlaylistItemMetadataRefresh leases one provider resource across all queues.
type PlaylistItemMetadataRefresh struct {
	Force      bool
	LeaseUntil time.Time
	Provider   string
	SourceID   string
}

type MetadataAffectedRooms struct {
	RoomIDs []string
}

func (r *MetadataAffectedRooms) IsEmpty() bool {
	return len(r.RoomIDs) == 0
}

type PlaylistItemMetadataExpiry struct {
	RoomID string
}

type PlaylistItemMetadataExpiryFetcher interface {
	ExpirePlaylistItemMetadata(ctx context.Context) (*PlaylistItemMetadataExpiry, error)
	PlaylistItemsFetcher
	PlaybackV2Fetcher
}

type PlaylistItemMetadataRefreshStorage interface {
	ClaimPlaylistItemMetadataRefresh(
		ctx context.Context,
		provider string,
		retryAfter time.Duration,
	) (*PlaylistItemMetadataRefresh, error)
	ApplyProviderMetadata(
		ctx context.Context,
		refresh PlaylistItemMetadataRefresh,
		metadata ProviderMetadata,
		refreshInterval time.Duration,
	) (*MetadataAffectedRooms, error)
	DeferPlaylistItemMetadataRefresh(ctx context.Context, refresh PlaylistItemMetadataRefresh, retryAfter time.Duration) error
	PlaylistItemsFetcher
	PlaybackV2Fetcher
}

// PlaylistItem is one room queue entry, not the underlying provider resource.
type PlaylistItem struct {
	ID                  string    `json:"id"`
	RoomID              string    `json:"-"`
	SourceType          string    `json:"sourceType"`
	SourceID            string    `json:"sourceId"`
	ProviderURL         string    `json:"providerUrl,omitempty"`
	Title               string    `json:"title"`
	Publisher           string    `json:"publisher,omitempty"`
	ThumbnailURL        string    `json:"thumbnailUrl"`
	Duration            int       `json:"duration"`
	AddedBySessionID    string    `json:"-"`
	AddedBy             string    `json:"addedBy,omitempty"`
	AddedAt             time.Time `json:"addedAt"`
	VoteCount           int       `json:"voteCount"`
	PlaybackRestriction string    `json:"playbackRestriction,omitempty"`
}

func (p *PlaylistItem) IsEmpty() bool {
	return p.ID == ""
}

type PlaylistItemsFetcher interface {
	GetPlaylistItems(ctx context.Context, roomID string) ([]PlaylistItem, error)
}

type PlaylistItemPositionFetcher interface {
	GetPlaylistItemPosition(ctx context.Context, roomID, playlistItemID string) (*PlaylistItemPositionUpdate, error)
}

type PlaylistItemFetcher interface {
	GetPlaylistItem(ctx context.Context, roomID string, playlistItemID string) (*PlaylistItem, error)
}

type AddPlaylistItemRequest struct {
	SourceType  string `json:"sourceType"`
	SourceID    string `json:"sourceId"`
	ProviderURL string `json:"providerUrl,omitempty"`
	Title       string `json:"title"`
	Publisher   string `json:"publisher,omitempty"`
	Thumbnail   string `json:"thumbnailUrl"`
	Duration    int    `json:"duration"`
}

type AddPlaylistItemResult struct {
	PlaylistItem PlaylistItem `json:"playlistItem"`
	Outcome      string       `json:"outcome"`
}

func (r AddPlaylistItemRequest) CanonicalProviderURL() (string, error) {
	if r.SourceType == SourceTypeYouTube {
		providerURL := fmt.Sprintf("https://www.youtube.com/watch?v=%s", r.SourceID)
		return providerURL, nil
	}

	if r.SourceType != SourceTypeSoundCloud || r.ProviderURL == "" {
		return "", nil
	}

	providerURL, err := url.Parse(r.ProviderURL)
	if err != nil {
		return "", fmt.Errorf("error parsing soundcloud provider URL: %w", err)
	}

	hostname := strings.ToLower(providerURL.Hostname())
	isSoundCloudHost := hostname == "soundcloud.com" ||
		strings.HasSuffix(hostname, ".soundcloud.com")
	pathSegments := strings.Split(strings.Trim(providerURL.Path, "/"), "/")
	if providerURL.Scheme != "https" ||
		!isSoundCloudHost ||
		providerURL.User != nil ||
		len(pathSegments) < 2 {
		return "", fmt.Errorf("error validating soundcloud provider URL")
	}

	url := providerURL.String()
	return url, nil
}

type PlaylistItemAdder interface {
	AddPlaylistItem(ctx context.Context, item *PlaylistItem) (*AddPlaylistItemResult, error)
}

type PlaylistItemRemover interface {
	RemovePlaylistItem(ctx context.Context, roomID, playlistItemID string) error
}

type PlaylistItemVoter interface {
	VotePlaylistItem(ctx context.Context, roomID, playlistItemID, userID string) error
}

type PlaylistItemQueueAdder interface {
	SessionProfileFetcherCreator
	PlaylistItemAdder
	PlaylistItemPositionFetcher
	RoomV2Fetcher
	PlaybackV2Controller
}

type PlaylistItemQueueRemover interface {
	SessionProfileFetcherCreator
	PlaylistItemFetcher
	PlaylistItemRemover
	PlaylistItemsFetcher
	RoomV2Fetcher
}

type PlaylistItemQueueVoter interface {
	SessionProfileFetcherCreator
	RoomV2Fetcher
	PlaylistItemVoter
	PlaylistItemPositionFetcher
}

type ProviderPlaylist struct {
	ID                      string         `json:"id"`
	Source                  string         `json:"source"`
	Title                   string         `json:"title,omitempty"`
	Items                   []ProviderItem `json:"items"`
	Truncated               bool           `json:"truncated"`
	SkippedEmbeddingCount   int            `json:"skippedEmbeddingCount"`
	SkippedMadeForKidsCount int            `json:"skippedMadeForKidsCount"`
	SkippedRoomTypeCount    int            `json:"skippedRoomTypeCount"`
}

// MarshalJSON preserves empty collections in the public JSON contract.
func (v ProviderPlaylist) MarshalJSON() ([]byte, error) {
	type payload ProviderPlaylist
	result := payload(v)

	if result.Items == nil {
		result.Items = make([]ProviderItem, 0)
	}

	body, err := json.Marshal(result)
	if err != nil {
		return nil, fmt.Errorf("error marshaling ProviderPlaylist: %w", err)
	}

	return body, nil
}

func (p *ProviderPlaylist) IsEmpty() bool {
	return p.ID == ""
}

type VerifiedPlaylistItemsCacher interface {
	CacheVerifiedPlaylistItems(ctx context.Context, source string, items []ProviderItem) ([]ProviderItem, error)
}

type ProviderPlaylistFetcher interface {
	GetProviderPlaylist(ctx context.Context, id string, roomType RoomType, accessToken string) (*ProviderPlaylist, error)
}

type ProviderPlaylistResolver interface {
	ResolveProviderPlaylist(ctx context.Context, providerURL string, accessToken string) (*ProviderPlaylist, error)
}

func ResolveSoundCloudTrackURL(value string) (string, error) {
	providerURL, err := url.Parse(value)
	if err != nil {
		return "", fmt.Errorf("error parsing soundcloud track URL: %w", err)
	}

	hostname := strings.ToLower(providerURL.Hostname())
	isSoundCloudHost := hostname == "soundcloud.com" ||
		strings.HasSuffix(hostname, ".soundcloud.com")
	pathSegments := strings.Split(strings.Trim(providerURL.Path, "/"), "/")
	isShortLink := hostname == "on.soundcloud.com" && len(pathSegments) >= 1
	if providerURL.Scheme != "https" ||
		!isSoundCloudHost ||
		providerURL.User != nil ||
		(!isShortLink && len(pathSegments) < 2) {
		return "", fmt.Errorf("error validating soundcloud track URL")
	}

	providerURL.RawQuery = ""
	providerURL.Fragment = ""

	url := providerURL.String()
	return url, nil
}

const AddPlaylistItemOutcomeAdded = "added"

const AddPlaylistItemOutcomeDuplicateVoted = "duplicate_voted"

const AddPlaylistItemOutcomeDuplicateAlreadyVoted = "duplicate_already_voted"

const PlaybackRestrictionAge = "age"

const PlaybackRestrictionRegion = "region"

const PlaybackRestrictionEmbedding = "embedding"
