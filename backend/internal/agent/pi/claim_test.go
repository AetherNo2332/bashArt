package pi

import (
	"errors"
	"testing"
	"time"

	"yingce/backend/internal/agent/runlife"
	"yingce/backend/internal/model"
)

type claimTestPort struct {
	policy       model.AgentSchedulerSetting
	policyErr    error
	run          *model.CloudAgentExecution
	claimErr     error
	retired      error
	retirement   runlife.RetirementStore
	protected    bool
	protectedErr error
	mutateErr    error
	reason       string
	message      string
	mutated      bool
	calls        []string
}

var _ ClaimPort = (*claimTestPort)(nil)

func (p *claimTestPort) AgentSchedulerConfig() (model.AgentSchedulerSetting, error) {
	p.calls = append(p.calls, "config")
	return p.policy, p.policyErr
}

func (p *claimTestPort) ClaimPiAgentFair(owner string, until time.Time, policy model.AgentSchedulerSetting, userScope string) (*model.CloudAgentExecution, error) {
	p.calls = append(p.calls, "claim")
	return p.run, p.claimErr
}

func (p *claimTestPort) RetiredExecutionError(*model.CloudAgentExecution) error {
	p.calls = append(p.calls, "retired")
	return p.retired
}

func (p *claimTestPort) RetirementStore() runlife.RetirementStore {
	p.calls = append(p.calls, "retirement")
	return p.retirement
}

func (p *claimTestPort) WorkerRecoveryProtectedWait(model.CloudAgentExecution) (bool, error) {
	p.calls = append(p.calls, "protected")
	return p.protected, p.protectedErr
}

func (p *claimTestPort) MutateControl(userID, runID string, revision int64, mutate func(*model.CloudAgentExecution) error) error {
	p.calls = append(p.calls, "mutate")
	if p.mutateErr != nil {
		return p.mutateErr
	}
	p.mutated = true
	return mutate(&model.CloudAgentExecution{UserID: userID, ID: runID, Revision: revision})
}

func (p *claimTestPort) RecoveryFailure(_ *model.CloudAgentExecution, reason, message string) error {
	p.reason, p.message = reason, message
	return nil
}

type claimTestRetirement struct {
	mutated bool
	stopErr error
}

var _ runlife.RetirementStore = (*claimTestRetirement)(nil)

func (r *claimTestRetirement) RetiredCandidates(string, int) ([]runlife.RetiredCandidate[*model.CloudAgentExecution], error) {
	return nil, nil
}

func (r *claimTestRetirement) MutateRetired(userID, runID string, revision int64, mutate func(*model.CloudAgentExecution) error) error {
	r.mutated = true
	run := &model.CloudAgentExecution{UserID: userID, ID: runID, Revision: revision, Status: "running"}
	if err := mutate(run); err != nil {
		return err
	}
	return r.stopErr
}

func (r *claimTestRetirement) AppendRetiredEvent(*model.CloudAgentExecution) error { return nil }
func (r *claimTestRetirement) Conflict(error) bool                                 { return false }

func TestClaimRunRequiresWorkerBeforeSchedulerPolicy(t *testing.T) {
	port := &claimTestPort{}
	if _, err := ClaimRun(port, "", ""); err == nil {
		t.Fatal("empty owner must be rejected")
	}
	if len(port.calls) != 0 {
		t.Fatalf("scheduler touched before owner validation: %v", port.calls)
	}
}

func TestClaimRunStopsOnSchedulerPolicyError(t *testing.T) {
	cause := errors.New("scheduler unavailable")
	port := &claimTestPort{policyErr: cause}
	if _, err := ClaimRun(port, "worker", ""); !errors.Is(err, cause) {
		t.Fatalf("scheduler error = %v", err)
	}
	if len(port.calls) != 1 || port.calls[0] != "config" {
		t.Fatalf("claim continued after scheduler error: %v", port.calls)
	}
}

func TestClaimRunReturnsClaimedRunOnSuccess(t *testing.T) {
	run := &model.CloudAgentExecution{ID: "run", UserID: "user", Revision: 7, Status: "running"}
	port := &claimTestPort{run: run}
	got, err := ClaimRun(port, "worker", "scope")
	if err != nil || got != run {
		t.Fatalf("claim = %+v, %v", got, err)
	}
	want := []string{"config", "claim", "retired", "protected"}
	if len(port.calls) != len(want) {
		t.Fatalf("claim calls = %v", port.calls)
	}
	for index := range want {
		if port.calls[index] != want[index] {
			t.Fatalf("claim calls = %v", port.calls)
		}
	}
}

func TestClaimRunReturnsOnlyRetiredStopResult(t *testing.T) {
	run := &model.CloudAgentExecution{ID: "run", UserID: "user", Revision: 7, Status: "running"}
	retirement := &claimTestRetirement{}
	port := &claimTestPort{run: run, retired: errors.New("retired"), retirement: retirement}
	got, err := ClaimRun(port, "worker", "")
	if got != nil || err != nil {
		t.Fatalf("successful retired stop returned %+v, %v", got, err)
	}
	if !retirement.mutated {
		t.Fatal("retired run was not stopped")
	}
	stopErr := errors.New("retired stop failed")
	port.retirement = &claimTestRetirement{stopErr: stopErr}
	if _, err := ClaimRun(port, "worker", ""); !errors.Is(err, stopErr) {
		t.Fatalf("retired stop error = %v", err)
	}
}

func TestClaimRunFailsExhaustedRecoveryControlOnly(t *testing.T) {
	run := &model.CloudAgentExecution{
		ID: "run", UserID: "user", Revision: 7, Status: "running",
		RecoveryAttempts: model.AgentWorkerRecoveryLimit,
	}
	port := &claimTestPort{run: run}
	got, err := ClaimRun(port, "worker", "")
	if got != nil || err != nil {
		t.Fatalf("exhausted claim returned %+v, %v", got, err)
	}
	if !port.mutated || port.calls[len(port.calls)-1] != "mutate" {
		t.Fatalf("exhausted recovery did not mutate control: %v", port.calls)
	}
	if port.reason != "pi_worker_recovery_exhausted" || port.message != "Pi worker 连续接管仍无进展，本轮已停止，请重试" {
		t.Fatalf("recovery failure = %q, %q", port.reason, port.message)
	}
}

func TestClaimRunReturnsControlMutationError(t *testing.T) {
	cause := errors.New("revision conflict")
	run := &model.CloudAgentExecution{
		ID: "run", UserID: "user", Revision: 7, Status: "running",
		RecoveryAttempts: model.AgentWorkerRecoveryLimit,
	}
	port := &claimTestPort{run: run, mutateErr: cause}
	if _, err := ClaimRun(port, "worker", ""); !errors.Is(err, cause) {
		t.Fatalf("exhausted mutation error = %v", err)
	}
}
