package runops

import (
	"encoding/json"
	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/model"
)

// ApprovalDecisionScope is the request fact for one user decision. Conversation
// and checkpoint IO stay with the caller's existing transaction.
type ApprovalDecisionScope struct {
	ApprovalID, ParentID, Decision, Reason string
}

// ApprovalDecisionRun binds one decoded run to the approval decision owner.
// T is the caller's checkpoint state; the owner never inspects it directly.
type ApprovalDecisionRun[T any] struct {
	ReleaseExpired func() error
	Validate       func() error
	EnsureRun      func() error
	Load           func() (*model.CloudAgentExecution, error)
	Decode         func(*model.CloudAgentExecution) (T, error)
	IsOpApproval   func(string) bool
	ParentApproval func(*T) string
	DecideOp       func(*model.CloudAgentExecution, *T) error
	Request        func(*T) DecisionRequest
	Commit         func(*model.CloudAgentExecution, *T, DecisionRequest) error
}

// DecideApproval owns the decision sequence: lease release, argument
// validation, run authorization, decode, op routing, replay validation and the
// caller's single checkpoint transaction. Media settings and the selected canvas
// op stay behind Request/Commit/DecideOp ports.
func approvalDecisionReady[T any](port ApprovalDecisionRun[T]) bool {
	return port.ReleaseExpired != nil && port.Validate != nil && port.EnsureRun != nil && port.Load != nil &&
		port.Decode != nil && port.IsOpApproval != nil && port.ParentApproval != nil && port.DecideOp != nil &&
		port.Request != nil && port.Commit != nil
}

func DecideApproval[T any](scope ApprovalDecisionScope, port ApprovalDecisionRun[T]) error {
	if !approvalDecisionReady(port) {
		return ErrUnavailable
	}
	if err := port.ReleaseExpired(); err != nil {
		return err
	}
	if err := port.Validate(); err != nil {
		return err
	}
	if err := port.EnsureRun(); err != nil {
		return err
	}
	run, err := port.Load()
	if err != nil {
		return err
	}
	state, err := port.Decode(run)
	if err != nil {
		return err
	}
	if port.IsOpApproval(scope.ApprovalID) {
		if parent := port.ParentApproval(&state); parent == "" || parent != scope.ParentID {
			return cpapp.CreationConflict("逐项审批所属卡片已过期")
		}
		return port.DecideOp(run, &state)
	}
	request := port.Request(&state)
	raw, err := json.Marshal(&state)
	if err != nil {
		return err
	}
	replay, err := ValidateApprovalDecision(raw, run.Status, request)
	if err != nil || replay {
		return err
	}
	return port.Commit(run, &state, request)
}

// DecisionSettings normalizes the optional media settings slice and validates
// the decision arguments before any run row is touched.
func DecisionSettings[M any](decision, reason string, mediaSettings []*M) (*M, error) {
	var settings *M
	if len(mediaSettings) == 1 {
		settings = mediaSettings[0]
	}
	if err := ValidateDecisionArguments(decision, reason, len(mediaSettings), settings != nil); err != nil {
		return nil, err
	}
	return settings, nil
}
