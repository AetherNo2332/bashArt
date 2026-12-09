// Package previs adapts Agent director calls to controlled canvas scene edits.
// Preparation performs authorized reads and returns a plan. The host commits
// that plan within its existing canvas transaction, approval and undo protocol.
package previs

import (
	"errors"

	"yingce/backend/internal/canvas/agentadapter"
	"yingce/backend/internal/repository"
)

type Call struct {
	ID        string
	Arguments string
}

type ApprovalPreview = agentadapter.MutationPreview
type ApprovalItem = agentadapter.MutationPreviewItem

// Host supplies authoritative runtime policies without moving runtime state.
// CanvasHash must use the host's existing canvas content projection. AdaptError
// restores the runtime's repairable argument error types. ResolveCharacterVersion
// must resolve the same authorized character view as canvas_get_state.
type Host struct {
	CanvasHash              func(map[string]any) string
	AdaptError              func(error) error
	ResolveCharacterVersion func(*repository.Repository, string, map[string]any) (string, error)
}

type Adapter struct {
	host Host
}

// New requires explicit policies so missing wiring cannot weaken hash or error
// semantics. Character resolution remains required even for unbound scenes.
func New(host Host) (*Adapter, error) {
	if host.CanvasHash == nil || host.AdaptError == nil || host.ResolveCharacterVersion == nil {
		return nil, errors.New("previs adapter requires canvas hash, error and character version policies")
	}
	return &Adapter{host: host}, nil
}

// ArgumentError identifies model-repairable input and retains the exact cause,
// including conflict status and operation index. Empty Field denotes a JSON
// decoding rejection, whose cause is the original decoder error.
type ArgumentError struct {
	Cause error
	Field string
	Issue string
}

func (e *ArgumentError) Error() string { return e.Cause.Error() }
func (e *ArgumentError) Unwrap() error { return e.Cause }

func fieldError(field, issue string, cause error) error {
	return &ArgumentError{Cause: cause, Field: field, Issue: issue}
}

func (a *Adapter) SceneRead(repo *repository.Repository, userID, canvasID string, call Call) (any, error) {
	result, err := a.sceneRead(repo, userID, canvasID, call)
	return result, a.host.AdaptError(err)
}

func (a *Adapter) Preview(repo *repository.Repository, userID, canvasID string, call Call) (any, error) {
	result, err := a.preview(repo, userID, canvasID, call)
	return result, a.host.AdaptError(err)
}

func (a *Adapter) PrepareSceneCreate(repo *repository.Repository, userID, canvasID string, call Call) (*MutationPlan, error) {
	plan, err := a.prepareSceneCreate(repo, userID, canvasID, call)
	return plan, a.host.AdaptError(err)
}

func (a *Adapter) PrepareApplyPatch(repo *repository.Repository, userID, canvasID string, call Call) (*MutationPlan, error) {
	plan, err := a.prepareApplyPatch(repo, userID, canvasID, call)
	return plan, a.host.AdaptError(err)
}
