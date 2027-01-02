package vibe

import (
	"context"
	"encoding/json"
	"fmt"
	"math/bits"
	"net/url"
	"slices"
	"strings"

	"github.com/google/uuid"
)

// AnalyticsEvent follows the official Plausible browser tracker's wire format.
type AnalyticsEvent struct {
	Name        string                     `json:"n"`
	URL         string                     `json:"u"`
	Domain      string                     `json:"d"`
	Referrer    string                     `json:"r,omitempty"`
	Properties  map[string]json.RawMessage `json:"p,omitempty"`
	Interactive *bool                      `json:"i,omitempty"`
	Version     int                        `json:"v,omitempty"`
	HashMode    int                        `json:"h,omitempty"`
	ScrollDepth int                        `json:"sd,omitempty"`
	Engagement  int64                      `json:"e,omitempty"`
	Revenue     json.RawMessage            `json:"$,omitempty"`
}

func (e *AnalyticsEvent) Validate(domain string) error {
	if e.Domain != domain || strings.TrimSpace(e.Name) == "" || len(e.Name) > 120 {
		return fmt.Errorf("error validating analytics event: invalid domain or name")
	}
	page, err := url.Parse(e.URL)
	if err != nil {
		return fmt.Errorf("error parsing analytics URL: %w", err)
	}
	if page.Scheme != "https" || page.Host != domain || page.User != nil {
		return fmt.Errorf("error validating analytics URL: invalid origin")
	}
	return nil
}

// Plausible discards empty or whitespace-only custom properties.
func (e *AnalyticsEvent) HasSurface() bool {
	return e.stringProperty("surface") != ""
}

func (e *AnalyticsEvent) stringProperty(name string) string {
	raw := e.Properties[name]
	if raw == nil {
		return ""
	}
	var value string
	err := json.Unmarshal(raw, &value)
	if err != nil {
		return ""
	}
	trimmed := strings.TrimSpace(value)
	return trimmed
}

// FillBrowserProperties handles tabs still running the original web and admin
// bundles. Only the browser tracker sends a script version. Room URLs alone
// cannot identify a client because native apps, embeds and Cast share them.
func (e *AnalyticsEvent) FillBrowserProperties() error {
	if e.Version <= 0 || e.HasSurface() {
		return nil
	}
	platform := e.stringProperty("app_platform")
	if platform != "" && platform != "browser" {
		return nil
	}

	page, err := url.Parse(e.URL)
	if err != nil {
		return fmt.Errorf("error parsing analytics URL for browser properties: %w", err)
	}
	surface := "web"
	if page.Path == "/admin" || strings.HasPrefix(page.Path, "/admin/") {
		surface = "admin"
	}

	if e.Properties == nil {
		e.Properties = make(map[string]json.RawMessage)
	}
	for key, value := range map[string]string{"surface": surface, "app_platform": "browser"} {
		encoded, err := json.Marshal(value)
		if err != nil {
			return fmt.Errorf("error marshaling analytics property %s: %w", key, err)
		}
		e.Properties[key] = encoded
	}
	return nil
}

type AnalyticsVisitor struct {
	IP        string
	UserAgent string
}

type AnalyticsResult struct {
	Dropped bool
}

type AnalyticsEventCreator interface {
	CreateAnalyticsEvent(ctx context.Context, event AnalyticsEvent, visitor AnalyticsVisitor) (*AnalyticsResult, error)
}

// Measurement is a cumulative snapshot for one view of a public page.
// IDs are random, temporary browser identifiers, never application identities.
type Measurement struct {
	ViewID    uuid.UUID `json:"viewId"`
	VisitID   uuid.UUID `json:"visitId"`
	Entry     string    `json:"entry"`
	Page      string    `json:"page"`
	Source    string    `json:"source"`
	Device    string    `json:"device"`
	Variant   string    `json:"variant"`
	ActiveMS  int       `json:"activeMs"`
	Depth     int       `json:"depth"`
	Present   int       `json:"present"`
	Seen      int       `json:"seen"`
	Clicked   int       `json:"clicked"`
	Clicks    int       `json:"clicks"`
	Submitted bool      `json:"submitted"`
	Created   bool      `json:"created"`
}

func (m Measurement) Valid() bool {
	if m.ViewID.Version() != 4 || m.VisitID.Version() != 4 || m.ViewID == m.VisitID ||
		m.ViewID.Variant() != uuid.RFC4122 || m.VisitID.Variant() != uuid.RFC4122 {
		return false
	}
	for _, page := range []string{m.Page, m.Entry} {
		switch page {
		case "home", "listening", "watching", "queue", "videos", "cinema", "apps", "rooms", "faq", "explore", "create":
		default:
			return false
		}
	}
	if m.Page == "create" {
		switch m.Variant {
		case "", "control", "shortcut", "start-v1-control", "start-v1-shortcut":
		default:
			return false
		}
	} else if m.Variant != "" || m.Submitted || m.Created {
		return false
	}
	// Each bit is a fixed placement. A click implies an impression.
	return slices.Contains([]string{"direct", "google", "search", "referral", "internal"}, m.Source) &&
		(m.Device == "narrow" || m.Device == "wide") &&
		m.ActiveMS >= 0 && m.ActiveMS <= 1800000 && m.Depth >= 0 && m.Depth <= 100 &&
		m.Present >= 0 && m.Present <= 8191 && m.Seen&m.Present == m.Seen && m.Clicked&m.Seen == m.Clicked &&
		m.Clicks >= bits.OnesCount(uint(m.Clicked)) && m.Clicks <= 10000 &&
		(!m.Created || m.Submitted)
}

type MeasurementSearch struct {
	Days   int
	Offset int
	Source string
	Device string
	Entry  string
}

// MeasurementGroup holds aggregates only. Placement rows count distinct
// views with an impression or a click, even if a control was clicked twice.
type MeasurementGroup struct {
	Kind          string `json:"kind"`
	Label         string `json:"label"`
	Slot          int    `json:"slot"`
	Visits        int    `json:"visits"`
	Setup         int    `json:"setup"`
	Submitted     int    `json:"submitted"`
	Created       int    `json:"created"`
	Views         int    `json:"views"`
	ActiveMS      int64  `json:"activeMs"`
	Clicks        int    `json:"clicks"`
	Quarter       int    `json:"quarter"`
	Half          int    `json:"half"`
	ThreeQuarters int    `json:"threeQuarters"`
	End           int    `json:"end"`
	Impressions   int    `json:"impressions"`
	Clicked       int    `json:"clicked"`
}

type MeasurementRecorder interface {
	RecordMeasurement(ctx context.Context, measurement Measurement) error
}

type MeasurementFetcher interface {
	ListMeasurements(ctx context.Context, search MeasurementSearch) ([]MeasurementGroup, error)
}

type MeasurementCleaner interface {
	DeleteExpiredMeasurements(ctx context.Context) error
}
