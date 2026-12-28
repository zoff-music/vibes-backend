package handler

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"

	"github.com/zoff-music/vibes-backend/internalerror"
	"github.com/zoff-music/vibes-backend/vibe"
)

func handleError(
	w http.ResponseWriter,
	err error,
	statusCode int,
	shouldLog bool,
) {
	if errors.Is(err, context.Canceled) {
		w.WriteHeader(statusClientClosedRequest)
		return
	}

	if shouldLog {
		log.Println(strconv.Quote(err.Error()))
	}

	w.Header().Set("Content-Type", "application/json")

	var body []byte
	var marshalErr error
	var publicError internalerror.ErrorCodeWrapper
	if errors.As(err, &publicError) && publicError.ResponseBody.Propagate &&
		publicError.StatusCode >= 400 && publicError.StatusCode <= 599 {
		body, marshalErr = publicError.GetResponseBody()
		if marshalErr != nil {
			log.Printf("error encoding public error response in handleError: %v", marshalErr)
		} else {
			w.Header().Set("X-preserve-error", "1")
			statusCode = publicError.StatusCode
		}
	}
	if body == nil || marshalErr != nil {
		body, marshalErr = json.Marshal(vibe.ErrorResponse{Error: "something went wrong"})
		if marshalErr != nil {
			log.Printf("error encoding fallback response in handleError: %v", marshalErr)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
	}

	w.WriteHeader(statusCode)
	_, writeErr := w.Write(body)
	if writeErr != nil && !errors.Is(writeErr, context.Canceled) {
		log.Printf("error writing HTTP error response in handleError: %v", writeErr)
	}
}

const statusClientClosedRequest = 499
