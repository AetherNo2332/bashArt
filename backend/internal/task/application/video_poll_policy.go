package application

import (
	"context"
	"errors"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/generation/polling"
	"yingce/backend/internal/provider"
)

// VideoPollPolicy returns the shared provider polling policy. Channel-slot
// failures stay caller-classified so task application keeps no platform import.
func VideoPollPolicy(channelSlotFailure func(error) bool) polling.Policy {
	return polling.Policy{
		InitialDelay:          polling.DefaultInterval,
		Interval:              polling.DefaultInterval,
		MaxNotFoundMisses:     3,
		MaxMalformedResponses: 3,
		MaxDownloadTries:      3,
		RetryTransient:        true,
		Sleep:                 polling.SleepContext,
		Notify:                notifyVideoPollEvent,
		Translate: func(err error) error {
			return translateVideoPollError(err, channelSlotFailure)
		},
	}
}

func translateVideoPollError(err error, channelSlotFailure func(error) bool) error {
	var recovery *MediaRecoveryError
	if errors.As(err, &recovery) {
		return &polling.UnretryableSignal{Cause: err}
	}
	var httpErr provider.HTTPError
	if errors.As(err, &httpErr) {
		return &polling.HTTPStatusError{StatusCode: httpErr.StatusCode, Status: httpErr.Status, Body: httpErr.Body, RetryAfter: httpErr.RetryAfter, Cause: err}
	}
	var decode provider.ResponseDecodeError
	if errors.As(err, &decode) {
		return &polling.ResponseDecodeError{Cause: err}
	}
	var circuit provider.CircuitOpenError
	if errors.As(err, &circuit) {
		return &polling.RetryableSignal{Cause: err}
	}
	if channelSlotFailure != nil && channelSlotFailure(err) {
		return &polling.RetryableSignal{Cause: err}
	}
	return err
}

func notifyVideoPollEvent(ctx context.Context, _ string, event polling.Event, eventErr error) {
	_, effects, ok := generation.ExecutionFromContext(ctx)
	if !ok || effects.Lifecycle == nil {
		return
	}
	effects.Lifecycle.NotifyPoll(ctx, string(event), eventErr)
}
