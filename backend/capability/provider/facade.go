// Package provider owns the explicit built-in protocol adapters (text, image,
// video, audio) and the neutral Fetch-based transport executor.
package provider

import (
	protocolapi "bashart/backend/capability/protocol/api"
	providerapi "bashart/backend/capability/provider/api"
)

type (
	ExecuteRequest      = providerapi.ExecuteRequest
	ExecuteResult       = providerapi.ExecuteResult
	QueryTaskRequest    = providerapi.QueryTaskRequest
	QueryTaskResult     = providerapi.QueryTaskResult
	FetchRequest        = providerapi.FetchRequest
	FetchResponse       = providerapi.FetchResponse
	Adapter             = protocolapi.Adapter
	Metadata            = protocolapi.Metadata
	Capability          = protocolapi.Capability
	Surface             = protocolapi.Surface
	Status              = protocolapi.Status
	MediaReference      = protocolapi.MediaReference
	Message             = protocolapi.Message
	OutputOptions       = protocolapi.OutputOptions
	GenerationRequest   = protocolapi.GenerationRequest
	RequestContext      = protocolapi.RequestContext
	PollContext         = protocolapi.PollContext
	RequestSpec         = protocolapi.RequestSpec
	RequestFilePart     = protocolapi.RequestFilePart
	CreateResult        = protocolapi.CreateResult
	PollResult          = protocolapi.PollResult
	Result              = protocolapi.Result
	AgentRequestContext = protocolapi.AgentRequestContext
	AgentResult         = protocolapi.AgentResult

	ProviderPolicyAdmin = providerapi.ProviderPolicyAdmin
	ProviderPolicy = providerapi.ProviderPolicy
)

// KeyProviderPolicy is the provider outbound policy document key.
const KeyProviderPolicy = providerapi.KeyProviderPolicy

// Service is the root-level service contract: the neutral executor plus the
// explicit built-in adapter table.
type Service interface {
	providerapi.Executor
	Adapters() []protocolapi.Adapter
}
