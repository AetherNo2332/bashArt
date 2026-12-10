package runops

import (
	"encoding/json"
	"yingce/backend/internal/agent/checkpointpatch"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
)

// CLICheckpointPort projects the shared checkpoint/dispatch authority. It cannot
// load sessions or write storage. Begin policy and field comparisons live here.
type CLICheckpointPort interface {
	RunID() string
	Approval() (*CLIApproval, error)
	Checkpoint() (json.RawMessage, error)
	ApplyCheckpoint([]checkpointpatch.Change) error
	SetStatus(string)
	InjectToken(canvasruntime.Call) (canvasruntime.Call, error)
	RecordTokenError(canvasruntime.Call, error) error
	Dispatch(canvasruntime.Call) error
	CanonicalContent(string) string
	Export(json.RawMessage) (json.RawMessage, error)
}

type cliCheckpoint struct {
	CLICheckpointPort
	baseline json.RawMessage
}

func NewCLIStagedExecution(port CLICheckpointPort) (CLIStagedExecution, error) {
	if missing(port) {
		return nil, ErrUnavailable
	}
	baseline, err := port.Checkpoint()
	if err != nil {
		return nil, err
	}
	if !json.Valid(baseline) {
		return nil, ErrUnavailable
	}
	return &cliCheckpoint{CLICheckpointPort: port, baseline: baseline}, nil
}

func (c *cliCheckpoint) Begin(call canvasruntime.Call) error {
	changes, err := CLIBeginChanges(c.baseline, call)
	if err != nil {
		return err
	}
	if err = c.ApplyCheckpoint(changes); err != nil {
		return err
	}
	c.SetStatus("running")
	return nil
}

// CLIBeginChanges compares against the opened checkpoint before replacing only
// calls, cursor and canonical messages. Other canonical fields remain opaque.
func CLIBeginChanges(baseline json.RawMessage, call canvasruntime.Call) ([]checkpointpatch.Change, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(baseline, &fields); err != nil {
		return nil, err
	}
	if fields == nil {
		return nil, ErrUnavailable
	}
	calls, err := json.Marshal([]canvasruntime.Call{call})
	if err != nil {
		return nil, err
	}
	var canonical map[string]json.RawMessage
	if err = json.Unmarshal(fields["canonical"], &canonical); err != nil {
		return nil, err
	}
	if canonical == nil {
		return nil, ErrUnavailable
	}
	canonical["messages"] = json.RawMessage("null")
	next, err := json.Marshal(canonical)
	if err != nil {
		return nil, err
	}
	return []checkpointpatch.Change{
		{Path: []string{"calls"}, Before: fields["calls"], After: calls},
		{Path: []string{"callIndex"}, Before: fields["callIndex"], After: json.RawMessage("0")},
		{Path: []string{"canonical"}, Before: fields["canonical"], After: next},
	}, nil
}
