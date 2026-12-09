package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"strings"
	"yingce/backend/internal/agent/pi"
	"yingce/backend/internal/agent/sessiontask"
	"yingce/backend/internal/billing"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/mediaflow"
	canvasapp "yingce/backend/internal/canvas/application"
	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	taskapp "yingce/backend/internal/task/application"
)

type PiModelStepRequest struct {
	Canonical   canonicalAgentRequest      `json:"canonical"`
	HarnessHash string                     `json:"harnessHash,omitempty"`
	Harness     *cloudAgentHarnessSnapshot `json:"harness,omitempty"`
	Sections    []PiSystemPromptSection    `json:"sections,omitempty"`
}
type PiSystemPromptSection = pi.SystemPromptSection
type PiModelStepView struct {
	Decision        string             `json:"decision,omitempty"`
	ModelLimits     PiAgentModelLimits `json:"modelLimits"`
	ProjectedTokens int                `json:"projectedTokens,omitempty"`
	TaskID          string             `json:"taskId"`
	Status          string             `json:"status"`
	TextDraft       string             `json:"textDraft,omitempty"`
	Result          json.RawMessage    `json:"result,omitempty"`
	Error           string             `json:"error,omitempty"`
}

func (s *Service) PiModelStep(userID, runID, owner string, request PiModelStepRequest) (*PiModelStepView, error) {
	return s.piModelStep(userID, runID, owner, request, false)
}
func (s *Service) PiModelPreflight(userID, runID, owner string, request PiModelStepRequest) (*PiModelStepView, error) {
	return s.piModelStep(userID, runID, owner, request, true)
}
func (s *Service) piModelStep(userID, runID, owner string, request PiModelStepRequest, preflight bool) (*PiModelStepView, error) {
	run, view, err := s.piModelStepLeasedRun(userID, runID, owner)
	if run == nil || err != nil {
		return view, err
	}
	state, err := s.piModelStepState(run)
	if err != nil {
		return nil, err
	}
	if err := normalizePiModelStepCanonical(&state, &request); err != nil {
		return nil, err
	}
	fingerprint, err := piModelStepFingerprint(request)
	if err != nil {
		return nil, err
	}
	if view, resumed, err := s.piModelStepResume(userID, runID, owner, &state, fingerprint); resumed {
		return view, err
	}
	if err := s.piModelStepGate(run, &state, request); err != nil {
		return nil, err
	}
	state.PiModelStepFingerprint = fingerprint
	if err := piModelStepCheckDisclosure(&state, request); err != nil {
		return nil, err
	}
	input, modelBudget, err := s.piModelStepTaskInput(run, &state, &request)
	if err != nil {
		return nil, err
	}
	if err := piModelStepVerifyContract(&state, request, preflight); err != nil {
		return nil, err
	}
	if len(request.Sections) > 0 {
		state.SystemPromptSections = request.Sections
	}
	pressure := s.cloudAgentContextPressure(request.Canonical, state.Request.Prompt, state.Request)
	cloudAgentExpireTokenAnchorForSelection(run.ID, &state)
	projected, _ := cloudAgentProjectedInputTokens(pressure, &state)
	view = &PiModelStepView{Status: "ready", Decision: "model", ModelLimits: modelBudget, ProjectedTokens: projected}
	if state.ContextCompaction != nil {
		view.Status, view.Decision = "waiting_compaction", "compact"
		return view, nil
	}
	if preflight {
		return view, nil
	}
	return s.piModelStepEnqueue(userID, runID, owner, run, &state, input)
}
func normalizePiModelStepCanonical(state *cloudAgentRuntime, request *PiModelStepRequest) error {
	canonical, err := projectCloudAgentRunContext(state, request.Canonical)
	if err != nil {
		return kernel.Forbidden(err.Error())
	}
	request.Canonical = canonical
	return nil
}
func (s *Service) piModelStepLeasedRun(userID, runID, owner string) (*model.CloudAgentExecution, *PiModelStepView, error) {
	run, err := s.piAgentLeasedRun(userID, runID, owner)
	if err != nil {
		var terminal bool
		run, terminal = s.piTerminalRunAfterLeaseFailure(userID, runID, owner)
		if !terminal {
			return nil, nil, err
		}
		return nil, &PiModelStepView{Status: run.Status, Error: run.FailureMessage}, nil
	}
	if cloudAgentRunTerminal(run.Status) {
		return nil, &PiModelStepView{Status: run.Status, Error: run.FailureMessage}, nil
	}
	return run, nil, nil
}
func (s *Service) piModelStepState(run *model.CloudAgentExecution) (cloudAgentRuntime, error) {
	state, err := cloudAgentDecode(run)
	if err != nil {
		return state, err
	}
	if err := validateCloudAgentExecutionPolicy(&state); err != nil {
		message := "本轮使用旧版执行合同，已归档；请在新一轮继续对话"
		if cloudAgentAwaitingFirstStep(&state) {
			if failErr := s.failCloudAgentFirstStepAdmission(run, &state, kernel.Forbidden(message)); failErr != nil {
				return state, failErr
			}
		} else if failErr := s.failCloudAgent(run, &state, message); failErr != nil {
			return state, failErr
		}
		return state, kernel.Forbidden(message)
	}
	state.StepLimits, err = s.cloudAgentStepLimits()
	if err != nil {
		return state, err
	}
	state.CallLimits = state.StepLimits.CallLimits
	return state, nil
}
func (s *Service) piModelStepResume(userID, runID, owner string, state *cloudAgentRuntime, fingerprint string) (*PiModelStepView, bool, error) {
	if state.ActiveTaskID != "" {
		if state.ContextCompaction != nil {
			return &PiModelStepView{Status: "waiting_compaction", Decision: "compact", ModelLimits: s.cloudAgentContextBudgetForRequest(state.Request)}, true, nil
		}
		if state.PiModelStepFingerprint != "" && state.PiModelStepFingerprint != fingerprint {
			return nil, true, kernel.Forbidden("Pi 模型步骤请求与当前在途任务不一致")
		}
		view, err := s.PiModelStepView(userID, runID, owner, state.ActiveTaskID)
		return view, true, err
	}
	if state.PiModelStepFingerprint != "" && state.PiModelStepFingerprint == fingerprint && state.LastStepTaskID != "" {
		view, err := s.PiModelStepView(userID, runID, owner, state.LastStepTaskID)
		return view, true, err
	}
	return nil, false, nil
}
func (s *Service) piModelStepGate(run *model.CloudAgentExecution, state *cloudAgentRuntime, request PiModelStepRequest) error {
	if err := s.authorizeRegisteredAgentRun(run, state); err != nil {
		return err
	}
	if run.Status != "running" && run.Status != "queued" {
		return kernel.Forbidden("Agent 当前状态不允许继续请求模型")
	}
	if cloudAgentStepBudgetExhausted(state) {
		message := fmt.Sprintf("达到 %d 次模型调用上限，本轮已停止", state.callLimits().stepLimit(state.Request))
		if err := s.failCloudAgent(run, state, message); err != nil {
			return err
		}
		return kernel.Forbidden(message)
	}
	if len(request.Canonical.Messages) == 0 || len(request.Canonical.Messages) > 500 || len(request.Canonical.SystemPrompt) > 128<<10 {
		return kernel.BadAuthRequest("Pi 模型上下文无效")
	}
	return nil
}
func piModelStepCheckDisclosure(state *cloudAgentRuntime, request PiModelStepRequest) error {
	if policy := strings.TrimSpace(state.Canonical.SystemPrompt); policy != "" {
		if !strings.Contains(request.Canonical.SystemPrompt, policy) {
			return kernel.Forbidden("Pi 模型请求缺少服务端策略")
		}
	}
	if state.Capabilities != nil && state.Capabilities.DirectoryVersion == agentCapabilityDirectoryVersion {
		return piModelStepMatchesFrozenTools(state, request.Canonical.Tools)
	}
	if err := piModelStepRequestedToolsDisclosed(state, request); err != nil {
		return err
	}
	requestedNames := cloudAgentToolNames(request.Canonical.Tools)
	for _, previous := range state.AdvertisedToolNames {
		if state.CallIndex >= len(state.Calls) && !cloudAgentRunAllowsTool(state, previous) {
			continue
		}
		if !cloudAgentContainsString(requestedNames, previous) {
			return kernel.Forbidden("Pi 模型请求不能移除已披露工具")
		}
	}
	if err := cloudAgentToolSchemaDrift(state.Canonical.Tools, request.Canonical.Tools); err != nil {
		return kernel.Forbidden(err.Error())
	}
	return nil
}
func piModelStepMatchesFrozenTools(state *cloudAgentRuntime, requested []map[string]any) error {
	expected := agentSchemasByName(cloudAgentToolsNamed(state.Canonical.Tools, cloudAgentNextAdvertisedToolNames(state)))
	if len(requested) != len(expected) {
		return kernel.Forbidden("Pi 模型工具数量与本轮冻结目录不一致")
	}
	for _, schema := range requested {
		name, _ := cloudAgentToolSchemaIdentity(schema)
		want, _ := json.Marshal(expected[name])
		actual, err := json.Marshal(schema)
		if expected[name] == nil || err != nil || string(want) != string(actual) || !cloudAgentRunAllowsTool(state, name) {
			return kernel.Forbidden("Pi 模型工具与本轮冻结目录不一致")
		}
		delete(expected, name)
	}
	return nil
}
func piModelStepRequestedToolsDisclosed(state *cloudAgentRuntime, request PiModelStepRequest) error {
	allowed := map[string]bool{}
	nextNames := state.AdvertisedToolNames
	if len(nextNames) == 0 {
		nextNames = cloudAgentToolNames(state.Canonical.Tools)
	}
	for _, tool := range cloudAgentToolsNamed(state.Canonical.Tools, nextNames) {
		function, _ := tool["function"].(map[string]any)
		allowed[stringField(function, "name")] = true
	}
	for _, tool := range request.Canonical.Tools {
		function, _ := tool["function"].(map[string]any)
		name := stringField(function, "name")
		if !allowed[name] || !cloudAgentRunAllowsTool(state, name) {
			return kernel.Forbidden("Pi 模型请求包含未披露工具")
		}
	}
	return nil
}
func (s *Service) piModelStepTaskInput(run *model.CloudAgentExecution, state *cloudAgentRuntime, request *PiModelStepRequest) (map[string]any, cloudAgentContextBudget, error) {
	request.Canonical.PromptCacheKey = cloudAgentPromptCacheKeyForRequest(state.Request.CanvasID, cloudAgentPromptCacheIdentity(cloudAgentCacheRequest(state), state.Policy), state.Canonical.SystemPrompt, request.Canonical.Tools)
	request.Canonical.Messages = append(request.Canonical.Messages, state.callLimitFacts())
	state.DisclosureVersion = cloudAgentToolDisclosureVersion
	state.AdvertisedToolNames = cloudAgentToolNames(request.Canonical.Tools)
	references, refErr := s.piModelStepImageReferences(run, state, &request.Canonical)
	if refErr != nil {
		return nil, cloudAgentContextBudget{}, kernel.BadAuthRequest(cloudAgentSafeToolError(refErr))
	}
	request.Canonical.Messages = cloudAgentAppendReferenceContext(state.CreativeAnchor, request.Canonical.Messages)
	deliveredNodes := deliveredImageNodeIDs(request.Canonical)
	state.cloudAgentSettleImageDelivery(deliveredNodes, len(deliveredNodes))
	remaining := int64(math.Floor(state.Request.Budget.MaxCredits * float64(billing.CreditScale)))
	if remaining <= 0 {
		return nil, cloudAgentContextBudget{}, kernel.BadAuthRequest("Agent 累计预算已耗尽")
	}
	stepThinking := cloudAgentThinkingLevel(state.Policy.ReasoningMode, state.ForceThinkingOff)
	stepOutputTokens := cloudAgentStepOutputBudget(state.StepLimits, state.BoostStepOutputBudget)
	modelBudget := s.cloudAgentContextBudgetForRequest(state.Request)
	if stepOutputTokens <= 0 || stepOutputTokens > modelBudget.MaxOutputTokens {
		stepOutputTokens = modelBudget.MaxOutputTokens
	}
	input := map[string]any{
		"mode": "text", "prompt": state.Request.Prompt,
		"agentRequests": map[string]any{"canonical": request.Canonical},
		"config":        map[string]any{"channelId": state.Request.ChannelID, "channelModelKey": state.Request.ChannelModelKey, "model": kernel.FirstNonEmpty(state.Request.ChannelModelKey, state.Request.Model)},
		"textOptions":   map[string]any{"stream": true, "thinkingLevel": stepThinking, "maxOutputTokens": stepOutputTokens},
	}
	if len(references) > 0 {
		input["referenceImages"] = references
	}
	return input, modelBudget, nil
}
func piModelStepVerifyContract(state *cloudAgentRuntime, request PiModelStepRequest, preflight bool) error {
	if err := verifyPiSystemPromptSections(request); err != nil {
		return err
	}
	originalSnapshot, originalPromptContract := state.Snapshot, state.PromptContract
	if preflight && state.Snapshot != nil {
		copy := *state.Snapshot
		state.Snapshot = &copy
	}
	switch {
	case cloudAgentAwaitingFirstStep(state):
		if err := cloudAgentFreezeFirstStepContract(state, request.HarnessHash, request.Harness, request.Canonical.SystemPrompt); err != nil {
			return kernel.Forbidden(err.Error())
		}
	case state.ContractVersion >= cloudAgentContractVersionFirstStep:
		if err := cloudAgentVerifyFrozenContract(state); err != nil {
			return kernel.Forbidden(err.Error())
		}
		if err := cloudAgentHarnessMatchesSnapshot(state.Snapshot, request.HarnessHash, request.Harness); err != nil {
			return kernel.Forbidden(err.Error())
		}
		if err := cloudAgentVerifyAssembledPrompt(state, request.Canonical.SystemPrompt); err != nil {
			return kernel.Forbidden(err.Error())
		}
	default:
		if hash := strings.TrimSpace(request.HarnessHash); hash != "" {
			if state.PromptContract == "" {
				state.PromptContract = hash
			} else if state.PromptContract != hash {
				return kernel.Forbidden("本轮运行的提示合同与当前 agent 装配不一致（Harness 已变更），请重新发起对话")
			}
		}
	}
	if preflight {
		state.Snapshot, state.PromptContract = originalSnapshot, originalPromptContract
	}
	return nil
}
func (s *Service) piModelStepEnqueue(userID, runID, owner string, run *model.CloudAgentExecution, state *cloudAgentRuntime, input map[string]any) (*PiModelStepView, error) {
	req := CreateTaskRequest{ProjectID: agentTaskProjectID(state.Request), Type: "canvas_text", Operation: cloudAgentStepOperation, Prompt: state.Request.Prompt, Model: state.Request.Model, LogicalModelID: state.Request.LogicalModelID, Input: input}
	firstStep := cloudAgentAwaitingFirstStep(state)
	state.PiNoToolTaskID, state.PiNoToolNudge = "", ""
	state.PiModelFailureNudge = ""
	if err := s.enqueueCloudAgentTask(run, state, req, nil); err != nil {
		if firstStep && !errors.Is(err, repository.ErrCreationConflict) {
			if failErr := s.failCloudAgentFirstStepAdmission(run, state, err); failErr != nil && !errors.Is(failErr, repository.ErrCreationConflict) {
				return nil, err
			}
		}
		return nil, err
	}
	latest, err := s.repo.CloudAgent(userID, runID)
	if err != nil {
		return nil, err
	}
	if latest.ActiveTaskID == "" {
		return nil, fmt.Errorf("Pi model task was not persisted")
	}
	return s.PiModelStepView(userID, runID, owner, latest.ActiveTaskID)
}
func (s *Service) PiModelStepView(userID, runID, owner, taskID string) (*PiModelStepView, error) {
	run, err := s.piAgentLeasedRun(userID, runID, owner)
	if err != nil {
		if terminalRun, terminal := s.piTerminalRunAfterLeaseFailure(userID, runID, owner); terminal {
			return &PiModelStepView{TaskID: taskID, Status: terminalRun.Status, Error: terminalRun.FailureMessage}, nil
		}
		return nil, err
	}
	if cloudAgentRunTerminal(run.Status) {
		return &PiModelStepView{TaskID: taskID, Status: run.Status, Error: run.FailureMessage}, nil
	}
	state, err := cloudAgentDecode(run)
	if err != nil {
		return nil, err
	}
	if state.ActiveTaskID != taskID && state.LastStepTaskID != taskID {
		return nil, kernel.Forbidden("模型任务不属于当前 Pi 步骤")
	}
	task, err := s.repo.TaskForUser(userID, taskID)
	if err != nil {
		return nil, err
	}
	if cloudAgentTaskTerminal(task.Status) && cloudAgentStepTimedOut(task) {
		if err := s.failCloudAgentStepTimeout(run, &state, task); err != nil {
			return nil, err
		}
		text, _ := cloudAgentModelFailure(task)
		return &PiModelStepView{TaskID: task.ID, Status: "failed", Error: text}, nil
	}
	if task.Status == model.TaskStatusSucceeded && state.PiAssistantCheckpointTaskID != taskID && state.PiToolBatchTaskID != taskID {
		var output struct {
			Calls  []cloudAgentCall `json:"toolCalls"`
			Legacy []cloudAgentCall `json:"tool_calls"`
		}
		if err := json.Unmarshal([]byte(task.ResultJSON), &output); err != nil {
			return nil, err
		}
		if message := cloudAgentOutputViolation("", max(len(output.Calls), len(output.Legacy)), state.callLimits()); message != "" {
			if err := s.failCloudAgent(run, &state, message); err != nil {
				return nil, err
			}
			return &PiModelStepView{TaskID: task.ID, Status: "failed", Error: message}, nil
		}
	}
	draft := state.ActiveTextDraft
	if draft == "" {
		draft = task.TextDraft
	}
	view := &PiModelStepView{TaskID: task.ID, Status: string(task.Status), TextDraft: draft}
	if cloudAgentTaskTerminal(task.Status) {
		view.Result = json.RawMessage(task.ResultJSON)
		view.Error = task.Error
	}
	return view, nil
}

