// Package generation is the stateless generation protocol engine: capability
// matching, immutable submission freezing, role-aware operation derivation and
// the polling state machine.
package generation

import "bashart/backend/capability/generation/api"

type (
	Engine            = api.Engine
	ReferenceInput    = api.ReferenceInput
	ResolutionPreset  = api.ResolutionPreset
	InputConstraint   = api.InputConstraint
	OptionConstraint  = api.OptionConstraint
	CapabilitySpec    = api.CapabilitySpec
	SubmissionRequest = api.SubmissionRequest
	FrozenSubmission  = api.FrozenSubmission
	PollState         = api.PollState
	PollObservation   = api.PollObservation
)

const (
	DefaultPollInterval    = api.DefaultPollInterval
	DefaultPollTimeout     = api.DefaultPollTimeout
	NonVideoPollInterval   = api.NonVideoPollInterval
	MaxNotFoundMisses      = api.MaxNotFoundMisses
	MaxMalformedResponses  = api.MaxMalformedResponses
	MaxDownloadTries       = api.MaxDownloadTries
	ResolutionToleranceBPS = api.ResolutionToleranceBPS
)
