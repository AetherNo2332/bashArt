package assembly

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	assetsapi "bashart/backend/capability/assets/api"
	"bashart/backend/capability/identity"
	identityapi "bashart/backend/capability/identity/api"
	"bashart/backend/capability/task"
	taskapi "bashart/backend/capability/task/api"
	critiqueapi "bashart/backend/modules/critique/api"
)

// platformAssetVersions is the read-only version catalog edge the Critique
// adapter needs from the assets implementation. It does not write asset rows.
type platformAssetVersions interface {
	AssetVersionByID(ctx context.Context, versionID string) (assetsapi.AssetVersion, error)
	NextAssetVersion(ctx context.Context, assetID string) (int32, error)
}

// platformCritiqueSource is the independent-asset implementation of the
// Critique source port. It never imports Canvas types: the scope type is the
// Critique-owned "asset" scope and all media facts come from assets.
type platformCritiqueSource struct {
	assets interface {
		Get(ctx context.Context, ownerUserID, assetID string) (assetsapi.Asset, error)
		Pin(ctx context.Context, ownerUserID, assetID string, version int32) (assetsapi.AssetVersion, error)
		Resource(ctx context.Context, userID, resourceID string) (assetsapi.Resource, error)
	}
	versions platformAssetVersions
}

func mapCritiqueSourceError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, critiqueapi.ErrSourceMissing), errors.Is(err, critiqueapi.ErrDenied),
		errors.Is(err, critiqueapi.ErrInvalid), errors.Is(err, critiqueapi.ErrUnavailable):
		return err
	case errors.Is(err, assetsapi.ErrNotFound):
		return fmt.Errorf("%w: %v", critiqueapi.ErrSourceMissing, err)
	case errors.Is(err, assetsapi.ErrInvalidInput):
		return fmt.Errorf("%w: %v", critiqueapi.ErrInvalid, err)
	default:
		return fmt.Errorf("%w: %v", critiqueapi.ErrUnavailable, err)
	}
}

func (s *platformCritiqueSource) ReviewSnapshot(ctx context.Context, caller critiqueapi.Caller, source critiqueapi.SourceRef) (critiqueapi.ReviewSnapshot, error) {
	if s == nil || s.assets == nil || s.versions == nil {
		return critiqueapi.ReviewSnapshot{}, fmt.Errorf("%w: critique source adapter is not wired", critiqueapi.ErrUnavailable)
	}
	if strings.TrimSpace(caller.UserID) == "" {
		return critiqueapi.ReviewSnapshot{}, fmt.Errorf("%w: authenticated caller is required", critiqueapi.ErrDenied)
	}
	if source.Scope.Type != critiqueapi.ScopeTypeAsset || source.Kind != critiqueapi.SourceKindImage ||
		strings.TrimSpace(source.Scope.ID) == "" || strings.TrimSpace(source.ObjectID) == "" ||
		source.Scope.ID != source.ObjectID {
		return critiqueapi.ReviewSnapshot{}, fmt.Errorf("%w: source must be an independent asset image", critiqueapi.ErrInvalid)
	}
	assetID := source.ObjectID
	var version int32
	if strings.TrimSpace(source.Version) != "" {
		parsed, err := strconv.ParseInt(strings.TrimSpace(source.Version), 10, 32)
		if err != nil || parsed <= 0 {
			return critiqueapi.ReviewSnapshot{}, fmt.Errorf("%w: asset version must be a positive integer", critiqueapi.ErrInvalid)
		}
		version = int32(parsed)
	}
	asset, err := s.assets.Get(ctx, caller.UserID, assetID)
	if err != nil {
		return critiqueapi.ReviewSnapshot{}, mapCritiqueSourceError(err)
	}
	if !strings.EqualFold(strings.TrimSpace(asset.Kind), critiqueapi.SourceKindImage) {
		return critiqueapi.ReviewSnapshot{}, fmt.Errorf("%w: asset kind %q is not an image", critiqueapi.ErrSourceMissing, asset.Kind)
	}
	if version == 0 {
		current, err := s.versions.NextAssetVersion(ctx, assetID)
		if err != nil {
			return critiqueapi.ReviewSnapshot{}, mapCritiqueSourceError(err)
		}
		if current <= 0 {
			return critiqueapi.ReviewSnapshot{}, fmt.Errorf("%w: asset %s has no version", critiqueapi.ErrSourceMissing, assetID)
		}
		version = current
	}
	pinned, err := s.assets.Pin(ctx, caller.UserID, assetID, version)
	if err != nil {
		return critiqueapi.ReviewSnapshot{}, mapCritiqueSourceError(err)
	}
	resource, err := s.assets.Resource(ctx, caller.UserID, pinned.ResourceID)
	if err != nil {
		return critiqueapi.ReviewSnapshot{}, mapCritiqueSourceError(err)
	}
	if strings.TrimSpace(pinned.ID) == "" || strings.TrimSpace(pinned.ResourceID) == "" {
		return critiqueapi.ReviewSnapshot{}, fmt.Errorf("%w: pinned asset version is incomplete", critiqueapi.ErrSourceMissing)
	}
	versionText := strconv.Itoa(int(pinned.Version))
	fingerprint := platformCritiqueAssetFingerprint(pinned, resource)
	contentType := ""
	if container := strings.ToLower(strings.TrimSpace(resource.Container)); container != "" {
		contentType = "image/" + container
	}
	inputs := []critiqueapi.ReviewInput{{
		ID: pinned.ID, Kind: critiqueapi.SourceKindImage, Version: versionText,
		Fingerprint: fingerprint, ContentType: contentType,
	}}
	return critiqueapi.ReviewSnapshot{
		Source: critiqueapi.SourceRef{
			Scope: source.Scope, ObjectID: source.ObjectID, Version: versionText, Kind: critiqueapi.SourceKindImage,
		},
		Inputs: inputs, InputFingerprint: critiqueapi.FingerprintInputs(inputs),
	}, nil
}

