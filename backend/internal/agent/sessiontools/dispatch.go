package sessiontools

// Attempt describes only the execution and approval facts needed by the session
// protocol. The caller keeps canonical calls and business state in place.
type Attempt struct {
	Active, ValidCall, Legacy, Denied, PreviewPending bool
	ApprovalPending, ApprovalMismatch, Allowed        bool
}
type AttemptPorts[C any] struct {
	Call        C
	Invalid     func() error
	Legacy      func(C) error
	Denied      func(C) error
	Check       func(C) error
	Receipt     func(C, error) error
	Preview     func(C) error
	Remember    func(C)
	Terminate   func() error
	Prepare     func(C, bool) (C, error)
	Dispatch    func(C, bool) error
	AfterCommit func(C, error)
}

func Execute[C any](facts Attempt, p AttemptPorts[C]) error {
	if !facts.Active {
		return nil
	}
	if !p.available() {
		return ErrUnavailable
	}
	if !facts.ValidCall {
		return p.Invalid()
	}
	call := p.Call
	if facts.Legacy {
		return p.Legacy(call)
	}
	if facts.Denied {
		return p.Denied(call)
	}
	if err := p.Check(call); err != nil {
		return p.Receipt(call, err)
	}
	if facts.PreviewPending {
		return p.Preview(call)
	}
	p.Remember(call)
	if facts.ApprovalPending {
		return nil
	}
	if facts.ApprovalMismatch {
		return p.Terminate()
	}
	call, err := p.Prepare(call, facts.Allowed)
	if err != nil {
		return p.Receipt(call, err)
	}
	err = p.Dispatch(call, facts.Allowed)
	p.AfterCommit(call, err)
	return err
}

type RouteFacts struct {
	Allowed, DirectorReadOnlyWrite, CanvasReadOnlyWrite       bool
	Name                                                      string
	Write, RequestApproval, Destructive, HasApproval          bool
	FirstPlanApproval, PlanPreview, Approved, DirectorPreview bool
}
type Route uint8

const (
	RouteCheckpoint Route = iota
	RouteDirectorReadOnly
	RouteCanvasReadOnly
	RouteStoryboard
	RouteWriteApproval
	RoutePlanApproval
	RouteMediaBatch
	RouteMedia
	RouteDirectorPreview
)

func SelectRoute(f RouteFacts) Route {
	if !f.Allowed {
		return RouteCheckpoint
	}
	if f.DirectorReadOnlyWrite {
		return RouteDirectorReadOnly
	}
	if f.CanvasReadOnlyWrite {
		return RouteCanvasReadOnly
	}
	if f.Name == "storyboard" {
		return RouteStoryboard
	}
	if f.Write && (f.RequestApproval || f.Name == "generate_media" || f.Destructive) && !f.HasApproval {
		return RouteWriteApproval
	}
	if f.Name == "plan_update" && f.FirstPlanApproval && f.PlanPreview {
		return RoutePlanApproval
	}
	return AdmittedRoute(f)
}
func AdmittedRoute(f RouteFacts) Route {
	if f.Allowed {
		if f.Name == "media_batch_control" {
			return RouteMediaBatch
		}
		if f.Name == "generate_media" && f.Approved {
			return RouteMedia
		}
		if f.DirectorPreview && f.Write {
			return RouteDirectorPreview
		}
	}
	return RouteCheckpoint
}

func (p AttemptPorts[C]) available() bool {
	return p.Invalid != nil && p.Legacy != nil && p.Denied != nil && p.Check != nil && p.Receipt != nil && p.Preview != nil && p.Remember != nil && p.Terminate != nil && p.Prepare != nil && p.Dispatch != nil && p.AfterCommit != nil
}
