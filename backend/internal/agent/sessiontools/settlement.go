package sessiontools

// Settlement uses borrowed result values. It never encodes or reconstructs the
// canonical transcript, and every persistence effect belongs to the host's tx.
type Settlement struct {
	Name                                         string
	ToolError                                    error
	Write, ReadLoop, BusinessError, BatchPending bool
}
type SettlementPorts struct {
	Observe     func()
	Invalidate  func()
	ReadLoop    func() error
	PlanUpdated func()
	AskUser     func() error
	Finish      func() (bool, error)
	Receipt     func()
	Save        func() error
}

func (p SettlementPorts) available() bool {
	return p.Observe != nil && p.Invalidate != nil && p.ReadLoop != nil && p.PlanUpdated != nil && p.AskUser != nil && p.Finish != nil && p.Receipt != nil && p.Save != nil
}
func Settle(f Settlement, p SettlementPorts) error {
	if !p.available() {
		return ErrUnavailable
	}
	p.Observe()
	if f.ToolError == nil && f.Write {
		p.Invalidate()
	}
	if f.ReadLoop {
		return p.ReadLoop()
	}
	if f.ToolError == nil {
		switch f.Name {
		case "plan_update":
			p.PlanUpdated()
		case "ask_user":
			return p.AskUser()
		case "finish_run":
			if handled, err := p.Finish(); handled {
				return err
			}
		}
	}
	// Failed mutation/lease effects must roll back before a pending batch or
	// receipt can be saved. Only classified business refusals are committed.
	if f.ToolError != nil && !f.BusinessError {
		return f.ToolError
	}
	if !f.BatchPending {
		p.Receipt()
	}
	return p.Save()
}

// FinishAccepted and FinishExhausted own the finish_run result predicates so the
// adapter only supplies values and persistence effects.
func FinishAccepted(result any) bool {
	detail, ok := result.(map[string]any)
	return ok && detail["completionBlocked"] != true
}

func FinishExhausted(result any) bool {
	detail, ok := result.(map[string]any)
	return ok && detail["exhausted"] == true
}

type FinishFacts struct{ Accepted, Exhausted, Continuation bool }
type FinishPorts struct {
	Arm              func() error
	DetachCollecting func() error
	Complete         func() error
	Observe          func()
	FailBlocked      func() error
	DetachTerminated func() error
}

func Finish(f FinishFacts, p FinishPorts) (bool, error) {
	if !f.Accepted && !f.Exhausted {
		return false, nil
	}
	if p.Arm == nil || p.DetachCollecting == nil || p.Complete == nil || p.Observe == nil || p.FailBlocked == nil || p.DetachTerminated == nil {
		return true, ErrUnavailable
	}
	if f.Accepted {
		var err error
		if f.Continuation {
			err = p.Arm()
		} else {
			err = p.DetachCollecting()
		}
		if err != nil {
			return true, err
		}
		err = p.Complete()
		if err == nil {
			p.Observe()
		}
		return true, err
	}
	if err := p.FailBlocked(); err != nil {
		return true, err
	}
	return true, p.DetachTerminated()
}
