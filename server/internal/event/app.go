package event

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/zoff-music/vibes-backend/internalerror"
	"github.com/zoff-music/vibes-backend/monitoring/metrics"
	"github.com/zoff-music/vibes-backend/monitoring/tracing"
	"github.com/zoff-music/vibes-backend/vibe"
)

// AppEvents contains a slice of AppEvent.
type AppEvents []AppEvent

// AppEvent contains the data for an in-app event type.
type AppEvent struct {
	Name        string
	Rate        time.Duration
	SuccessRate time.Duration
	Handler     vibe.AppEventHandler
}

// SubscribeAndListen subscribes to an AppEvent.
// The process-lifetime loop is not traced; each bounded handler invocation
// receives its own span below instead of one lasting more than five minutes.
func (e *AppEvent) SubscribeAndListen(ctx context.Context) {
	timer := time.NewTimer(e.Rate)
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case t := <-timer.C:
			span, handlerCtx := tracing.StartSpanFromContext(ctx, e.Name)
			start := time.Now()
			status := http.StatusOK

			var errExpected internalerror.ErrExpected
			err := e.Handler.Handle(handlerCtx, nil)
			if err != nil && ctx.Err() != nil {
				span.End()
				return
			}
			delay := e.Rate
			switch {
			case errors.As(err, &errExpected):
				status = http.StatusAccepted
			case err != nil:
				status = http.StatusInternalServerError
				log.Printf("%v: %s", t, err.Error())
			case e.SuccessRate > 0:
				delay = e.SuccessRate
			}

			metrics.ObserveTaskDuration(e.Name, time.Since(start).Seconds())
			metrics.ProcessedTask(status, e.Name)
			span.End()
			timer.Reset(delay)
		}
	}
}
