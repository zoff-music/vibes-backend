package youtube

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/zoff-music/vibes-backend/monitoring/tracing"

	"github.com/zoff-music/vibes-backend/client"
	"github.com/zoff-music/vibes-backend/internalerror"
	"github.com/zoff-music/vibes-backend/vibe"
)

// GetProviderItem fetches details for a specific video ID
func (c *Client) GetProviderItem(ctx context.Context, id string) (*vibe.ProviderItem, error) {
	span, ctx := tracing.StartSpanFromContext(ctx, "GetProviderItem")
	defer span.End()

	if c.apiKey == "" {
		return nil, fmt.Errorf(
			"error validating youtube API key in GetProviderItem: not configured",
		)
	}

	params := url.Values{}
	params.Set("part", "snippet,contentDetails,status")
	params.Set("id", id)
	params.Set("key", c.apiKey)

	reqData := client.HTTPRequestData{
		Method:  http.MethodGet,
		URL:     fmt.Sprintf("%s/videos", c.Endpoint),
		Payload: &params,
	}

	resp, err := c.HTTPClient.RequestBytes(ctx, reqData)
	if err != nil {
		var statusCodeError internalerror.HTTPStatusCodeError
		if errors.As(err, &statusCodeError) &&
			statusCodeError.StatusCode == http.StatusTooManyRequests {
			return nil, internalerror.ErrProviderQuotaExceeded{
				Err:      fmt.Errorf("error requesting youtube track in GetProviderItem: %w", err),
				Provider: youtubeProvider,
			}
		}

		return nil, fmt.Errorf("error requesting youtube track in GetProviderItem: %w", err)
	}

	var result videoResponse
	err = json.Unmarshal(resp, &result)
	if err != nil {
		return nil, fmt.Errorf("error decoding youtube track in GetProviderItem: %w", err)
	}

	if len(result.Items) == 0 {
		return nil, internalerror.ErrProviderItemNotFound{
			Err: fmt.Errorf("error getting youtube track in GetProviderItem: track %s not found", id),
		}
	}

	item := result.Items[0]
	if item.isGloballyBlocked() {
		return nil, internalerror.ErrProviderItemNotFound{
			Err: fmt.Errorf("error getting youtube track in GetProviderItem: track %s is blocked worldwide", id),
		}
	}
	if item.Status.MadeForKids {
		return nil, internalerror.ErrMadeForKids{
			Err: fmt.Errorf("error getting youtube track in GetProviderItem: made-for-kids videos are not supported"),
		}
	}

	if item.isLiveVideo() {
		return nil, internalerror.ErrLiveVideo{
			Err: fmt.Errorf("error getting youtube track in GetProviderItem: live videos are not supported"),
		}
	}
	durationSeconds, err := youtubeDurationSeconds(item.ContentDetails.Duration)
	if err != nil {
		return nil, fmt.Errorf("error parsing youtube track duration in GetProviderItem: %w", err)
	}
	if vibe.IsLiveVideo(vibe.SourceTypeYouTube, durationSeconds) {
		return nil, internalerror.ErrLiveVideo{
			Err: fmt.Errorf("error getting youtube track in GetProviderItem: live videos are not supported"),
		}
	}

	return &vibe.ProviderItem{
		ID:                  item.ID,
		Source:              vibe.SourceTypeYouTube,
		CategoryID:          item.Snippet.CategoryID,
		ProviderURL:         fmt.Sprintf("https://www.youtube.com/watch?v=%s", item.ID),
		Title:               html.UnescapeString(item.Snippet.Title),
		Publisher:           html.UnescapeString(item.Snippet.ChannelTitle),
		ThumbnailURL:        item.Snippet.Thumbnails.Medium.URL,
		Duration:            item.ContentDetails.Duration,
		DurationSeconds:     durationSeconds,
		PlaybackRestriction: item.playbackRestriction(),
	}, nil
}

type videoResponse struct {
	Items []videoItem `json:"items"`
}

type videoItem struct {
	ID             string              `json:"id"`
	Snippet        videoSnippet        `json:"snippet"`
	ContentDetails videoContentDetails `json:"contentDetails"`
	Statistics     videoStatistics     `json:"statistics"`
	Status         videoStatus         `json:"status"`
}

