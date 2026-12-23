// axis: generation.polling | root: T

package polling

import (
	"time"

	"bashart/backend/capability/generation/api"
	"bashart/backend/capability/generation/polling/internal"
)

// Deps is empty: time is explicit in every call.
type Deps struct{}

// T is the stateless polling state machine.
type T struct {
	inner *internal.T
}

// New builds the state machine.
func New(deps Deps) (*T, error) {
	inner, err := internal.New(internal.Deps{})
	if err != nil {
		return nil, err
	}
	return &T{inner: inner}, nil
}

// Start initializes a poll state with the video/non-video defaults. A non-empty
// ProviderRequestID marks a resumed poll and makes ShouldCreate false.
func (t *T) Start(capability string, declarative bool, providerRequestID string, now time.Time) api.PollState {
	return t.inner.Start(capability, declarative, providerRequestID, now)
}

// Observe advances one classified poll observation, enforcing timeout and the
// not-found/malformed response miss limits.
func (t *T) Observe(state api.PollState, observation api.PollObservation, now time.Time) (api.PollState, error) {
	return t.inner.Observe(state, observation, now)
}

// ShouldCreate is false whenever a provider request id is already known.
func (t *T) ShouldCreate(state api.PollState) bool { return t.inner.ShouldCreate(state) }
