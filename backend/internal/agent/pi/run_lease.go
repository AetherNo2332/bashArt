package pi

import (
	"errors"
	"reflect"
	"time"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func missingPort(value any) bool {
	if value == nil {
		return true
	}
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return v.IsNil()
	}
	return false
}

var ErrRuntimeUnavailable = errors.New("Pi runtime capability is unavailable")

type LeasePort interface {
	Read(string, string, bool) (*model.CloudAgentExecution, error)
	Missing(error) bool
	CheckRetired(*model.CloudAgentExecution) error
	Lease(string, string) (*model.CloudAgentPiSession, error)
	Session(string, string) (*model.CloudAgentPiSession, error)
	Renew(string, string, string, int64, time.Time) (bool, error)
}

func LeasedRun(port LeasePort, userID, runID, owner string, hydrate bool) (*model.CloudAgentExecution, error) {
	if missingPort(port) {
		return nil, ErrRuntimeUnavailable
	}
	run, err := port.Read(userID, runID, hydrate)
	if port.Missing(err) {
		return nil, kernel.NotFound("Agent 运行不存在")
	}
	if err != nil {
		return nil, err
	}
	if run == nil {
		return nil, ErrRuntimeUnavailable
	}
	if hydrate {
		if err := port.CheckRetired(run); err != nil {
			return nil, err
		}
	}
	worker, epoch, hasEpoch, err := ParseLeaseOwner(owner)
	if err != nil || run.Engine != "pi" || run.LeaseOwner != worker || run.LeaseExpiresAt == nil || !run.LeaseExpiresAt.After(time.Now()) {
		return nil, kernel.AgentLeaseLost("Pi Agent 运行租约无效")
	}
	session, err := port.Lease(userID, kernel.FirstNonEmpty(run.ConversationID, run.ID))
	if err != nil || session == nil || session.ActiveRunID != runID || session.LeaseOwner != worker || session.LeaseExpiresAt == nil || !session.LeaseExpiresAt.After(time.Now()) || (hasEpoch && session.LeaseEpoch != epoch) {
		return nil, kernel.AgentLeaseLost("Pi Agent 会话租约已失效")
	}
	return run, nil
}
func TerminalRunAfterLeaseFailure(port LeasePort, userID, runID, owner string) (*model.CloudAgentExecution, bool) {
	if missingPort(port) {
		return nil, false
	}
	run, err := port.Read(userID, runID, true)
	worker, epoch, hasEpoch, ownerErr := ParseLeaseOwner(owner)
	if err != nil || run == nil || ownerErr != nil || run.Engine != "pi" || run.LeaseOwner != worker || !agentruntime.TerminalStatus(run.Status) {
		return nil, false
	}
	session, err := port.Session(userID, kernel.FirstNonEmpty(run.ConversationID, run.ID))
	if err != nil || session == nil || (hasEpoch && session.LeaseEpoch != epoch) {
		return nil, false
	}
	return run, true
}

// LeasedRunForSnapshot keeps the live-lease requirement for snapshots, but a
// lease that lapsed while the run reached a terminal state still yields the
// terminal row. Any other lease failure is returned unchanged.
func LeasedRunForSnapshot(port LeasePort, userID, runID, owner string) (*model.CloudAgentExecution, error) {
	run, err := LeasedRun(port, userID, runID, owner, true)
	if err != nil {
		if terminalRun, terminal := TerminalRunAfterLeaseFailure(port, userID, runID, owner); terminal {
			return terminalRun, nil
		}
		return nil, err
	}
	return run, nil
}
func RenewRunLease(port LeasePort, userID, runID, owner string) error {
	run, err := LeasedRun(port, userID, runID, owner, false)
	if err != nil {
		if _, terminal := TerminalRunAfterLeaseFailure(port, userID, runID, owner); terminal {
			return nil
		}
		return err
	}
	if agentruntime.TerminalStatus(run.Status) {
		return nil
	}
	worker, epoch, _, err := ParseLeaseOwner(owner)
	if err != nil {
		return kernel.AgentLeaseLost("Pi Agent 运行租约无效")
	}
	ok, err := port.Renew(userID, runID, worker, epoch, time.Now().UTC().Add(LeaseDuration))
	if err != nil {
		return err
	}
	if !ok {
		if _, terminal := TerminalRunAfterLeaseFailure(port, userID, runID, owner); terminal {
			return nil
		}
		return kernel.AgentLeaseLost("Pi Agent 运行租约已失效")
	}
	return nil
}
