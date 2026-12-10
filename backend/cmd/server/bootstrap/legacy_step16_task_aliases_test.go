package bootstrap

import (
	"context"
	"encoding/json"
	"time"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/provider"
	"yingce/backend/internal/provider/text"
	"yingce/backend/internal/repository"
	taskmod "yingce/backend/internal/task"
	taskapp "yingce/backend/internal/task/application"
	taskruntime "yingce/backend/internal/task/runtime"
)

var (
	validateTaskType           = taskmod.ValidateType
	canRunProviderTask         = taskapp.CanRunProviderTask
	taskLeaseRenewContext      = taskapp.LeaseRenewContext
	taskTypeProducesStoredFile = taskapp.ProducesStoredFile
	validateStoredFileCapacity = taskapp.ValidateStoredFileCapacity
	workbenchKindFromTaskInput = taskmod.WorkbenchKind
	providerRejectedSubmission = generation.ProviderRejectedSubmission
	recordTaskDiagnostic       = taskruntime.RecordTaskDiagnostic
	taskExecutionDiagnostic    = taskmod.ExecutionDiagnostic
	publicTaskInputJSON        = taskmod.PublicTaskInputJSON
	taskMediaPreview           = taskmod.MediaPreview
	taskClientContext          = taskmod.ClientContextOf
	taskSummaryForOutput       = taskmod.SummaryOf
	taskSummariesForOutput     = taskmod.Summaries
	taskFailureMessage         = taskapp.FailureMessage
	generationMediaAssetID     = taskmod.GenerationMediaAssetID
)

func taskForOutput(t model.Task) *model.Task { v := taskmod.PublicTask(t); return &v }
func normalizeTaskInput(input map[string]any) (map[string]any, error) {
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	return normalizeTaskInputRawForFixture(raw)
}
func normalizeTaskInputRawForFixture(raw json.RawMessage) (map[string]any, error) {
	var err error
	raw, err = taskapp.NormalizeTaskInputRaw(raw)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	err = json.Unmarshal(raw, &out)
	return out, err
}
func resolveExplicitTaskRouteKind(req CreateTaskRequest, input map[string]any) (string, error) {
	raw, err := json.Marshal(input)
	if err != nil {
		return "", err
	}
	return taskapp.ResolveExplicitTaskRouteKind(taskapp.TaskIntent{RouteKind: req.RouteKind, LogicalModelID: req.LogicalModelID, Input: raw})
}
func taskInputUsesCustomChannel(input map[string]any) bool {
	raw, err := json.Marshal(input)
	if err != nil {
		return false
	}
	custom, err := taskapp.UsesCustomChannel(raw)
	return err == nil && custom
}
func applyRoutedProviderSelection(input map[string]any, route *logicalmodel.RoutedModel) map[string]any {
	raw, err := json.Marshal(input)
	if err != nil {
		panic(err)
	}
	raw, err = taskapp.ApplyRoutedProviderSelection(raw, route)
	if err != nil {
		panic(err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		panic(err)
	}
	return out
}
func (s *Host) requireStoredFileCapacityForTask(user, kind string, policy platform.RuntimePolicySetting) error {
	return s.TaskApplication.RequireStoredFileCapacity(user, kind, legacyFixtureStep16TaskPolicy(policy))
}
func (s *Host) requireCustomChannelsForTaskInput(input map[string]any) error {
	raw, err := json.Marshal(input)
	if err != nil {
		return err
	}
	custom, err := taskapp.UsesCustomChannel(raw)
	if err != nil || !custom {
		return err
	}
	return s.Platform().RequireFeature(platform.FeatureCustomChannels)
}

func (s *Host) resolveTaskModelSelection(user string, input map[string]any, logicalID, kind, operation string, _ bool) (*taskmod.Routing, map[string]any, error) {
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, nil, err
	}
	route, raw, err := s.TaskApplication.PrepareModelRoute(user, taskapp.TaskIntent{LogicalModelID: logicalID, Operation: operation, Input: raw}, taskapp.SubmissionAuthority{}, kind)
	var out map[string]any
	if len(raw) > 0 {
		if decodeErr := json.Unmarshal(raw, &out); decodeErr != nil {
			return nil, nil, decodeErr
		}
	}
	return route, out, err
}

const newAPIChannel2TaskSyncMaxAge = taskapp.NewAPIChannel2TaskSyncMaxAge
const providerCancellationConfirmed = generation.CancellationConfirmed

var taskResultText = text.TaskResultText
var isRouteDispatchUncertain = logicalmodel.IsRouteDispatchUncertain

func taskExecutionTimeout(t *model.Task, p platform.RuntimeTaskPolicy) time.Duration {
	return taskapp.ExecutionTimeout(t, legacyFixtureStep16TaskPolicy(platform.RuntimePolicySetting{Task: p}).Timeouts, t != nil && cloudAgentModelOperation(t))
}
func taskExecutionTimeoutWithPolicy(kind string, p platform.RuntimeTaskPolicy) time.Duration {
	return taskapp.ExecutionTimeout(&model.Task{Type: kind}, legacyFixtureStep16TaskPolicy(platform.RuntimePolicySetting{Task: p}).Timeouts, false)
}
func (s *Host) shouldDeferProviderTask(t model.Task, input string, cause error) bool {
	policy := taskapp.ProviderPollPolicy{ResolveConfig: s.resolveProviderConfig, ProtocolFacts: func(id string) (taskapp.ProtocolFacts, bool) {
		a, ok := standaloneGenerationEngine().ProtocolRegistry().Get(id)
		if !ok {
			return taskapp.ProtocolFacts{}, false
		}
		m := a.Metadata()
		return taskapp.ProtocolFacts{DetachedPolling: m.DetachedPolling, Poll: m.Poll, Execution: m.Execution}, true
	}}
	return policy.ShouldDefer(t, input, cause)
}
func (s *Host) shouldDeferVideoProviderTask(t model.Task, input string, cause error) bool {
	return s.shouldDeferProviderTask(t, input, cause)
}
func createTaskWithStorageQuotaRepository(repo *repository.Repository, t *model.Task, o *model.BillingOrder, p platform.RuntimePolicySetting, hook repository.TaskCreateHook, records ...*model.PlatformSubmission) error {
	return step16CommitFixtureTransaction(repo, t, o, p, hook, records...)
}
func cancelProviderTask(ctx context.Context, c generation.Config, id string) error {
	return standaloneGenerationEngine().CancelProviderTask(ctx, generation.Input{Config: c}, id)
}
func queryProviderCancellation(ctx context.Context, c generation.Config, id string) (generation.CancellationOutcome, string, error) {
	return standaloneGenerationEngine().QueryProviderCancellation(ctx, generation.Input{Config: c}, id)
}
func withProviderSubmissionKey(ctx context.Context, a *model.RouteAttempt) context.Context {
	if a == nil {
		return ctx
	}
	return generation.WithSubmissionKey(ctx, provider.SubmissionKey(a.TaskID, a.ID))
}
