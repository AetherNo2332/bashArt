// Package workbench is the first vertical business domain: its root composes
// catalog, batch, views and governance into one thin service boundary.
package workbench

import "bashart/backend/modules/workbench/api"

// Public aliases only; no logic or state at the domain root.
type (
	Service        = api.Service
	Principal      = api.Principal
	Batch          = api.Batch
	Reference      = api.Reference
	TaskRequest    = api.TaskRequest
	Result         = api.Result
	Tool           = api.Tool
	Preset         = api.Preset
	Submission     = api.Submission
	TaskItem       = api.TaskItem
	TaskHandle     = api.TaskHandle
	TaskView       = api.TaskView
	TaskSubmission = api.TaskSubmission
	AgentModel     = api.AgentModel
	AgentQuote     = api.AgentQuote
)
