package mediaflow

import (
	"encoding/json"
	"fmt"
)

// ResolveStoryboardRunArguments adds output identity only for execution.
// Model intent can resolve row inputs without allocating an output node.
func ResolveStoryboardRunArguments(document json.RawMessage, run Run, call Call, args Args) (Args, error) {
	a, err := ResolveStoryboardArguments(document, call, args)
	if err != nil || a.StoryboardNodeID == "" {
		return a, err
	}
	state, err := decodeState(run.Checkpoint)
	if err != nil {
		return a, err
	}
	seed := fmt.Sprintf("%s:%d:%s:%s", run.RunID, state.Step, state.LastStepTaskID, call.ID)
	return StoryboardOutputTarget(document, a, run.UserID, seed)
}
