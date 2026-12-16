package internal

import (
	"fmt"
	"strings"
	"time"

	"bashart/backend/capability/generation/api"
)

// Deps is the empty dependency statement.
type Deps struct{}

// T is the polling rule object.
type T struct{}

// New builds the state machine.
func New(deps Deps) (*T, error) { return &T{}, nil }

// Start creates the initial state and applies the fixed defaults.
func (t *T) Start(capability string, declarative bool, providerRequestID string, now time.Time) api.PollState {
	capability = strings.ToLower(strings.TrimSpace(capability))
	interval := api.DefaultPollInterval
	maxNotFound := api.MaxNotFoundMisses
	if capability != "video" && declarative {
		interval = api.NonVideoPollInterval
		maxNotFound = 1
	}
	return api.PollState{
		Capability: capability, Declarative: declarative, ProviderRequestID: strings.TrimSpace(providerRequestID),
		Status: "pending", Interval: interval, Timeout: api.DefaultPollTimeout,
		MaxNotFoundMisses: maxNotFound, MaxMalformedResponses: api.MaxMalformedResponses, MaxDownloadTries: api.MaxDownloadTries,
		StartedAt: now.UTC(), NextPollAt: now.UTC(),
	}
}

func normalize(state api.PollState) api.PollState {
	if state.Interval <= 0 {
		state.Interval = api.DefaultPollInterval
	}
	if state.Timeout <= 0 {
		state.Timeout = api.DefaultPollTimeout
	}
	if state.MaxNotFoundMisses <= 0 {
		state.MaxNotFoundMisses = api.MaxNotFoundMisses
	}
	if state.MaxMalformedResponses <= 0 {
		state.MaxMalformedResponses = api.MaxMalformedResponses
	}
	if state.MaxDownloadTries <= 0 {
		state.MaxDownloadTries = api.MaxDownloadTries
	}
	if state.Status == "" {
		state.Status = "pending"
	}
	return state
}

// Observe advances the state with explicit time.
func (t *T) Observe(state api.PollState, observation api.PollObservation, now time.Time) (api.PollState, error) {
	state = normalize(state)
	if state.Done {
		return state, nil
	}
	now = now.UTC()
	if !state.StartedAt.IsZero() && now.Sub(state.StartedAt) > state.Timeout {
		return state, fmt.Errorf("%w after %s", api.ErrPollTimeout, state.Timeout)
	}
	state.Attempts++
	if observation.Malformed {
		state.MalformedResponses++
		state.NotFoundMisses = 0
		if state.MalformedResponses >= state.MaxMalformedResponses {
			return state, fmt.Errorf("%w: %d consecutive malformed responses", api.ErrPollMalformed, state.MalformedResponses)
		}
	} else if observation.NotFound {
		state.NotFoundMisses++
		state.MalformedResponses = 0
		if state.NotFoundMisses >= state.MaxNotFoundMisses {
			return state, fmt.Errorf("%w: %d consecutive not-found responses", api.ErrPollNotFound, state.NotFoundMisses)
		}
	} else {
		state.NotFoundMisses = 0
		state.MalformedResponses = 0
	}
	if observation.Status != "" {
		state.Status = strings.TrimSpace(observation.Status)
	}
	if observation.Done {
		state.Done = true
		if state.Status == "" || state.Status == "pending" || state.Status == "processing" {
			state.Status = "succeeded"
		}
		state.NextPollAt = time.Time{}
		return state, nil
	}
	if !observation.NotFound && !observation.Malformed && state.Status == "pending" {
		state.Status = "processing"
	}
	state.NextPollAt = now.Add(state.Interval)
	return state, nil
}

// ShouldCreate is false when a provider request id is already known.
func (t *T) ShouldCreate(state api.PollState) bool {
	return strings.TrimSpace(state.ProviderRequestID) == ""
}
