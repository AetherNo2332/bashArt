package runops

import (
	"encoding/json"
	"yingce/backend/internal/agent/checkpointpatch"
	"yingce/backend/internal/canvas/agentadapter"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
)

// ApprovalRequestPort keeps preparation and checkpoint IO with the caller.
// M is an admitted media DTO owned by the media capability, never a runtime.
type ApprovalRequestPort[M any] struct {
	Policy       func() error
	Unavailable  func() error
	Admit        func() (M, error)
	MediaFailure func(error) error
	Auto         func(M) error
	Checkpoint   func(M, bool) error
}

func RequestWriteApproval[M any](call canvasruntime.Call, automatic bool, p ApprovalRequestPort[M]) error {
	if p.Policy == nil || p.Unavailable == nil || p.Admit == nil || p.MediaFailure == nil || p.Auto == nil || p.Checkpoint == nil {
		return ErrUnavailable
	}
	if err := p.Policy(); err != nil {
		return p.Unavailable()
	}
	var media M
	isMedia := call.Function.Name == "generate_media"
	if isMedia {
		var err error
		media, err = p.Admit()
		if err != nil {
			return p.MediaFailure(err)
		}
		if automatic {
			return p.Auto(media)
		}
	}
	return p.Checkpoint(media, isMedia)
}

type AutoMediaPort struct {
	Reuse    bool
	Prepare  func() error
	Enqueue  func() error
	Rollback func(error) error
}

// Prepare returns only after its transaction and storage lock have exited.
// A rejected draft must never race a second enqueue before rollback finishes.
func SubmitAutoMedia(p AutoMediaPort) error {
	if p.Prepare == nil || p.Enqueue == nil || p.Rollback == nil {
		return ErrUnavailable
	}
	if !p.Reuse {
		if err := p.Prepare(); err != nil {
			return p.Rollback(err)
		}
	}
	return p.Enqueue()
}

type ApprovalFailurePort struct {
	Argument  func() error
	Stale     func() error
	Admission func() error
}

func FailApprovalPreview(cause error, p ApprovalFailurePort) error {
	if p.Argument == nil || p.Stale == nil || p.Admission == nil {
		return ErrUnavailable
	}
	switch ClassifyApprovalFailure(cause) {
	case ApprovalFailureArgument:
		return p.Argument()
	case ApprovalFailureStale:
		return p.Stale()
	case ApprovalFailureAdmission:
		return p.Admission()
	default:
		return cause
	}
}

// ApprovalStatePort is a per-use-case view over the canonical checkpoint.
// Callbacks patch that state in place; no second full runtime is constructed.
type ApprovalStatePort struct {
	Checkpoint       func() (json.RawMessage, error)
	Apply            func([]checkpointpatch.Change) error
	CanvasOperations func(canvasruntime.Call) (agentadapter.MutationPreview, error)
	Requested        func(json.RawMessage) error
	Save             func() error
	Failure          func(canvasruntime.Call, error) error
}

type ApprovalRun struct {
	UserID, RunID string
	Revision      int64
}

// ApprovalCanvas is bound to the caller's current transaction and read ledger.
type ApprovalCanvas interface {
	PrepareCanvas(canvasruntime.Call) (ApprovalPreparation, error)
	PrepareWrite(canvasruntime.Call) (ApprovalPreparation, error)
	PinPrepared(string, json.RawMessage) error
}
