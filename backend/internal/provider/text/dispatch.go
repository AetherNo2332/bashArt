package text

import (
	"context"

	"yingce/backend/internal/generation"
)

// DispatchHooks keep product-domain and prompt-template branches out of the
// text provider. Plan reports handled=false for ordinary text tasks;
// PostProcess mutates the result map in place after generation; Validate checks
// the protected prompt-template result contract.
type DispatchHooks struct {
	Plan        func(context.Context, generation.Input) (map[string]interface{}, bool, error)
	PostProcess func(string, generation.Input, map[string]interface{}) error
	Validate    func(string, map[string]interface{}) error
}

// DispatchTask is the single text task dispatch order: agent resource expansion,
// optional product planning batches, normal text execution, workbench
// post-processing, then the protected prompt-template result check.
func (r Runner) DispatchTask(ctx context.Context, userID string, input generation.Input, promptTemplateOperation string, hooks DispatchHooks) (map[string]interface{}, error) {
	if input.AgentRequests != nil {
		resolved, err := generation.ResolveAgentResourcePlaceholders(input, true)
		if err != nil {
			return nil, err
		}
		return r.RunAgentToolTask(ctx, resolved)
	}
	var result map[string]interface{}
	handled := false
	if hooks.Plan != nil {
		var err error
		result, handled, err = hooks.Plan(ctx, input)
		if err != nil {
			return nil, err
		}
	}
	if !handled {
		var err error
		result, err = r.RunTextTask(ctx, input)
		if err != nil {
			return nil, err
		}
	}
	if hooks.PostProcess != nil {
		if err := hooks.PostProcess(userID, input, result); err != nil {
			return nil, err
		}
	}
	if promptTemplateOperation != "" && hooks.Validate != nil {
		if err := hooks.Validate(promptTemplateOperation, result); err != nil {
			return nil, err
		}
	}
	return result, nil
}