// platformCritiqueAssetFingerprint is a deterministic immutable-version
// fingerprint. Asset versions are immutable rows; resource identity and size
// change when a new version gets new bytes. It never carries a URL or secret.
func platformCritiqueAssetFingerprint(version assetsapi.AssetVersion, resource assetsapi.Resource) string {
	h := sha256.New()
	for _, part := range []string{
		version.ID, version.AssetID, strconv.Itoa(int(version.Version)), version.ResourceID,
		resource.ID, resource.ObjectKey, strconv.FormatInt(resource.StoredBytes, 10), resource.Kind,
	} {
		_, _ = h.Write([]byte(part))
		_, _ = h.Write([]byte{0})
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil))
}

// platformCritiqueAuthorizer maps Critique's read/write authorizer axis onto
// identity's fresh-account authorization. It never parses roles or trusts a
// body-supplied owner.
type platformCritiqueAuthorizer struct {
	identity *identity.Module
}

func (a *platformCritiqueAuthorizer) Authorize(ctx context.Context, caller critiqueapi.Caller, action string, target critiqueapi.AuthTarget) error {
	if a == nil || a.identity == nil {
		return fmt.Errorf("%w: identity is not wired", critiqueapi.ErrDenied)
	}
	if strings.TrimSpace(caller.UserID) == "" || strings.TrimSpace(target.OwnerUserID) == "" ||
		target.OwnerUserID != caller.UserID || strings.TrimSpace(target.Scope.Type) == "" {
		return fmt.Errorf("%w: the target is not owned by the caller", critiqueapi.ErrDenied)
	}
	subject, err := platformIdentitySubject(ctx, a.identity, caller.UserID)
	if err != nil {
		return fmt.Errorf("%w: %v", critiqueapi.ErrDenied, err)
	}
	capability := identityapi.Capability("read")
	if action != critiqueapi.ActionRead {
		capability = identityapi.Capability("write")
	}
	if err := a.identity.Authorize(ctx, subject, identityapi.AccessRequest{
		Kind: target.Scope.Type, Capability: capability, Owners: []string{target.OwnerUserID},
	}); err != nil {
		return fmt.Errorf("%w: %v", critiqueapi.ErrDenied, err)
	}
	return nil
}

