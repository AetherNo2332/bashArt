package assembly

import "context"

// Neutral model-step execution types shared by the Go AgentWorker platform
// endpoint (B05) and the Go model-step runner. They describe the private
// Node↔Go authorization/settlement boundary only; the worker-facing frame
// protocol lives in Node. They intentionally carry no old Agent store or
// HTTP surface dependency.

// agentWorkerModelUsage is the settled usage of one model step. InputTokens
// and OutputTokens are always reported. CachedTokens and CacheWriteTokens keep
// the provider's field presence: nil means the provider did not report that
// counter (omitted on the wire), a pointer to 0 is an explicit zero reading,
// and a pointer to a positive value is a reported reading. Task/Billing still
// settles the same numeric counters as before: missing and explicit zero both
// settle as 0, and Billing subtracts the reported cache counters from the
// input count exactly as it did previously.
type agentWorkerModelUsage struct {
	InputTokens      int64  `json:"input_tokens"`
	OutputTokens     int64  `json:"output_tokens"`
	CachedTokens     *int64 `json:"cached_tokens,omitempty"`
	CacheWriteTokens *int64 `json:"cache_write_tokens,omitempty"`
}

// agentWorkerModelStepInput is the trusted owner/run/step/model request. The
// owner/run binding and Task fence are re-checked by the endpoint before this
// reaches the runner.
type agentWorkerModelStepInput struct {
	WorkerID        string
	OwnerUserID     string
	RunID           string
	StepID          string
	StepIndex       int64
	ModelID         string
	MaxOutputTokens int64
	RequestJSON     []byte
}

// agentWorkerModelStepOutput is the settled result of one model step. It
// mirrors the frozen B02 model-step result: text and tool calls only. Provider
// reasoning is intentionally absent because the frozen Node frame cannot carry
// reasoning blocks; adding it here requires a contract change on both sides
// first (see storedModelStepResult in agent_billing.go).
type agentWorkerModelStepOutput struct {
	StepID           string
	Text             string
	ToolCalls        []map[string]any
	Usage            agentWorkerModelUsage
	StopReason       string
	CostMicrocredits int64
}

// agentWorkerModelStepRunner is the Task+Billing+provider port implemented by
// the Go model-step runner. It is idempotent for (OwnerUserID, RunID, StepID)
// and rejects a different request for the same step id.
type agentWorkerModelStepRunner interface {
	ModelStep(ctx context.Context, in agentWorkerModelStepInput) (agentWorkerModelStepOutput, error)
}

// agentWorkerModelStepError is the classified error of the runner and the
// model-step endpoint. Code uses the existing agentprotocol code vocabulary.
type agentWorkerModelStepError struct {
	Code    string
	Message string
}

func (e *agentWorkerModelStepError) Error() string {
	if e == nil {
		return ""
	}
	return e.Message
}
