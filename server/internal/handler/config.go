package handler

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"

	"github.com/zoff-music/vibes-backend/config"
)

// GetProviders handles GET /api/v1/providers
//
//	@Summary	List enabled providers
//	@Tags		config
//	@Produce	json
//	@Success	200	{array}		string
//	@Failure	500	{object}	vibe.ErrorResponse
//	@Router		/api/v1/providers [get]
func GetProviders(cfg *config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		providers := cfg.EnabledProviders()

		body, err := json.Marshal(providers)
		if err != nil {
			handleError(
				w,
				fmt.Errorf("error marshaling providers in GetProviders: %w", err),
				http.StatusInternalServerError,
				true,
			)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		_, writeErr := w.Write(body)
		if writeErr != nil && r.Context().Err() == nil {
			log.Printf("error writing response in GetProviders: %v", writeErr)
		}
	}
}