// platformCritiqueStepTasks adapts ordinary capability/task submissions and
// snapshots to Critique's StepTasks port. Steps share the normal generation
// worker; Critique never talks to a provider or billing ledger directly.
type platformCritiqueStepTasks struct {
	identity *identity.Module
	tasks    *task.Module
	assets   interface {
		Pin(ctx context.Context, ownerUserID, assetID string, version int32) (assetsapi.AssetVersion, error)
	}
	versions       platformAssetVersions
	models         platformLogicalModelCatalog
	preferredModel string
}

func normalizeCritiqueTaskState(status string) string {
	status = strings.ToLower(strings.TrimSpace(status))
	if status == "cancelled" {
		return critiqueapi.TaskCanceled
	}
	return status
}

func mapCritiqueTaskError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, taskapi.ErrDenied):
		return fmt.Errorf("%w: %v", critiqueapi.ErrDenied, err)
	case errors.Is(err, taskapi.ErrNotFound):
		return fmt.Errorf("%w: %v", critiqueapi.ErrNotFound, err)
	case errors.Is(err, taskapi.ErrInvalid), errors.Is(err, taskapi.ErrFingerprintMismatch):
		return fmt.Errorf("%w: %v", critiqueapi.ErrInvalid, err)
	default:
		return fmt.Errorf("%w: %v", critiqueapi.ErrUnavailable, err)
	}
}

func (s *platformCritiqueStepTasks) SubmitStep(ctx context.Context, caller critiqueapi.Caller, submission critiqueapi.StepSubmission) (critiqueapi.StepHandle, error) {
	if s == nil || s.identity == nil || s.tasks == nil || s.assets == nil || s.versions == nil {
		return critiqueapi.StepHandle{}, fmt.Errorf("%w: critique task adapter is not wired", critiqueapi.ErrUnavailable)
	}
	if strings.TrimSpace(caller.UserID) == "" || submission.OwnerUserID != caller.UserID {
		return critiqueapi.StepHandle{}, fmt.Errorf("%w: step owner does not match the authenticated caller", critiqueapi.ErrDenied)
	}
	subject, err := platformIdentitySubject(ctx, s.identity, caller.UserID)
	if err != nil {
		return critiqueapi.StepHandle{}, fmt.Errorf("%w: %v", critiqueapi.ErrDenied, err)
	}
	modelID, err := platformChooseModel(ctx, s.models, s.preferredModel, "text")
	if err != nil {
		return critiqueapi.StepHandle{}, fmt.Errorf("%w: %v", critiqueapi.ErrUnavailable, err)
	}
	references := make([]taskapi.Reference, 0, len(submission.References))
	for _, ref := range submission.References {
		version, err := s.versions.AssetVersionByID(ctx, strings.TrimSpace(ref.InputID))
		if err != nil {
			return critiqueapi.StepHandle{}, mapCritiqueTaskError(err)
		}
		pinned, err := s.assets.Pin(ctx, caller.UserID, version.AssetID, version.Version)
		if err != nil {
			return critiqueapi.StepHandle{}, mapCritiqueTaskError(err)
		}
		if pinned.ID != version.ID {
			return critiqueapi.StepHandle{}, fmt.Errorf("%w: pinned asset version does not match the step input", critiqueapi.ErrInvalid)
		}
		references = append(references, taskapi.Reference{
			ResourceID: pinned.ResourceID, Kind: ref.Kind, Role: "reference",
		})
	}
	metadata := map[string]string{
		"critique_job_id": submission.JobID, "critique_step_id": submission.StepID,
		"critique_step_kind": submission.Kind, "critique_dimension": submission.Dimension,
		"critique_fingerprint": submission.Fingerprint, "critique_rubric_version": submission.RubricVersion,
	}
	handle, err := s.tasks.SubmitForPrincipal(ctx, taskPrincipalFromIdentity(subject), taskapi.Submission{
		Target:         taskapi.Target{Kind: "critique", ID: caller.UserID},
		ConsumerKind:   "critique",
		Application:    "critique",
		BusinessRef:    submission.JobID,
		IdempotencyKey: submission.IdempotencyKey,
		OperationID:    submission.StepID,
		Metadata:       metadata,
		Intent: taskapi.Intent{
			Capability: "text", Operation: "text", Model: modelID, Prompt: submission.Prompt,
			References: references, MaxChargeMicrocredits: submission.MaxChargeMicrocredits,
		},
	})
	if err != nil {
		return critiqueapi.StepHandle{}, mapCritiqueTaskError(err)
	}
	return critiqueapi.StepHandle{
		TaskID: handle.TaskID, OrderID: handle.OrderID,
		Status: normalizeCritiqueTaskState(handle.Status), Replayed: handle.Replayed,
	}, nil
}

