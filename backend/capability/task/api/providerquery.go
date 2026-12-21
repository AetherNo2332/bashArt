package api

import "time"

// ProviderQuerySourceLocal is the only source a provider query reports: the
// durable task snapshot. No provider capability exposes a safe read-through
// query for an upstream task, so the task capability never calls upstream to
// answer this read; provider_request_id and provider_cancel_status are facts
// recorded by the worker and the cancellation gate.
const ProviderQuerySourceLocal = "local_task_snapshot"

// ProviderQuery is the read-only provider fact view of one task. It carries
// only facts already persisted on the task row: the provider request identity
// recorded at acceptance, the recorded cancellation status, the attempt count
// and the local lifecycle timestamps. It never triggers a provider request and
// never mutates task, order or lease state.
type ProviderQuery struct {
	TaskID               string    `json:"task_id"`
	Source               string    `json:"source"`
	Status               string    `json:"status"`
	Stage                string    `json:"stage"`
	Attempts             int       `json:"attempts"`
	ProviderRequestID    string    `json:"provider_request_id,omitempty"`
	ProviderCancelStatus string    `json:"provider_cancel_status,omitempty"`
	CancelRequested      bool      `json:"cancel_requested,omitempty"`
	CancelRequestedAt    time.Time `json:"cancel_requested_at,omitempty"`
	CancelReason         string    `json:"cancel_reason,omitempty"`
	Error                string    `json:"error,omitempty"`
	UpdatedAt            time.Time `json:"updated_at"`
	CompletedAt          time.Time `json:"completed_at,omitempty"`
}
