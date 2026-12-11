package generation

import "context"

// WorkflowFunc adapts composition-owned workflow matching and execution to the
// workflow runner port. It is a narrow function adapter, not a host aggregate.
type WorkflowFunc struct {
	Match func(interfaceType string) bool
	Run   func(ctx context.Context, userID string, input Input) (map[string]interface{}, error)
}

func (w WorkflowFunc) IsWorkflowInterface(interfaceType string) bool {
	return w.Match != nil && w.Match(interfaceType)
}

func (w WorkflowFunc) RunWorkflow(ctx context.Context, userID string, input Input) (map[string]interface{}, error) {
	if w.Run == nil {
		return nil, ErrExecutionUnavailable
	}
	return w.Run(ctx, userID, input)
}

var _ WorkflowRunner = WorkflowFunc{}
