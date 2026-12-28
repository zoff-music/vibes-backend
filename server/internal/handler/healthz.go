package handler

import (
	"log"
	"net/http"
)

// Healthz responds to readiness and liveness probes.
func Healthz() http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, err := w.Write([]byte(http.StatusText(http.StatusOK)))
		if err != nil {
			log.Printf("error writing health check response in Healthz: %v", err)
		}
	}
}