// unpackCritiqueStepResult extracts the text produced by the ordinary text
// generation task. The native worker stores {"text": "..."}; a plain JSON
// result is also accepted for protocol adapters that return it directly.
func unpackCritiqueStepResult(raw json.RawMessage) []byte {
	if len(raw) == 0 {
		return nil
	}
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return []byte(raw)
	}
	text, ok := envelope["text"]
	if !ok {
		return []byte(raw)
	}
	var decoded string
	if err := json.Unmarshal(text, &decoded); err != nil {
		return []byte(raw)
	}
	// A model result envelope has only text/reasoning/usage metadata; a report
	// shape that happens to contain a text field is passed through untouched.
	for key := range envelope {
		if key != "text" && key != "reasoning" && key != "usage" {
			return []byte(raw)
		}
	}
	return []byte(decoded)
}

func (s *platformCritiqueStepTasks) StepState(ctx context.Context, caller critiqueapi.Caller, taskID string) (critiqueapi.StepState, error) {
	if s == nil || s.identity == nil || s.tasks == nil {
		return critiqueapi.StepState{}, fmt.Errorf("%w: critique task adapter is not wired", critiqueapi.ErrUnavailable)
	}
	subject, err := platformIdentitySubject(ctx, s.identity, caller.UserID)
	if err != nil {
		return critiqueapi.StepState{}, fmt.Errorf("%w: %v", critiqueapi.ErrDenied, err)
	}
	snapshot, err := s.tasks.Snapshot(ctx, taskPrincipalFromIdentity(subject), taskID)
	if err != nil {
		return critiqueapi.StepState{}, mapCritiqueTaskError(err)
	}
	return critiqueapi.StepState{
		TaskID: snapshot.ID, Status: normalizeCritiqueTaskState(snapshot.Execution.Status),
		Progress: snapshot.Execution.Progress, Stage: snapshot.Execution.Stage,
		Error: snapshot.Execution.Error, Result: unpackCritiqueStepResult(snapshot.Result),
		CancelRequested:      snapshot.Execution.CancelRequested,
		ProviderCancelStatus: snapshot.Execution.ProviderCancelStatus,
	}, nil
}

func (s *platformCritiqueStepTasks) CancelStep(ctx context.Context, caller critiqueapi.Caller, taskID string) (critiqueapi.StepCancelResult, error) {
	if s == nil || s.identity == nil || s.tasks == nil {
		return critiqueapi.StepCancelResult{}, fmt.Errorf("%w: critique task adapter is not wired", critiqueapi.ErrUnavailable)
	}
	subject, err := platformIdentitySubject(ctx, s.identity, caller.UserID)
	if err != nil {
		return critiqueapi.StepCancelResult{}, fmt.Errorf("%w: %v", critiqueapi.ErrDenied, err)
	}
	principal := taskPrincipalFromIdentity(subject)
	handle, err := s.tasks.CancelTask(ctx, principal, taskID, "critique_review_canceled")
	if err != nil {
		if errors.Is(err, taskapi.ErrConflict) {
			snapshot, snapshotErr := s.tasks.Snapshot(ctx, principal, taskID)
			if snapshotErr == nil {
				status := normalizeCritiqueTaskState(snapshot.Execution.Status)
				if status == critiqueapi.TaskSucceeded || status == critiqueapi.TaskFailed || status == critiqueapi.TaskCanceled {
					return critiqueapi.StepCancelResult{Canceled: status == critiqueapi.TaskCanceled, Status: status}, nil
				}
			}
		}
		return critiqueapi.StepCancelResult{}, mapCritiqueTaskError(err)
	}
	status := normalizeCritiqueTaskState(handle.Status)
	return critiqueapi.StepCancelResult{
		Canceled: status == critiqueapi.TaskCanceled, Status: status,
		CancelRequested: handle.CancelRequested, ProviderCancelStatus: handle.ProviderCancelStatus,
	}, nil
}