type videoSnippet struct {
	Title                string           `json:"title"`
	ChannelTitle         string           `json:"channelTitle"`
	CategoryID           string           `json:"categoryId"`
	LiveBroadcastContent string           `json:"liveBroadcastContent"`
	Thumbnails           searchThumbnails `json:"thumbnails"`
}

type videoContentDetails struct {
	Duration          string                  `json:"duration"`
	ContentRating     videoContentRating      `json:"contentRating"`
	RegionRestriction *videoRegionRestriction `json:"regionRestriction"`
}

type videoContentRating struct {
	YouTubeRating string `json:"ytRating"`
}

type videoRegionRestriction struct {
	Allowed []string `json:"allowed"`
	Blocked []string `json:"blocked"`
}

type videoStatus struct {
	Embeddable  bool `json:"embeddable"`
	MadeForKids bool `json:"madeForKids"`
}

func (v videoItem) isLiveVideo() bool {
	return v.Snippet.LiveBroadcastContent == youtubeLiveBroadcastContent ||
		v.Snippet.LiveBroadcastContent == youtubeUpcomingBroadcastContent ||
		v.ContentDetails.Duration == youtubeZeroDuration
}

func (v videoItem) playbackRestriction() string {
	if !v.Status.Embeddable {
		return vibe.PlaybackRestrictionEmbedding
	}

	if v.ContentDetails.ContentRating.YouTubeRating == youtubeAgeRestricted {
		return vibe.PlaybackRestrictionAge
	}
	if v.ContentDetails.RegionRestriction != nil {
		allowedCountryCount := len(v.ContentDetails.RegionRestriction.Allowed)
		blockedCountryCount := len(v.ContentDetails.RegionRestriction.Blocked)
		if allowedCountryCount > 0 &&
			allowedCountryCount <= youtubeRegionRestrictionCountryThreshold {
			return vibe.PlaybackRestrictionRegion
		}
		if blockedCountryCount >= youtubeRegionRestrictionCountryThreshold {
			return vibe.PlaybackRestrictionRegion
		}
	}

	return ""
}

type videoStatistics struct {
	ViewCount string `json:"viewCount"`
	LikeCount string `json:"likeCount"`
}

const youtubeAgeRestricted = "ytAgeRestricted"

const youtubeLiveBroadcastContent = "live"

const youtubeUpcomingBroadcastContent = "upcoming"

const youtubeRegionRestrictionCountryThreshold = 100

// isGloballyBlocked distinguishes worldwide unavailability from regional limits.
// YouTube also represents a worldwide block as an explicitly empty allowed list.
func (v videoItem) isGloballyBlocked() bool {
	restriction := v.ContentDetails.RegionRestriction
	if restriction == nil {
		return false
	}
	if restriction.Allowed != nil {
		return len(restriction.Allowed) == 0
	}
	for _, country := range strings.Fields(youtubeCountryCodes) {
		if !slices.Contains(restriction.Blocked, country) {
			return false
		}
	}
	return true
}

// ISO 3166-1 alpha-2 countries and territories. Require coverage, not a count:
// duplicate or unknown provider codes must never cause a worldwide deletion.
const youtubeCountryCodes = "AD AE AF AG AI AL AM AO AQ AR AS AT AU AW AX AZ BA BB BD BE BF BG BH BI BJ BL BM BN BO BQ BR BS BT BV BW BY BZ CA CC CD CF CG CH CI CK CL CM CN CO CR CU CV CW CX CY CZ DE DJ DK DM DO DZ EC EE EG EH ER ES ET FI FJ FK FM FO FR GA GB GD GE GF GG GH GI GL GM GN GP GQ GR GS GT GU GW GY HK HM HN HR HT HU ID IE IL IM IN IO IQ IR IS IT JE JM JO JP KE KG KH KI KM KN KP KR KW KY KZ LA LB LC LI LK LR LS LT LU LV LY MA MC MD ME MF MG MH MK ML MM MN MO MP MQ MR MS MT MU MV MW MX MY MZ NA NC NE NF NG NI NL NO NP NR NU NZ OM PA PE PF PG PH PK PL PM PN PR PS PT PW PY QA RE RO RS RU RW SA SB SC SD SE SG SH SI SJ SK SL SM SN SO SR SS ST SV SX SY SZ TC TD TF TG TH TJ TK TL TM TN TO TR TT TV TW TZ UA UG UM US UY UZ VA VC VE VG VI VN VU WF WS YE YT ZA ZM ZW"
