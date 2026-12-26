package generation

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"bashart/backend/capability/generation/api"
	"bashart/backend/capability/generation/operation"
	"bashart/backend/capability/generation/polling"
	"bashart/backend/capability/generation/reference"
	"bashart/backend/capability/generation/submission"
)

// Module is the generation engine aggregate. It composes only immutable pure
// rule objects; all state is passed in by value.
type Module struct {
	reference  *reference.T
	operation  *operation.T
	submission *submission.T
	polling    *polling.T
	cache      api.ProfileCache
}

// New is the only constructor of capability/generation.
func New(deps api.Deps) (*Module, error) {
	ref, err := reference.New(reference.Deps{})
	if err != nil {
		return nil, err
	}
	op, err := operation.New(operation.Deps{})
	if err != nil {
		return nil, err
	}
	sub, err := submission.New(submission.Deps{})
	if err != nil {
		return nil, err
	}
	poll, err := polling.New(polling.Deps{})
	if err != nil {
		return nil, err
	}
	return &Module{reference: ref, operation: op, submission: sub, polling: poll, cache: deps.Cache}, nil
}

// ParseReferences is the task-reference parser.
func (m *Module) ParseReferences(raw json.RawMessage) ([]api.ReferenceInput, error) {
	return m.reference.ParseTaskReferences(raw)
}

// NormalizeReferenceRole folds canonical frame-role spellings.
func (m *Module) NormalizeReferenceRole(role string) string {
	return m.reference.NormalizeReferenceRole(role)
}

// ReferenceGroupKey returns the task-input bucket for a reference.
func (m *Module) ReferenceGroupKey(ref api.ReferenceInput) string {
	return m.reference.ReferenceGroupKey(ref)
}

// DeriveVideoOperation applies GEN-01 role-aware video operation derivation.
func (m *Module) DeriveVideoOperation(refs []api.ReferenceInput, allowed []string) (string, error) {
	return m.operation.DeriveVideoOperation(refs, allowed)
}

// Freeze validates a profile and returns an immutable submission snapshot.
func (m *Module) Freeze(spec *api.CapabilitySpec, request api.SubmissionRequest, version int64) (api.FrozenSubmission, error) {
	return m.submission.Freeze(spec, request, version)
}

// StartPolling initializes the polling state machine.
func (m *Module) StartPolling(capability string, declarative bool, providerRequestID string, now time.Time) api.PollState {
	return m.polling.Start(capability, declarative, providerRequestID, now)
}

// ObservePolling advances the polling state machine with one observation.
func (m *Module) ObservePolling(state api.PollState, observation api.PollObservation, now time.Time) (api.PollState, error) {
	return m.polling.Observe(state, observation, now)
}

// ShouldCreate reports whether a provider create request is still required.
func (m *Module) ShouldCreate(state api.PollState) bool { return m.polling.ShouldCreate(state) }

var _ api.Engine = (*Module)(nil)

// specIsEmpty reports whether the cached profile spec carries no declared
// capability facts.
func specIsEmpty(spec api.CapabilitySpec) bool {
	return spec.Capability == "" && len(spec.Operations) == 0 && len(spec.Inputs) == 0 &&
		len(spec.Options) == 0 && len(spec.Resolutions) == 0
}

// CacheProfile persists one immutable capability profile copy when the
// composition root wired the optional cache port.
func (m *Module) CacheProfile(ctx context.Context, profile api.CachedProfile) error {
	if m.cache == nil {
		return fmt.Errorf("%w: profile cache is not wired", api.ErrCapabilityUnavailable)
	}
	profile.Capability = strings.ToLower(strings.TrimSpace(profile.Capability))
	if profile.ID == "" || profile.Capability == "" || specIsEmpty(profile.Spec) {
		return fmt.Errorf("%w: cached profile needs id, capability and spec", api.ErrInvalidRequest)
	}
	return m.cache.Put(ctx, profile)
}

// CachedProfile reads one persisted profile by capability and version.
func (m *Module) CachedProfile(ctx context.Context, capability string, version int64) (api.CachedProfile, error) {
	if m.cache == nil {
		return api.CachedProfile{}, fmt.Errorf("%w: profile cache is not wired", api.ErrCapabilityUnavailable)
	}
	return m.cache.Get(ctx, strings.ToLower(strings.TrimSpace(capability)), version)
}

// LatestCachedProfile reads the newest persisted profile for a capability.
func (m *Module) LatestCachedProfile(ctx context.Context, capability string) (api.CachedProfile, error) {
	if m.cache == nil {
		return api.CachedProfile{}, fmt.Errorf("%w: profile cache is not wired", api.ErrCapabilityUnavailable)
	}
	return m.cache.Latest(ctx, strings.ToLower(strings.TrimSpace(capability)))
}
