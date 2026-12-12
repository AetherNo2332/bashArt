package bootstrap

import (
	"context"
	"encoding/json"
	"testing"
	"time"
	"yingce/backend/internal/canvas"
	canvasapp "yingce/backend/internal/canvas/application"
	cp "yingce/backend/internal/creationplatform"
	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/logicalmodel"
	tasks "yingce/backend/internal/task/canvasbinding"
)

func injectCanvasCreationTestRuntime(t *testing.T, svc *Host) {
	t.Helper()
	if svc == nil || svc.repo == nil {
		t.Fatal("canvas/creation fixture requires repository")
	}
	if svc.CanvasService == nil {
		hub := svc.CanvasRealtime
		if hub == nil {
			hub = canvas.NewRealtimeHub(nil)
		}
		runtime, err := legacyFixtureNewStep15CanvasRuntime(svc.repo, svc, hub)
		if err != nil {
			t.Fatal(err)
		}
		if err := svc.SetCanvasRuntime(runtime.Commands, runtime.Tasks, runtime.Sink, runtime.Router, runtime.Domain, runtime.Host, runtime.Hub); err != nil {
			t.Fatal(err)
		}
		svc.CanvasStoryboard = runtime.Storyboard
		svc.SubmitCanvasStoryboardInTx = runtime.SubmitStoryboardInTx
	}
	if svc.CreationApplication == nil {
		run, err := legacyFixtureNewStep15CreationApplication(svc.repo, svc, svc.CanvasService.ValidateCanvasMediaAssets)
		if err != nil {
			t.Fatal(err)
		}
		runtime, err := legacyFixtureNewStep15CreationRuntime(svc.repo, svc, run)
		if err != nil {
			t.Fatal(err)
		}
		svc.CreationApplication, svc.CreationGeneration, svc.CreationPlatformRuntime = runtime.Run, runtime.Gateway, runtime.Platform
	}
}
func (s *Host) CanvasTaskSubmitter() *legacyFixtureStep15CanvasSubmitter {
	return legacyFixtureNewStep15CanvasSubmitter(s, s.repo)
}
func withLegacyCanvasScopes(principal identity.Principal) identity.Principal {
	if principal.HasCapability(identity.CapabilityRead) {
		principal.Scopes = append(principal.Scopes, "canvas.read")
	}
	if principal.HasCapability(identity.CapabilityWrite) {
		principal.Scopes = append(principal.Scopes, "canvas.write", "generation.submit")
	}
	return principal
}
func creationTestRaw(value any) json.RawMessage {
	raw, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return raw
}
func creationTestTask(req CreateTaskRequest) cpapp.TaskRequest {
	return cpapp.TaskRequest{ProjectID: req.ProjectID, Type: req.Type, Operation: req.Operation, Prompt: req.Prompt, Provider: req.Provider, Model: req.Model, LogicalModelID: req.LogicalModelID, RouteKind: req.RouteKind, IdempotencyKey: req.IdempotencyKey, ClientOperationID: req.ClientOperationID, Input: creationTestRaw(req.Input), TraceID: req.TraceID, RequestID: req.RequestID, WorkbenchKind: req.workbenchKind}
}
func creationTestMap(raw json.RawMessage, err error) (map[string]any, error) {
	if err != nil {
		return nil, err
	}
	var out map[string]any
	err = json.Unmarshal(raw, &out)
	return out, err
}
func (s *Host) prepareCanvasStoryboardSplit(ctx context.Context, user, canvas string, req canvasapp.StoryboardSplitRequest, admission *taskAdmission) (*canvasapp.StoryboardSplitPlan, error) {
	var value *cpapp.Admission
	if admission != nil {
		value = &cpapp.Admission{ID: admission.ID, MaxCharge: admission.MaxCharge, AgentRunID: admission.AgentRunID, GenerationID: admission.GenerationID, ApprovalID: admission.ApprovalID, Status: admission.Status, Stage: admission.Stage}
	}
	return s.CanvasStoryboard.PrepareStoryboardSplit(ctx, user, canvas, req, value)
}
func (s *Host) signStoryboardQuote(key string, expiresTime time.Time) (string, error) {
	return s.CanvasStoryboard.SignStoryboardQuote(key, expiresTime)
}

var _ tasks.TaskHandle

func creationTestPlatformTask(s *Host, user string, req cp.GenerationRequest) (CreateTaskRequest, error) {
	value, err := s.CreationGeneration.PlatformTaskRequestRaw(user, creationTestRaw(req))
	if err != nil {
		return CreateTaskRequest{}, err
	}
	var input map[string]any
	if err := logicalmodel.DecodeStateJSON(value.Input, &input); err != nil {
		return CreateTaskRequest{}, err
	}
	return CreateTaskRequest{ProjectID: value.ProjectID, Type: value.Type, Operation: value.Operation, Prompt: value.Prompt, Provider: value.Provider, Model: value.Model, LogicalModelID: value.LogicalModelID, Input: input, TraceID: value.TraceID, RequestID: value.RequestID}, nil
}

// The owner hydrates references; this fixture only writes its successful Raw
// result back into the caller's existing map. Owner errors pass through intact.
func (s *Host) hydrateTaskMediaReferences(user string, input map[string]any) error {
	if s == nil || s.CreationGeneration == nil {
		return cpapp.ErrApplicationUnavailable
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return err
	}
	raw, err = s.CreationGeneration.HydrateTaskMediaReferencesRaw(user, raw)
	if err != nil {
		return err
	}
	var hydrated map[string]any
	if err := logicalmodel.DecodeStateJSON(raw, &hydrated); err != nil {
		return err
	}
	for key := range input {
		delete(input, key)
	}
	for key, value := range hydrated {
		input[key] = value
	}
	return nil
}
