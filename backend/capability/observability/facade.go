package observability

import "bashart/backend/capability/observability/api"

// Facade aliases the capability's public value types. The capability root
// exposes only this file; assembly and other capabilities depend on the api
// contract, never on the subpackage packages.

type (
	ObservabilitySnapshot = api.ObservabilitySnapshot
	ProcessSnapshot       = api.ProcessSnapshot
	ProcessRuntime        = api.ProcessRuntime
	BuildSummary          = api.BuildSummary
	DatabaseStats         = api.DatabaseStats
	RedisStats            = api.RedisStats
	RedisPoolStats        = api.RedisPoolStats
	Status                = api.Status
)
