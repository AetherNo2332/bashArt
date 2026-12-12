package pi

type CheckpointOutcome struct {
	Saved           bool   `json:"saved"`
	SessionRevision int64  `json:"sessionRevision,omitempty"`
	Terminated      bool   `json:"terminated,omitempty"`
	Status          string `json:"status,omitempty"`
}

type CheckpointOutcomePorts struct {
	Lease                func() (string, bool, error)
	TerminalAfterFailure func() (string, bool)
	Commit               func() (int64, error)
}

// A terminal transition that won the lease or CAS race makes the checkpoint a
// harmless no-op. Other errors retain their original identity and chain.
func CommitCheckpointOutcome(p CheckpointOutcomePorts) (CheckpointOutcome, error) {
	if p.Lease == nil || p.TerminalAfterFailure == nil || p.Commit == nil {
		return CheckpointOutcome{}, ErrOwnerUnavailable
	}
	status, terminal, err := p.Lease()
	if err != nil {
		return checkpointFailureOutcome(err, p.TerminalAfterFailure)
	}
	if terminal {
		return CheckpointOutcome{Terminated: true, Status: status}, nil
	}
	revision, err := p.Commit()
	if err != nil {
		return checkpointFailureOutcome(err, p.TerminalAfterFailure)
	}
	return CheckpointOutcome{Saved: true, SessionRevision: revision}, nil
}

func checkpointFailureOutcome(err error, terminal func() (string, bool)) (CheckpointOutcome, error) {
	if status, ended := terminal(); ended {
		return CheckpointOutcome{Terminated: true, Status: status}, nil
	}
	return CheckpointOutcome{}, err
}
