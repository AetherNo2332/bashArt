package pi

import (
	"errors"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

type failTestPort struct {
	run          *model.CloudAgentExecution
	session      *model.CloudAgentPiSession
	readErr      error
	mutateErr    error
	fatalErr     error
	detachErr    error
	mutated      bool
	detached     bool
	fatalMessage string
}

var _ FailPort = (*failTestPort)(nil)

func (p *failTestPort) Read(userID, runID string, hydrate bool) (*model.CloudAgentExecution, error) {
	if !hydrate && p.readErr != nil {
		return nil, p.readErr
	}
	return p.run, nil
}

func (p *failTestPort) Missing(error) bool                            { return false }
func (p *failTestPort) CheckRetired(*model.CloudAgentExecution) error { return nil }

func (p *failTestPort) Lease(string, string) (*model.CloudAgentPiSession, error) {
	return p.session, nil
}

func (p *failTestPort) Session(string, string) (*model.CloudAgentPiSession, error) {
	return p.session, nil
}

func (p *failTestPort) Renew(string, string, string, int64, time.Time) (bool, error) {
	return true, nil
}

func (p *failTestPort) MutateControl(userID, runID string, revision int64, mutate func(*model.CloudAgentExecution) error) error {
	p.mutated = true
	if p.mutateErr != nil {
		return p.mutateErr
	}
	return mutate(p.run)
}

func (p *failTestPort) FatalEvent(_ *model.CloudAgentExecution, message string) error {
	p.fatalMessage = message
	return p.fatalErr
}

func (p *failTestPort) DetachGenerationBatch(string, string) error {
	p.detached = true
	return p.detachErr
}

func failRunFixture(status string) (*model.CloudAgentExecution, *failTestPort) {
	expires := time.Now().Add(time.Minute)
	run := &model.CloudAgentExecution{
		ID: "run-1", UserID: "user", Revision: 4, Engine: "pi", Status: status,
		LeaseOwner: "worker", LeaseExpiresAt: &expires, ConversationID: "conv-1",
	}
	session := &model.CloudAgentPiSession{ActiveRunID: run.ID, LeaseOwner: "worker", LeaseExpiresAt: &expires}
	return run, &failTestPort{run: run, session: session}
}

func TestFailRunRecordsReasonAndDetachesAfterCAS(t *testing.T) {
	run, port := failRunFixture("running")
	reason := "  " + strings.Repeat("错", 400) + "  "
	if err := FailRun(port, "user", run.ID, "worker", reason); err != nil {
		t.Fatal(err)
	}
	want := kernel.TruncateRunes(strings.TrimSpace(reason), 300)
	if run.Status != "failed" || !run.CleanupPending || run.FailureMessage != want {
		t.Fatalf("failed run = status %q cleanup %v message %q", run.Status, run.CleanupPending, run.FailureMessage)
	}
	if port.fatalMessage != want {
		t.Fatalf("fatal event message = %q", port.fatalMessage)
	}
	if !port.mutated || !port.detached {
		t.Fatalf("mutation %v detach %v", port.mutated, port.detached)
	}
}

func TestFailRunDefaultsMissingReason(t *testing.T) {
	run, port := failRunFixture("running")
	if err := FailRun(port, "user", run.ID, "worker", "   "); err != nil {
		t.Fatal(err)
	}
	if run.FailureMessage != "Pi worker 无法继续本轮（未提供原因）" || port.fatalMessage != run.FailureMessage {
		t.Fatalf("default failure message = %q", run.FailureMessage)
	}
}

func TestFailRunKeepsTerminalRunUntouched(t *testing.T) {
	for _, status := range []string{"completed", "failed", "cancelled", "rejected"} {
		t.Run(status, func(t *testing.T) {
			run, port := failRunFixture(status)
			if err := FailRun(port, "user", run.ID, "worker", "late failure"); err != nil {
				t.Fatal(err)
			}
			if port.mutated || port.detached || run.Status != status {
				t.Fatalf("terminal run changed: mutated %v detached %v status %q", port.mutated, port.detached, run.Status)
			}
		})
	}
}

func TestFailRunTerminalFallbackAfterLeaseLoss(t *testing.T) {
	run, port := failRunFixture("completed")
	port.readErr = errors.New("lease lost")
	if err := FailRun(port, "user", run.ID, "worker", "late failure"); err != nil {
		t.Fatal(err)
	}
	if port.mutated || port.detached {
		t.Fatal("terminal fallback mutated a completed run")
	}
}

func TestFailRunStopsBeforeDetachOnMutationError(t *testing.T) {
	cause := errors.New("revision conflict")
	run, port := failRunFixture("running")
	port.mutateErr = cause
	if err := FailRun(port, "user", run.ID, "worker", "fatal"); !errors.Is(err, cause) {
		t.Fatalf("mutation error = %v", err)
	}
	if port.detached {
		t.Fatal("detach ran inside a failed CAS")
	}
}

func TestFailRunLogsDetachFailureOnly(t *testing.T) {
	run, port := failRunFixture("running")
	port.detachErr = errors.New("detach failed")
	if err := FailRun(port, "user", run.ID, "worker", "fatal"); err != nil {
		t.Fatalf("detach failure must stay log-only: %v", err)
	}
	if run.Status != "failed" || !port.detached {
		t.Fatalf("failed run status %q detached %v", run.Status, port.detached)
	}
}
