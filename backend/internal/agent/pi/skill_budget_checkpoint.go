package pi

import (
	"encoding/json"
	"fmt"
	agentruntime "yingce/backend/internal/agent/runtime"
)

type SkillReadBudgetExhausted struct{ Count int }

func (e *SkillReadBudgetExhausted) Error() string {
	return fmt.Sprintf("native Skill read budget exhausted at call %d", e.Count)
}

// ChargeSkillCheckpoint makes page retries free and counts new pages against
// the shared read budget. Persistence and failure publication stay in the CAS
// adapter; no output is produced on exhaustion.
func ChargeSkillCheckpoint(checkpoint agentruntime.Checkpoint, key string, limit int) (agentruntime.Checkpoint, bool, error) {
	var view struct {
		Calls int             `json:"readToolCalls"`
		Keys  map[string]bool `json:"nativeReadBudgetKeys"`
	}
	if err := json.Unmarshal(checkpoint.Raw, &view); err != nil {
		return agentruntime.Checkpoint{}, false, err
	}
	if key == "" || limit < 1 || view.Calls < 0 {
		return agentruntime.Checkpoint{}, false, ErrOwnerUnavailable
	}
	if view.Keys[key] {
		return checkpoint, false, nil
	}
	if view.Calls >= limit {
		return agentruntime.Checkpoint{}, false, &SkillReadBudgetExhausted{Count: view.Calls + 1}
	}
	if view.Keys == nil {
		view.Keys = make(map[string]bool)
	}
	view.Keys[key] = true
	next, err := patchCheckpoint(checkpoint, fieldValue("readToolCalls", view.Calls+1), fieldValue("nativeReadBudgetKeys", view.Keys))
	return next, true, err
}
