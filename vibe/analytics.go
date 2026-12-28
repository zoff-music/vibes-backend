package vibe

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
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
