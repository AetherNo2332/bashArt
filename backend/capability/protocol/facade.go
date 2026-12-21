// Package protocol is the pure protocol-translation capability. Adapters are
// values registered at construction and the registry is immutable after New.
package protocol

import "bashart/backend/capability/protocol/api"

type (
	Adapter                  = api.Adapter
	Registry                 = api.Registry
	Metadata                 = api.Metadata
	CapabilitySpec           = api.CapabilitySpec
	FieldSpec                = api.FieldSpec
	CapabilityProvider       = api.CapabilityProvider
	Capability               = api.Capability
	Surface                  = api.Surface
	Status                   = api.Status
	MediaReference           = api.MediaReference
	OutputOptions            = api.OutputOptions
	Message                  = api.Message
	GenerationRequest        = api.GenerationRequest
	RequestContext           = api.RequestContext
	PollContext              = api.PollContext
	RequestSpec              = api.RequestSpec
	RequestFilePart          = api.RequestFilePart
	CreateResult             = api.CreateResult
	PollResult               = api.PollResult
	Result                   = api.Result
	AgentRequestContext      = api.AgentRequestContext
	AgentResult              = api.AgentResult
	RequestAwareCreateParser = api.RequestAwareCreateParser
	AgentAdapter             = api.AgentAdapter
	AgentCapability          = api.AgentCapability
	ResultAdapter            = api.ResultAdapter
	ResultCapability         = api.ResultCapability
	MediaUploadAdapter       = api.MediaUploadAdapter
)

const (
	CapabilityText  = api.CapabilityText
	CapabilityImage = api.CapabilityImage
	CapabilityVideo = api.CapabilityVideo
	CapabilityAudio = api.CapabilityAudio

	SurfaceAdminSystemChannel = api.SurfaceAdminSystemChannel

	StatusPending    = api.StatusPending
	StatusProcessing = api.StatusProcessing
	StatusSucceeded  = api.StatusSucceeded
	StatusFailed     = api.StatusFailed
	StatusCancelled  = api.StatusCancelled
)
