package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/zoff-music/vibes-backend/server/internal/helper"
	"github.com/zoff-music/vibes-backend/vibe"
)

func CreateActivities(analytics vibe.AnalyticsEventCreator, domain string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Header.Get("DNT") == "1" || r.Header.Get("Sec-GPC") == "1" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, analyticsMaxBodyBytes))
		if err != nil {
			handleError(
				w,
				fmt.Errorf("error reading analytics event: %w", err),
				http.StatusRequestEntityTooLarge,
				false,
			)
			return
		}
		var event vibe.AnalyticsEvent
		err = json.Unmarshal(body, &event)
		if err == nil {
			err = event.Validate(domain)
		}
		if err == nil {
			err = event.FillBrowserProperties()
		}
		if err != nil {
			handleError(
				w,
				fmt.Errorf("error validating analytics event: %w", err),
				http.StatusBadRequest,
				false,
			)
			return
		}
		visitor := vibe.AnalyticsVisitor{IP: helper.ClientIP(r), UserAgent: r.UserAgent()}
		result, err := analytics.CreateAnalyticsEvent(r.Context(), event, visitor)
		if err != nil {
			handleError(
				w,
				fmt.Errorf("error creating analytics event: %w", err),
				http.StatusBadGateway,
				true,
			)
			return
		}
		if result.Dropped {
			w.Header().Set("X-Plausible-Dropped", "1")
		}
		w.WriteHeader(http.StatusAccepted)
	}
}

const analyticsMaxBodyBytes = 16 * 1024

// CreateMeasurements receives cumulative public page observations.
//
// @Summary Record a page measurement
// @Tags analytics
// @Accept json
// @Param measurement body vibe.Measurement true "Page measurement"
// @Success 204
// @Failure 400,413,429,500 {object} vibe.ErrorResponse
// @Router /api/v1/measurements [post]
func CreateMeasurements(db vibe.MeasurementRecorder) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Method == http.MethodOptions || r.Header.Get("DNT") == "1" || r.Header.Get("Sec-GPC") == "1" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Header.Get("Sec-Fetch-Site") == "cross-site" || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			handleError(
				w,
				fmt.Errorf("error invalid measurement request"),
				http.StatusBadRequest,
				false,
			)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1024))
		if err != nil {
			handleError(
				w,
				fmt.Errorf("error reading measurement: %w", err),
				http.StatusRequestEntityTooLarge,
				false,
			)
			return
		}
		var measurement vibe.Measurement
		decoder := json.NewDecoder(bytes.NewReader(body))
		decoder.DisallowUnknownFields()
		err = decoder.Decode(&measurement)
		if err != nil || !measurement.Valid() || len(bytes.TrimSpace(body[decoder.InputOffset():])) > 0 {
			handleError(
				w,
				fmt.Errorf("error invalid measurement"),
				http.StatusBadRequest,
				false,
			)
			return
		}
		err = db.RecordMeasurement(r.Context(), measurement)
		if err != nil {
			handleError(
				w,
				fmt.Errorf("error recording measurement: %w", err),
				http.StatusInternalServerError,
				true,
			)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

type CleanupMeasurements struct {
	DB vibe.MeasurementCleaner
}

func (h *CleanupMeasurements) Handle(ctx context.Context, _ []byte) error {
	err := h.DB.DeleteExpiredMeasurements(ctx)
	if err != nil {
		return fmt.Errorf("error deleting expired measurements: %w", err)
	}
	return nil
}
