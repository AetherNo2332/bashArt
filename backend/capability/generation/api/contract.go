// Package api is the contract of capability/generation: the stateless
// capability-matching, reference-role and polling engine. Every unknown model
// or missing capability profile is refused; there is no fail-open default.
package api

import (
	"context"
	"encoding/json"
	"time"
)

const (
	DefaultPollInterval    = 30 * time.Second
	DefaultPollTimeout     = time.Hour
	NonVideoPollInterval   = 2500 * time.Millisecond
	MaxNotFoundMisses      = 3
	MaxMalformedResponses  = 3
	MaxDownloadTries       = 3
	ResolutionToleranceBPS = 250 // 2.5% expressed in basis points
)

// ReferenceInput is the role-aware reference projection GEN-01..03 operates on.
type ReferenceInput struct {
	Kind string `json:"kind"`
	Role string `json:"role,omitempty"`
	ID   string `json:"id"`
}

// ResolutionPreset is a declared width/height pair.
type ResolutionPreset struct {
	Name   string `json:"name"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

// InputConstraint bounds the count of a reference kind.
type InputConstraint struct {
	Min int `json:"min"`
	Max int `json:"max"`
}

// OptionConstraint declares the accepted values/range of one request option.
type OptionConstraint struct {
	Values []any    `json:"values,omitempty"`
	Min    *float64 `json:"min,omitempty"`
	Max    *float64 `json:"max,omitempty"`
	Step   *float64 `json:"step,omitempty"`
}

// CapabilitySpec is the published capability profile a route must match.
type CapabilitySpec struct {
	Version     int                         `json:"version"`
	Capability  string                      `json:"capability"`
	Operations  []string                    `json:"operations"`
	Inputs      map[string]InputConstraint  `json:"inputs,omitempty"`
	Options     map[string]OptionConstraint `json:"options,omitempty"`
	Resolutions []ResolutionPreset          `json:"resolutions,omitempty"`
}

// SubmissionRequest is the request facts a frozen submission is built from.
type SubmissionRequest struct {
	Capability string           `json:"capability"`
	Model      string           `json:"model"`
	Operation  string           `json:"operation,omitempty"`
	Resolution string           `json:"resolution,omitempty"`
	Width      int              `json:"width,omitempty"`
	Height     int              `json:"height,omitempty"`
	References []ReferenceInput `json:"references,omitempty"`
	Options    map[string]any   `json:"options,omitempty"`
}

// FrozenSubmission is a deep, immutable snapshot; consumers persist it beside
// the task so later catalog edits cannot change what was submitted.
type FrozenSubmission struct {
	Capability        string           `json:"capability"`
	Model             string           `json:"model"`
	Operation         string           `json:"operation"`
	Resolution        string           `json:"resolution,omitempty"`
	Width             int              `json:"width"`
	Height            int              `json:"height"`
	PixelCount        int64            `json:"pixel_count"`
	References        []ReferenceInput `json:"references,omitempty"`
	Options           map[string]any   `json:"options,omitempty"`
	Spec              CapabilitySpec   `json:"spec"`
	CapabilityVersion int64            `json:"capability_version"`
	Fingerprint       string           `json:"fingerprint"`
}

// PollState is the durable polling state machine snapshot.
type PollState struct {
	Capability            string        `json:"capability"`
	Declarative           bool          `json:"declarative"`
	ProviderRequestID     string        `json:"provider_request_id"`
	Status                string        `json:"status"`
	Done                  bool          `json:"done"`
	Attempts              int           `json:"attempts"`
	NotFoundMisses        int           `json:"not_found_misses"`
	MalformedResponses    int           `json:"malformed_responses"`
	MaxNotFoundMisses     int           `json:"max_not_found_misses"`
	MaxMalformedResponses int           `json:"max_malformed_responses"`
	MaxDownloadTries      int           `json:"max_download_tries"`
	Interval              time.Duration `json:"interval"`
	Timeout               time.Duration `json:"timeout"`
	StartedAt             time.Time     `json:"started_at"`
	NextPollAt            time.Time     `json:"next_poll_at"`
}

// PollObservation is one classified upstream poll result.
type PollObservation struct {
	NotFound  bool   `json:"not_found,omitempty"`
	Malformed bool   `json:"malformed,omitempty"`
	Done      bool   `json:"done,omitempty"`
	Status    string `json:"status,omitempty"`
}

// CachedProfile is one immutable capability-profile projection persisted by a
// consumer. It is not a task snapshot and contains no credentials.
type CachedProfile struct {
	ID                string         `json:"id"`
	Capability        string         `json:"capability"`
	CapabilityVersion int64          `json:"capability_version"`
	Spec              CapabilitySpec `json:"spec"`
	CreatedAt         time.Time      `json:"created_at"`
}

// ProfileCache is the optional persistence port for immutable profile copies.
type ProfileCache interface {
	Put(ctx context.Context, profile CachedProfile) error
	Get(ctx context.Context, capability string, version int64) (CachedProfile, error)
	Latest(ctx context.Context, capability string) (CachedProfile, error)
}

// Engine is the pure generation facade consumed by task/assembly.
type Engine interface {
	ParseReferences(raw json.RawMessage) ([]ReferenceInput, error)
	NormalizeReferenceRole(role string) string
	ReferenceGroupKey(ref ReferenceInput) string
	DeriveVideoOperation(refs []ReferenceInput, allowed []string) (string, error)
	Freeze(spec *CapabilitySpec, request SubmissionRequest, capabilityVersion int64) (FrozenSubmission, error)
	StartPolling(capability string, declarative bool, providerRequestID string, now time.Time) PollState
	ObservePolling(state PollState, observation PollObservation, now time.Time) (PollState, error)
	ShouldCreate(state PollState) bool
}
