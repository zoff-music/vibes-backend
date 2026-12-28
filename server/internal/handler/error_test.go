package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/zoff-music/vibes-backend/internalerror"
)

func TestHandleErrorCancellation(t *testing.T) {
	type testCase struct {
		name   string
		err    error
		status int
		logged bool
	}
	tests := []testCase{
		{name: "canceled", err: context.Canceled, status: 499},
		{name: "wrapped cancellation", err: fmt.Errorf("error fetching stats: %w", context.Canceled), status: 499},
		{name: "deadline remains a failure", err: context.DeadlineExceeded, status: 500, logged: true},
		{name: "other failure remains visible", err: fmt.Errorf("error fetching stats"), status: 500, logged: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var output bytes.Buffer
			previous := log.Writer()
			log.SetOutput(&output)
			t.Cleanup(func() { log.SetOutput(previous) })
			response := httptest.NewRecorder()

			handleError(
				response,
				tt.err,
				http.StatusInternalServerError,
				true,
			)

			if response.Code != tt.status {
				t.Fatalf("status = %d, want %d", response.Code, tt.status)
			}
			if (output.Len() > 0) != tt.logged {
				t.Fatalf("logged = %v, want %v", output.Len() > 0, tt.logged)
			}
			if !tt.logged && response.Body.Len() != 0 {
				t.Fatal("cancellation wrote an error body")
			}
		})
	}
}

func TestHandleErrorPropagation(t *testing.T) {
	type testCase struct {
		name       string
		propagate  bool
		status     int
		wantPublic bool
	}
	tests := []testCase{
		{name: "explicit public error", propagate: true, status: http.StatusForbidden, wantPublic: true},
		{name: "private error", status: http.StatusForbidden},
		{name: "non-error status", propagate: true, status: http.StatusOK},
		{name: "out of range status", propagate: true, status: 600},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			wrapped := internalerror.ErrorCodeWrapper{
				Err:        fmt.Errorf("error reading private details"),
				StatusCode: tt.status,
				ResponseBody: internalerror.ErrorCodeResponseBody{
					Error: "forbidden", Message: "Access denied", Propagate: tt.propagate,
				},
			}
			response := httptest.NewRecorder()
			handleError(
				response,
				fmt.Errorf("error authorizing request: %w", wrapped),
				http.StatusInternalServerError,
				false,
			)
			if response.Header().Get("Content-Type") != "application/json" || bytes.Contains(response.Body.Bytes(), []byte("private details")) {
				t.Fatal("incorrect content type or exposed internal cause")
			}

			var body internalerror.ErrorCodeResponseBody
			err := json.Unmarshal(response.Body.Bytes(), &body)
			if err != nil {
				t.Fatal(err)
			}
			preserve := response.Header().Get("X-preserve-error")
			if tt.wantPublic {
				want := wrapped.ResponseBody
				want.Namespace = "vibes-backend"
				if response.Code != tt.status || preserve != "1" || body != want {
					t.Fatalf("unexpected public error %d %q %+v", response.Code, preserve, body)
				}
				return
			}
			want := internalerror.ErrorCodeResponseBody{Error: "something went wrong"}
			if response.Code != http.StatusInternalServerError || preserve != "" || body != want {
				t.Fatalf("unexpected private error %d %q %+v", response.Code, preserve, body)
			}
		})
	}
}
