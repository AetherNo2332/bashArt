package pi

import (
	"testing"
	"time"

	"yingce/backend/internal/model"
)

type snapshotLeasePort struct {
	run     *model.CloudAgentExecution
	session *model.CloudAgentPiSession
}

func (p *snapshotLeasePort) Read(string, string, bool) (*model.CloudAgentExecution, error) {
	return p.run, nil
}
func (p *snapshotLeasePort) Missing(error) bool { return false }
func (p *snapshotLeasePort) CheckRetired(*model.CloudAgentExecution) error {
	return nil
}
func (p *snapshotLeasePort) Lease(string, string) (*model.CloudAgentPiSession, error) {
	return p.session, nil
}
func (p *snapshotLeasePort) Session(string, string) (*model.CloudAgentPiSession, error) {
	return p.session, nil
}
func (p *snapshotLeasePort) Renew(string, string, string, int64, time.Time) (bool, error) {
	return false, nil
}

func snapshotLeaseFixture(status string, expires time.Time) (*model.CloudAgentExecution, *snapshotLeasePort) {
	run := &model.CloudAgentExecution{
		ID: "run-snapshot", UserID: "user", Engine: "pi", Status: status,
		LeaseOwner: "worker", LeaseExpiresAt: &expires, ConversationID: "conv-snapshot",
	}
	session := &model.CloudAgentPiSession{ActiveRunID: run.ID, LeaseOwner: run.LeaseOwner, LeaseExpiresAt: &expires}
	return run, &snapshotLeasePort{run: run, session: session}
}

func TestLeasedRunForSnapshotReturnsLiveLease(t *testing.T) {
	run, port := snapshotLeaseFixture("running", time.Now().Add(time.Minute))
	got, err := LeasedRunForSnapshot(port, "user", run.ID, "worker")
	if err != nil || got != run {
		t.Fatalf("live lease snapshot = %v, %v", got, err)
	}
}

func TestLeasedRunForSnapshotFallsBackToTerminalRun(t *testing.T) {
	run, port := snapshotLeaseFixture("completed", time.Now().Add(-time.Minute))
	got, err := LeasedRunForSnapshot(port, "user", run.ID, "worker")
	if err != nil || got != run {
		t.Fatalf("terminal fallback = %v, %v", got, err)
	}
}

func TestLeasedRunForSnapshotKeepsLeaseErrorForNonTerminalRun(t *testing.T) {
	run, port := snapshotLeaseFixture("running", time.Now().Add(-time.Minute))
	if got, err := LeasedRunForSnapshot(port, "user", run.ID, "worker"); err == nil || got != nil {
		t.Fatalf("non-terminal fallback = %v, %v", got, err)
	}
}

func TestLeasedRunForSnapshotRejectsStaleTerminalEpoch(t *testing.T) {
	run, port := snapshotLeaseFixture("completed", time.Now().Add(-time.Minute))
	port.session.LeaseEpoch = 1
	if got, err := LeasedRunForSnapshot(port, "user", run.ID, "worker@2"); err == nil || got != nil {
		t.Fatalf("stale epoch fallback = %v, %v", got, err)
	}
}

func TestLeasedRunForSnapshotRejectsMissingPort(t *testing.T) {
	if got, err := LeasedRunForSnapshot(nil, "user", "run-snapshot", "worker"); err == nil || got != nil {
		t.Fatalf("missing port = %v, %v", got, err)
	}
}
