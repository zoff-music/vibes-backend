package client

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/zoff-music/vibes-backend/internalerror"
)

func TestHTTPStatusErrors(t *testing.T) {
	type statusTest struct {
		name     string
		status   int
		truncate bool
	}
	tests := []statusTest{
		{"provider denial", http.StatusForbidden, false},
		{"incomplete body", http.StatusBadGateway, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if tt.truncate {
					w.Header().Set("Content-Length", "300")
				}
				w.WriteHeader(tt.status)
				err := json.NewEncoder(w).Encode("private-body")
				if err != nil {
					t.Error(err)
				}
			}))
			t.Cleanup(server.Close)
			client := HTTPClient{Client: server.Client()}
			body, err := client.RequestBytes(t.Context(), HTTPRequestData{URL: server.URL + "?access_token=private-query", Method: http.MethodGet})
			var status internalerror.HTTPStatusCodeError
			if err == nil || body != nil || !errors.As(err, &status) || status.StatusCode != tt.status {
				t.Fatal("upstream status was lost")
			}
			if strings.Contains(err.Error(), "private-") || strings.Contains(status.URL, "private-") {
				t.Fatal("error included provider response or query credentials")
			}
			if tt.truncate != (len(status.ResponseBody) == 0) {
				t.Fatal("only a complete provider body may be used for error classification")
			}
		})
	}
}
