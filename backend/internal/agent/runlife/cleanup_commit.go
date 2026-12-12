package runlife

const CleanupHoldingRefundReason = "Agent 本轮结束，首步占位预留退还"

type CleanupCommitDecision struct {
	FailureMessage string
	ActiveTaskID   string
	MediaTaskID    string
	CleanupPending bool
}

// Every effect is bound by the host to the same transaction and revision.
// A damaged checkpoint still refunds the durable holding reservation.
type CleanupCommitPort struct {
	WriteMedia        func() (string, error)
	PendingGeneration func() string
	Apply             func(CleanupCommitDecision)
	RefundHolding     func(string) error
	ReleaseLeases     func() error
}

func CommitCleanup(decoded bool, port CleanupCommitPort) error {
	if port.WriteMedia == nil || port.PendingGeneration == nil || port.Apply == nil || port.RefundHolding == nil || port.ReleaseLeases == nil {
		return ErrUnavailable
	}
	warning, err := port.WriteMedia()
	if err != nil {
		return err
	}
	decision := CleanupCommitDecision{FailureMessage: warning}
	if decoded {
		decision.MediaTaskID = port.PendingGeneration()
	}
	port.Apply(decision)
	if err := port.RefundHolding(CleanupHoldingRefundReason); err != nil {
		return err
	}
	return port.ReleaseLeases()
}
