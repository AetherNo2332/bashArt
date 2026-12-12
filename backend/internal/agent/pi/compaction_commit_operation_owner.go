package pi

import (
	"encoding/json"
	agentcontext "yingce/backend/internal/agent/context"
)

type CompactionCommitOperationFacts struct {
	RunID       string
	OperationID string
	Input       CompactionCommitRequest
}

// CompactionCommitEvent carries the applied transition identity for hosts that
// record commit-side events at the owner boundary. The host's Apply already
// emits the checkpoint projection events; Event is optional and runs inside the
// same mutation after Apply.
type CompactionCommitEvent struct {
	OperationID     string
	SessionRevision int64
	Mode, Reason    string
}

type CompactionCommitOutcome struct {
	Revision int64
	Replayed bool
}

// CompactionCommitOperationPorts are function fields only. Session is the
// pre-transaction read used for replay detection, Mutate opens the host run CAS
// transaction, and ReloadSession/Append/Apply run inside it in that order.
type CompactionCommitOperationPorts struct {
	Session       func() (CompactionSession, []EntryRow, error)
	Mutate        func(func() error) error
	Boundary      func() (*CompactionBoundary, error)
	Expected      func(CompactionCommitEntry) (agentcontext.Checkpoint, string, string, error)
	ReloadSession func() (CompactionSession, error)
	Append        func(CompactionSession, CompactionCommitEntry, json.RawMessage) (int64, error)
	Apply         func(agentcontext.Checkpoint, string, string) error
	Event         func(CompactionCommitEvent)
}

type CompactionCommitOwner struct {
	Facts CompactionCommitOperationFacts
	Ports CompactionCommitOperationPorts
}

// Run validates the worker entry before any read, accepts an identical retry of
// an already appended entry without reopening the transaction, and otherwise
// lets CommitCompaction sequence expected checkpoint, session check, append and
// apply inside the host's mutation.
func (o CompactionCommitOwner) Run() (CompactionCommitOutcome, error) {
	var outcome CompactionCommitOutcome
	if err := o.ready(); err != nil {
		return outcome, err
	}
	entry, details, err := ValidateCompactionCommitEntry(o.Facts.OperationID, o.Facts.Input)
	if err != nil {
		return outcome, err
	}
	session, entries, err := o.Ports.Session()
	if err != nil {
		return outcome, err
	}
	if existing, found := FindCompactionEntry(compactionEntryRows(entries), o.Facts.OperationID); found {
		revision, err := CompactionCommitReplay(existing, entry, details, session.Revision)
		if err != nil {
			return CompactionCommitOutcome{}, err
		}
		return CompactionCommitOutcome{Revision: revision, Replayed: true}, nil
	}
	err = o.Ports.Mutate(func() error {
		boundary, err := o.Ports.Boundary()
		if err != nil {
			return err
		}
		mode, reason := "", ""
		outcome.Revision, err = CommitCompaction(o.Facts.RunID, o.Facts.OperationID, boundary, o.Facts.Input, entry, details, CompactionCommitPorts{
			Expected: o.Ports.Expected,
			Session:  o.Ports.ReloadSession,
			Append: func(session CompactionSession, entry CompactionCommitEntry) (int64, error) {
				return o.Ports.Append(session, entry, o.Facts.Input.Entry)
			},
			Apply: func(checkpoint agentcontext.Checkpoint, appliedMode, appliedReason string) error {
				mode, reason = appliedMode, appliedReason
				return o.Ports.Apply(checkpoint, appliedMode, appliedReason)
			},
		})
		if err != nil {
			return err
		}
		if o.Ports.Event != nil {
			o.Ports.Event(CompactionCommitEvent{OperationID: o.Facts.OperationID, SessionRevision: outcome.Revision, Mode: mode, Reason: reason})
		}
		return nil
	})
	if err != nil {
		return CompactionCommitOutcome{}, err
	}
	return outcome, nil
}

func (o CompactionCommitOwner) ready() error {
	p := o.Ports
	if p.Session == nil || p.Mutate == nil || p.Boundary == nil || p.Expected == nil || p.ReloadSession == nil || p.Append == nil || p.Apply == nil {
		return ErrOwnerUnavailable
	}
	return nil
}