type cloudAgentTaskEnqueue struct {
	documentsForStore  func(*repository.Repository) (canvasapp.AgentDocumentPort, error)
	RegisterStoryboard func(*repository.Repository, *model.CloudAgentExecution, string, *cloudAgentMediaPlan, *model.Task) error
	run                *model.CloudAgentExecution
	state              *cloudAgentRuntime
	req                CreateTaskRequest
	media              *cloudAgentMediaPlan
	prepared           *cloudAgentPreparedMedia
	approvalID         string
	generationID       string
	prepare            *creationTaskPreparation
	task               *model.Task
	input              sessiontask.Input
	contextPressure    *cloudAgentContextPressure
	requestCanonical   canonicalAgentRequest
	policy             platform.RuntimePolicySetting
}

func (s *Service) enqueueCloudAgentTask(run *model.CloudAgentExecution, state *cloudAgentRuntime, req CreateTaskRequest, media *cloudAgentMediaPlan) error {
	if s == nil || run == nil || state == nil {
		return sessiontask.ErrUnavailable
	}
	enqueue := &cloudAgentTaskEnqueue{run: run, state: state, req: req, media: media, documentsForStore: s.AgentCanvasDocumentPortForStore, RegisterStoryboard: s.registerCloudAgentStoryboardTask}
	return sessiontask.Enqueue(sessiontask.EnqueuePorts{
		Orders: func() (map[string]model.BillingOrder, error) {
			return s.repo.BillingOrdersByTaskIDs(run.UserID, state.TaskIDs)
		},
		Exhausted:    func() error { return s.failCloudAgent(run, state, "Agent 累计预算已耗尽") },
		PrepareMedia: func() (bool, error) { return s.prepareCloudAgentTaskEnqueueMedia(enqueue) },
		Admit:        func(remaining int64) (bool, error) { return s.admitCloudAgentTaskEnqueue(enqueue, remaining) },
		Atomic:       func(apply func() error) error { s.storageMu.Lock(); defer s.storageMu.Unlock(); return apply() },
		Commit: func() error {
			return s.repo.MutateCloudAgent(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, repo *repository.Repository) error {
				return enqueue.commit(current, repo, s.CommitTransactionTask)
			})
		},
		RollbackMedia: func(cause error) error {
			latest, err := s.repo.CloudAgent(run.UserID, run.ID)
			if err != nil || latest.Revision != run.Revision {
				return cause
			}
			fresh, err := cloudAgentDecode(latest)
			if err != nil {
				return err
			}
			return s.cloudAgentMediaError(latest, &fresh, "admission", false, false, cause)
		},
	}, sessiontask.Admission{Media: media != nil, MaxCredits: state.Request.Budget.MaxCredits, CreditScale: billing.CreditScale})
}
func (s *Service) prepareCloudAgentTaskEnqueueMedia(enqueue *cloudAgentTaskEnqueue) (bool, error) {
	run, state := enqueue.run, enqueue.state
	var approved *cloudAgentPreparedMedia
	approvalID := ""
	if state.Approval != nil {
		approved = state.Approval.Prepared
		approvalID = state.Approval.ID
	}
	choice, ok := canvasruntime.ChoosePrepared(enqueue.media.Prepared, approved, approvalID)
	if !ok {
		return true, s.cloudAgentMediaError(run, state, "admission", false, false, cpapp.CreationConflict("缺少已批准的生成准备态，请重新申请审批；未提交任务"))
	}
	enqueue.prepared = choice.Prepared
	enqueue.approvalID = choice.ApprovalID
	enqueue.generationID = choice.Prepared.GenerationID
	refs, err := cloudAgentPreparedReferences(s.repo, run.UserID, choice.Prepared)
	if err != nil {
		return true, s.cloudAgentMediaError(run, state, "admission", false, false, err)
	}
	if enqueue.req.Input == nil {
		enqueue.req.Input = map[string]any{}
	}
	for _, field := range canvasruntime.PreparedReferenceFields() {
		delete(enqueue.req.Input, field)
	}
	for field, value := range refs {
		enqueue.req.Input[field] = value
	}
	return false, nil
}
func (s *Service) admitCloudAgentTaskEnqueue(enqueue *cloudAgentTaskEnqueue, remaining int64) (bool, error) {
	run, state := enqueue.run, enqueue.state
	var route *pinnedLogicalRoute
	if enqueue.prepared != nil {
		route = enqueue.prepared.PinnedRoute
	}
	admitted, err := sessiontask.Admit(sessiontask.AdmitFacts{UserID: run.UserID, RunID: run.ID, Operation: enqueue.req.Operation,
		GenerationID: enqueue.generationID, ApprovalID: enqueue.approvalID, TaskCount: len(state.TaskIDs), Remaining: remaining, Media: enqueue.media != nil, PinnedRoute: route}, sessiontask.AdmitPorts{
		Create: func(admission *taskapp.Admission, preparation *taskapp.Preparation) (*model.Task, error) {
			enqueue.prepare = preparation
			enqueue.req.admission = admission
			enqueue.req.creationPrepare = preparation
			task, err := s.CreateTask(run.UserID, enqueue.req)
			enqueue.task = task
			return task, err
		},
		Failed:  func(err error) error { return s.cloudAgentTaskCreateFailure(enqueue, err) },
		Protect: func(task *model.Task) (sessiontask.Input, error) { return s.protectCloudAgentTaskInput(enqueue) },
		Pressure: func(raw json.RawMessage) error {
			var canonical canonicalAgentRequest
			if err := json.Unmarshal(raw, &canonical); err != nil {
				return err
			}
			enqueue.requestCanonical = canonical
			value := s.cloudAgentContextPressure(canonical, state.Request.Prompt, state.Request)
			enqueue.contextPressure = &value
			return nil
		},
		Policy: func() error {
			policy, err := s.Platform().RuntimePolicy()
			if err == nil {
				enqueue.policy = policy
			}
			return err
		},
		MediaError: func(err error) error { return s.cloudAgentMediaError(run, state, "admission", false, false, err) },
	})
	if err != nil || admitted.Stopped {
		return true, err
	}
	enqueue.task = admitted.Task
	enqueue.prepare = admitted.Preparation
	enqueue.input = admitted.Input
	return false, nil
}
func (s *Service) cloudAgentTaskCreateFailure(enqueue *cloudAgentTaskEnqueue, cause error) error {
	run, state := enqueue.run, enqueue.state
	return sessiontask.CreateFailure(sessiontask.FailureFacts{Media: enqueue.media != nil, FirstStep: cloudAgentAwaitingFirstStep(state)}, sessiontask.FailurePorts{
		Media:    func(err error) error { return s.cloudAgentMediaError(run, state, "admission", false, false, err) },
		Refund:   func(err error) error { return s.failCloudAgentFirstStepAdmission(run, state, err) },
		Conflict: func(err error) bool { return errors.Is(err, repository.ErrCreationConflict) },
		Log:      func(err error) { log.Printf("agent first-step admission refund: run=%s %v", run.ID, err) },
		Fail:     func(err error) error { return s.failCloudAgent(run, state, cloudAgentSafeToolError(err)) },
	}, cause)
}
func (s *Service) protectCloudAgentTaskInput(enqueue *cloudAgentTaskEnqueue) (sessiontask.Input, error) {
	run, state, task := enqueue.run, enqueue.state, enqueue.task
	requestedConfig, _ := enqueue.req.Input["config"].(map[string]any)
	requested, err := json.Marshal(requestedConfig)
	if err != nil {
		return sessiontask.Input{}, err
	}
	input, err := sessiontask.ProtectInput(json.RawMessage(task.InputJSON), requested, enqueue.media != nil, sessiontask.InputPorts{
		ValidateMedia: mediaflow.ValidateResolvedOptions,
		Protect:       s.SettingsSecrets.ProtectTaskSecretsRaw,
		MediaError:    func(err error) error { return s.cloudAgentMediaError(run, state, "admission", false, false, err) },
	})
	if err == nil && !input.Stopped {
		task.InputJSON = string(input.Raw)
	}
	return input, err
}

// Shared checkpoint and wire conversion; rules and IO execute in their owners.
func cloudAgentNodeMetadata(node map[string]any) map[string]any {
	meta, _ := node["metadata"].(map[string]any)
	if meta == nil {
		meta = map[string]any{}
		node["metadata"] = meta
	}
	return meta
}
func creationMaps(value any) []map[string]any {
	switch values := value.(type) {
	case []map[string]any:
		return values
	case []any:
		out := []map[string]any{}
		for _, entry := range values {
			if object, ok := entry.(map[string]any); ok {
				out = append(out, object)
			}
		}
		return out
	}
	return []map[string]any{}
}
