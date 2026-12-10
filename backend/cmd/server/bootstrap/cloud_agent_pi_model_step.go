package bootstrap

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"strings"
	agentcontext "yingce/backend/internal/agent/context"
	"yingce/backend/internal/agent/pi"
	agentruntime "yingce/backend/internal/agent/runtime"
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

type piModelStepRequest struct {
	Canonical   canonicalAgentRequest      `json:"canonical"`
	HarnessHash string                     `json:"harnessHash,omitempty"`
	Harness     *cloudAgentHarnessSnapshot `json:"harness,omitempty"`
	Sections    []PiSystemPromptSection    `json:"sections,omitempty"`
}
type PiModelStepRequest = pi.ModelStepRequest
type PiSystemPromptSection = pi.SystemPromptSection
type PiModelStepView = pi.ModelStepView

func (s *Host) PiModelStep(userID, runID, owner string, request PiModelStepRequest) (*PiModelStepView, error) {
	decoded, err := decodePiModelStepRequest(request)
	if err != nil {
		return nil, err
	}
	return s.piModelStep(userID, runID, owner, decoded, false)
}
func (s *Host) PiModelPreflight(userID, runID, owner string, request PiModelStepRequest) (*PiModelStepView, error) {
	decoded, err := decodePiModelStepRequest(request)
	if err != nil {
		return nil, err
	}
	return s.piModelStep(userID, runID, owner, decoded, true)
}
func decodePiModelStepRequest(request PiModelStepRequest) (piModelStepRequest, error) {
	value := piModelStepRequest{HarnessHash: request.HarnessHash, Harness: request.Harness, Sections: request.Sections}
	if len(request.Canonical) == 0 {
		return value, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(request.Canonical))
	decoder.DisallowUnknownFields()
	err := decoder.Decode(&value.Canonical)
	return value, err
}
func encodePiModelStepRequest(request piModelStepRequest) (PiModelStepRequest, error) {
	raw, err := json.Marshal(request.Canonical)
	return PiModelStepRequest{Canonical: raw, HarnessHash: request.HarnessHash, Harness: request.Harness, Sections: request.Sections}, err
}

type piModelExecutionHost struct {
	service              *Host
	userID, runID, owner string
	request              piModelStepRequest
	run                  *model.CloudAgentExecution
	state                cloudAgentRuntime
	input                map[string]any
}

func (h *piModelExecutionHost) Open() (*PiModelStepView, bool, error) {
	run, view, err := h.service.piModelStepLeasedRun(h.userID, h.runID, h.owner)
	if run == nil || err != nil {
		return view, false, err
	}
	h.run = run
	h.state, err = h.service.piModelStepState(run)
	return nil, err == nil, err
}
func (h *piModelExecutionHost) Normalize() error {
	return normalizePiModelStepCanonical(&h.state, &h.request)
}
func (h *piModelExecutionHost) Fingerprint() (string, error) {
	return piModelStepFingerprint(h.request)
}
func (h *piModelExecutionHost) Resume(fingerprint string) (*PiModelStepView, bool, error) {
	return h.service.piModelStepResume(h.userID, h.runID, h.owner, &h.state, fingerprint)
}
func (h *piModelExecutionHost) Gate() error {
	return h.service.piModelStepGate(h.run, &h.state, h.request)
}
func (h *piModelExecutionHost) Disclose(fingerprint string) error {
	h.state.PiModelStepFingerprint = fingerprint
	return piModelStepCheckDisclosure(&h.state, h.request)
}
func (h *piModelExecutionHost) Input() (PiAgentModelLimits, error) {
	input, budget, err := h.service.piModelStepTaskInput(h.run, &h.state, &h.request)
	h.input = input
	return budget, err
}
func (h *piModelExecutionHost) Contract(preflight bool) error {
	return piModelStepVerifyContract(&h.state, h.request, preflight)
}
func (h *piModelExecutionHost) Project(budget PiAgentModelLimits) (*PiModelStepView, error) {
	if len(h.request.Sections) > 0 {
		h.state.SystemPromptSections = h.request.Sections
	}
	pressure := h.service.cloudAgentContextPressure(h.request.Canonical, h.state.Request.Prompt, h.state.Request)
	cloudAgentExpireTokenAnchorForSelection(h.run.ID, &h.state)
	projected, _ := cloudAgentProjectedInputTokens(pressure, &h.state)
	view := &PiModelStepView{Status: "ready", Decision: "model", ModelLimits: budget, ProjectedTokens: projected}
	if h.state.ContextCompaction != nil {
		view.Status, view.Decision = "waiting_compaction", "compact"
	}
	return view, nil
}
func (h *piModelExecutionHost) Enqueue() (*PiModelStepView, error) {
	return h.service.piModelStepEnqueue(h.userID, h.runID, h.owner, h.run, &h.state, h.input)
}
func (s *Host) piModelStep(userID, runID, owner string, request piModelStepRequest, preflight bool) (*PiModelStepView, error) {
	return pi.ExecuteModelStep(&piModelExecutionHost{service: s, userID: userID, runID: runID, owner: owner, request: request}, preflight)
}
func normalizePiModelStepCanonical(state *cloudAgentRuntime, request *piModelStepRequest) error {
	canonical, err := projectCloudAgentRunContext(state, request.Canonical)
	if err != nil {
		return kernel.Forbidden(err.Error())
	}
	request.Canonical = canonical
	return nil
}
func (s *Host) piModelStepLeasedRun(userID, runID, owner string) (*model.CloudAgentExecution, *PiModelStepView, error) {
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
func (s *Host) piModelStepState(run *model.CloudAgentExecution) (cloudAgentRuntime, error) {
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
func (s *Host) piModelStepResume(userID, runID, owner string, state *cloudAgentRuntime, fingerprint string) (*PiModelStepView, bool, error) {
	decision, err := pi.ResumeModelStep(pi.ModelResume{ActiveTaskID: state.ActiveTaskID, LastTaskID: state.LastStepTaskID, Fingerprint: state.PiModelStepFingerprint, Compacting: state.ContextCompaction != nil}, fingerprint)
	if err != nil {
		return nil, decision.Resumed, err
	}
	if !decision.Resumed {
		return nil, false, nil
	}
	if decision.Compacting {
		return &PiModelStepView{Status: "waiting_compaction", Decision: "compact", ModelLimits: s.cloudAgentContextBudgetForRequest(state.Request)}, true, nil
	}
	view, err := s.PiModelStepView(userID, runID, owner, decision.TaskID)
	return view, true, err
}
func (s *Host) piModelStepGate(run *model.CloudAgentExecution, state *cloudAgentRuntime, request piModelStepRequest) error {
	if err := s.authorizeRegisteredAgentRun(run, state); err != nil {
		return err
	}
	if run.Status != "running" && run.Status != "queued" {
		return kernel.Forbidden("Agent 当前状态不允许继续请求模型")
	}
	if cloudAgentStepBudgetExhausted(state) {
		message := fmt.Sprintf("达到 %d 次模型调用上限，本轮已停止", state.callLimits().StepLimit(state.Request.Budget.MaxSteps))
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

type piDisclosureHost struct{ state *cloudAgentRuntime }

func (h piDisclosureHost) Allows(name string) bool { return cloudAgentRunAllowsTool(h.state, name) }
func (h piDisclosureHost) SchemaDrift(a, b json.RawMessage) error {
	var left, right []map[string]any
	if err := json.Unmarshal(a, &left); err != nil {
		return err
	}
	if err := json.Unmarshal(b, &right); err != nil {
		return err
	}
	return cloudAgentToolSchemaDrift(left, right)
}
func piModelStepCheckDisclosure(state *cloudAgentRuntime, request piModelStepRequest) error {
	canonical, err := json.Marshal(state.Canonical.Tools)
	if err != nil {
		return err
	}
	requested, err := json.Marshal(request.Canonical.Tools)
	if err != nil {
		return err
	}
	return pi.ValidateToolDisclosure(piDisclosureHost{state}, pi.ToolDisclosure{Policy: state.Canonical.SystemPrompt, Canonical: canonical, NextNames: cloudAgentNextAdvertisedToolNames(state), Advertised: state.AdvertisedToolNames, Frozen: state.Capabilities != nil && state.Capabilities.DirectoryVersion == agentCapabilityDirectoryVersion, RoundComplete: state.CallIndex >= len(state.Calls)}, request.Canonical.SystemPrompt, requested)
}
func piModelStepMatchesFrozenTools(state *cloudAgentRuntime, requested []map[string]any) error {
	request := piModelStepRequest{}
	request.Canonical.Tools = requested
	request.Canonical.SystemPrompt = state.Canonical.SystemPrompt
	return piModelStepCheckDisclosure(state, request)
}
func piModelStepRequestedToolsDisclosed(state *cloudAgentRuntime, request piModelStepRequest) error {
	return piModelStepCheckDisclosure(state, request)
}
func (s *Host) piModelStepTaskInput(run *model.CloudAgentExecution, state *cloudAgentRuntime, request *piModelStepRequest) (map[string]any, cloudAgentContextBudget, error) {
	request.Canonical.PromptCacheKey = cloudAgentPromptCacheKeyForRequest(state.Request.CanvasID, cloudAgentPromptCacheIdentity(cloudAgentCacheRequest(state), state.Policy), state.Canonical.SystemPrompt, request.Canonical.Tools)
	request.Canonical.Messages = append(request.Canonical.Messages, state.callLimitFacts())
	state.DisclosureVersion = cloudAgentToolDisclosureVersion
	state.AdvertisedToolNames = cloudAgentToolNames(request.Canonical.Tools)
	references, refErr := s.piModelStepImageReferences(run, state, &request.Canonical)
	if refErr != nil {
		return nil, cloudAgentContextBudget{}, kernel.BadAuthRequest(cloudAgentSafeToolError(refErr))
	}
	request.Canonical.Messages = canvasruntime.AppendReferenceContext(state.CreativeAnchor, request.Canonical.Messages)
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
func piModelStepVerifyContract(state *cloudAgentRuntime, request piModelStepRequest, preflight bool) error {
	wire, err := encodePiModelStepRequest(request)
	if err != nil {
		return err
	}
	if err := verifyPiSystemPromptSections(wire); err != nil {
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
func (s *Host) piModelStepEnqueue(userID, runID, owner string, run *model.CloudAgentExecution, state *cloudAgentRuntime, input map[string]any) (*PiModelStepView, error) {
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
func (s *Host) PiModelStepView(userID, runID, owner, taskID string) (*PiModelStepView, error) {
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
		if message := agentruntime.OutputViolation("", max(len(output.Calls), len(output.Legacy)), cloudAgentMaxOutputBytes, state.callLimits()); message != "" {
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
	run              *model.CloudAgentExecution
	state            *cloudAgentRuntime
	req              CreateTaskRequest
	media            *cloudAgentMediaPlan
	prepared         *cloudAgentPreparedMedia
	approvalID       string
	generationID     string
	prepare          *creationTaskPreparation
	task             *model.Task
	input            sessiontask.Input
	contextPressure  *cloudAgentContextPressure
	requestCanonical canonicalAgentRequest
	policy           platform.RuntimePolicySetting
}

func (s *Host) enqueueCloudAgentTask(run *model.CloudAgentExecution, state *cloudAgentRuntime, req CreateTaskRequest, media *cloudAgentMediaPlan) error {
	if s == nil || run == nil || state == nil {
		return sessiontask.ErrUnavailable
	}
	enqueue := &cloudAgentTaskEnqueue{run: run, state: state, req: req, media: media}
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
				facts := cloudAgentTaskFacts{run: run, state: state, media: media, prepared: enqueue.prepared, approvalID: enqueue.approvalID,
					prepare: enqueue.prepare, task: enqueue.task, policy: enqueue.policy, operation: enqueue.req.Operation}
				return cloudAgentCommitTaskEnqueue(facts, current, cloudAgentTaskTransaction{
					validateMedia: func() error {
						_, _, doc, err := repo.CanvasDocumentMap(run.UserID, state.Request.CanvasID)
						if err != nil {
							return err
						}
						return validateCloudAgentPreparedAdmission(repo, run.UserID, enqueue.prepared, enqueue.task, enqueue.prepare.Order, doc, media.Args)
					},
					commitTask: func() error {
						return s.CommitTransactionTask(repo, enqueue.task, enqueue.prepare.Order, enqueue.policy, nil)
					},
					holding: func() error {
						placeholder, err := cloudAgentHoldingTaskFrom(repo, run.UserID, run.ID, state.PlaceholderTaskID)
						if err != nil {
							return err
						}
						return repo.SwapCloudAgentHoldingForFirstStep(enqueue.task, enqueue.prepare.Order, placeholder.BillingOrderID, enqueue.policy.Task.ActiveTaskLimit)
					},
					readBefore: func() (json.RawMessage, error) {
						if s.AgentCanvasDocumentPortForStore == nil {
							return nil, sessiontask.ErrUnavailable
						}
						documents, err := s.AgentCanvasDocumentPortForStore(repo)
						if err != nil {
							return nil, err
						}
						_, raw, err := canvasapp.ReadAgentDocument(context.Background(), documents, run.UserID, state.Request.CanvasID)
						return raw, err
					},
					register: func() error {
						return s.registerCloudAgentStoryboardTask(repo, run, state.Request.CanvasID, enqueue.media, enqueue.task)
					},
					emit: func(before json.RawMessage) error {
						return emitCloudAgentCanvasChange(repo, run.ID, state, canvasruntime.Mutation{UserID: run.UserID, CanvasID: state.Request.CanvasID, BeforeJSON: string(before), Operation: "generate_media_submit"})
					},
					transfer: func() error {
						return repo.TransferCloudAgentResourceLeases(run.UserID, enqueue.approvalID, "task:"+enqueue.task.ID, enqueue.task.ID, enqueue.prepared.Quote.ExpiresAt)
					},
					attach: func(ids []string) error {
						return repo.UpsertCloudAgentResourceLeases(run.UserID, run.ID, "task:"+enqueue.task.ID, ids, enqueue.prepared.Quote.ExpiresAt)
					},
					batch: func(taskID, nodeID, mode, title string) (*model.AgentGenerationBatch, error) {
						return sessiontask.EnsureGenerationBatch(repo, sessiontask.GenerationBatchSeed{UserID: run.UserID, CanvasID: state.Request.CanvasID, ConversationID: run.ConversationID, SourceRunID: run.ID}, taskID, nodeID, mode, title)
					},
					recordModel: enqueue.recordModelTask,
				})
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
func (s *Host) prepareCloudAgentTaskEnqueueMedia(enqueue *cloudAgentTaskEnqueue) (bool, error) {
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
func (s *Host) admitCloudAgentTaskEnqueue(enqueue *cloudAgentTaskEnqueue, remaining int64) (bool, error) {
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
func (s *Host) cloudAgentTaskCreateFailure(enqueue *cloudAgentTaskEnqueue, cause error) error {
	run, state := enqueue.run, enqueue.state
	return sessiontask.CreateFailure(sessiontask.FailureFacts{Media: enqueue.media != nil, FirstStep: cloudAgentAwaitingFirstStep(state)}, sessiontask.FailurePorts{
		Media:    func(err error) error { return s.cloudAgentMediaError(run, state, "admission", false, false, err) },
		Refund:   func(err error) error { return s.failCloudAgentFirstStepAdmission(run, state, err) },
		Conflict: func(err error) bool { return errors.Is(err, repository.ErrCreationConflict) },
		Log:      func(err error) { log.Printf("agent first-step admission refund: run=%s %v", run.ID, err) },
		Fail:     func(err error) error { return s.failCloudAgent(run, state, cloudAgentSafeToolError(err)) },
	}, cause)
}
func (s *Host) protectCloudAgentTaskInput(enqueue *cloudAgentTaskEnqueue) (sessiontask.Input, error) {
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

type cloudAgentTaskFacts struct {
	run        *model.CloudAgentExecution
	state      *cloudAgentRuntime
	media      *cloudAgentMediaPlan
	prepared   *cloudAgentPreparedMedia
	approvalID string
	prepare    *creationTaskPreparation
	task       *model.Task
	policy     platform.RuntimePolicySetting
	operation  string
}

type cloudAgentTaskTransaction struct {
	validateMedia func() error
	commitTask    func() error
	holding       func() error
	readBefore    func() (json.RawMessage, error)
	register      func() error
	emit          func(json.RawMessage) error
	transfer      func() error
	attach        func([]string) error
	batch         func(taskID, nodeID, mode, title string) (*model.AgentGenerationBatch, error)
	recordModel   func() error
}

func cloudAgentCommitTaskEnqueue(facts cloudAgentTaskFacts, current *model.CloudAgentExecution, tx cloudAgentTaskTransaction) error {
	if tx.commitTask == nil {
		return errors.New("task transaction commit is not configured")
	}
	return sessiontask.Commit(sessiontask.CommitPorts{
		ValidateMedia: tx.validateMedia,
		Insert:        func() error { return cloudAgentInsertTaskEnqueue(facts, tx) },
		RegisterMedia: func() error { return cloudAgentRegisterMediaTask(facts, tx) },
		AppendTask:    func() { facts.state.TaskIDs = append(facts.state.TaskIDs, facts.task.ID) },
		RecordMedia:   func() error { return cloudAgentRecordMediaSubmission(facts, tx) },
		RecordModel:   tx.recordModel,
		Save:          func() error { return cloudAgentSave(current, facts.state) },
	}, facts.media != nil)
}
func cloudAgentInsertTaskEnqueue(facts cloudAgentTaskFacts, tx cloudAgentTaskTransaction) error {
	return sessiontask.Insert(sessiontask.InsertPorts{
		Holding: tx.holding,
		Advance: func() { facts.state.Phase = "" },
		Ordinary: func() error {
			if tx.commitTask == nil {
				return errors.New("task transaction commit is not configured")
			}
			return tx.commitTask()
		},
	}, cloudAgentAwaitingFirstStep(facts.state), facts.operation, cloudAgentStepOperation)
}
func cloudAgentRegisterMediaTask(facts cloudAgentTaskFacts, tx cloudAgentTaskTransaction) error {
	if tx.readBefore == nil || tx.register == nil || tx.emit == nil || tx.transfer == nil || tx.attach == nil {
		return sessiontask.ErrUnavailable
	}
	ids := []string{}
	if facts.prepared != nil {
		for id := range facts.prepared.ResourceSignatures {
			ids = append(ids, id)
		}
	}
	return canvasruntime.RegisterSessionTask(canvasruntime.Registration{Prepared: facts.prepared != nil, ApprovalID: facts.approvalID, ResourceIDs: ids}, canvasruntime.RegistrationPorts{
		ReadBefore: tx.readBefore,
		Register:   tx.register,
		Emit:       tx.emit,
		Transfer:   tx.transfer,
		Attach:     tx.attach,
		ClearPrepared: func() {
			facts.state.AutoPreparedMedia = nil
			facts.state.AutoPreparedCallHash = ""
		},
	})
}
func cloudAgentRecordMediaSubmission(facts cloudAgentTaskFacts, tx cloudAgentTaskTransaction) error {
	run, state, media, task := facts.run, facts.state, facts.media, facts.task
	if tx.batch == nil {
		return sessiontask.ErrUnavailable
	}
	valid := state.CallIndex >= 0 && state.CallIndex < len(state.Calls)
	var call cloudAgentCall
	if valid {
		call = state.Calls[state.CallIndex]
	}
	toPending := func(p sessiontask.Pending) cloudAgentPendingGeneration {
		return cloudAgentPendingGeneration{TaskID: p.TaskID, BatchID: p.BatchID, NodeID: p.NodeID, CallID: p.CallID, Mode: p.Mode, Title: p.Title, SubmittedAt: p.SubmittedAt}
	}
	return sessiontask.RecordMedia(sessiontask.MediaState{LastTaskID: &state.MediaTaskID, Generations: &state.Generations, VideoSeconds: &state.VideoSeconds}, sessiontask.MediaRecord{
		TaskID: task.ID, NodeID: media.Args.NodeID, Mode: media.Args.Mode, Title: media.Args.Title, CanvasID: state.Request.CanvasID,
		ReferenceNodeIDs: media.Args.ReferenceNodeIDs, Duration: media.Args.Duration, ToolName: call.Function.Name, CallID: call.ID, HasCall: valid}, sessiontask.MediaPorts{
		Event: func(f sessiontask.MediaRecord) {
			state.event(run.ID, "generation_task_created", map[string]any{"toolName": f.ToolName, "taskId": f.TaskID, "nodeId": f.NodeID, "title": f.Title, "mode": f.Mode, "canvasId": f.CanvasID, "referenceNodeIds": f.ReferenceNodeIDs, "text": "媒体节点与引用连线已创建，生成任务已提交"})
		},
		Batch: func() (string, int, error) {
			batch, err := tx.batch(task.ID, media.Args.NodeID, media.Args.Mode, media.Args.Title)
			if err != nil {
				return "", 0, err
			}
			return batch.ID, batch.ExpectedTasks, nil
		},
		Append: func(p sessiontask.Pending) int {
			state.PendingGenerations = append(state.PendingGenerations, toPending(p))
			return len(state.PendingGenerations)
		},
		Receipt: func(p sessiontask.Pending, count, expected int) error {
			raw, err := mediaflow.SubmittedReceiptFrom(toPending(p), count, expected)
			if err != nil {
				return err
			}
			var result map[string]any
			if err := json.Unmarshal(raw, &result); err != nil {
				return err
			}
			cloudAgentToolResult(run.ID, state, call, result, nil)
			return nil
		},
	})
}

func (enqueue *cloudAgentTaskEnqueue) recordModelTask() error {
	state := enqueue.state
	view := sessiontask.ModelState{ActiveTaskID: &state.ActiveTaskID, ActiveTextDraft: &state.ActiveTextDraft, LastStepTaskID: &state.LastStepTaskID, LastStepOperation: &state.LastStepOperation, Step: &state.Step}
	var nativeCall cloudAgentPiNativeCall
	nativeKey := ""
	if state.ContextCompaction != nil {
		view.CompactionStatus = &state.ContextCompaction.Status
		if state.ContextCompaction.PiOperationID != "" && state.ContextCompaction.PiNative != nil {
			nativeKey = state.ContextCompaction.PiNative.ActiveCall
			if nativeKey != "" {
				nativeCall = state.ContextCompaction.PiNative.Calls[nativeKey]
				view.NativeCallTaskID = &nativeCall.TaskID
			}
		}
	}
	err := sessiontask.RecordModel(view, sessiontask.ModelRecord{TaskID: enqueue.task.ID, Operation: enqueue.req.Operation, Pressure: enqueue.contextPressure != nil}, enqueue.recordContextPressure)
	if err == nil && view.NativeCallTaskID != nil && enqueue.req.Operation == cloudAgentContextCompactionOperation {
		state.ContextCompaction.PiNative.Calls[nativeKey] = nativeCall
	}
	return err
}

func (enqueue *cloudAgentTaskEnqueue) recordContextPressure() {
	run, state, task, requestCanonical, contextPressure := enqueue.run, enqueue.state, enqueue.task, enqueue.requestCanonical, enqueue.contextPressure
	if len(state.AdvertisedToolNames) == 0 {
		state.AdvertisedToolNames = cloudAgentToolNames(requestCanonical.Tools)
	}
	model, channelID := enqueue.input.Model, enqueue.input.ChannelID
	signature := cloudAgentRequestSignature(state, requestCanonical, channelID, model)
	cloudAgentExpireTokenAnchorForRequest(run.ID, state, contextPressure.ContextWindowTokens, signature, model, channelID)
	cloudAgentRecordHarnessSegments(&state.Policy, cloudAgentFrozenHarness(state.Snapshot), requestCanonical.SystemPrompt)
	record, err := agentcontext.RecordPressure(agentcontext.PressureRecordFacts{
		RunID: run.ID, RequestID: task.ID, Model: model, ChannelID: channelID,
		Signature: signature, WindowKnown: state.ContextWindowKnown,
		Pressure: *contextPressure, Metrics: *cloudAgentMetricInput(state, requestCanonical),
	})
	if err != nil {
		panic(err)
	}
	state.LastStepBreakdown = contextMetricBreakdown(record.Breakdown)
	state.ContextWindowKnown = record.WindowKnown
	for _, event := range record.Events {
		payload := contextMetricResult(event.Payload, nil)
		if event.Type == "context_pressure" {
			payload["budgetPlan"] = record.Pressure.BudgetPlan
			payload["breakdown"] = state.LastStepBreakdown
			cloudAgentProjectProviderMetricTypes(payload, state.TokenAnchor)
		}
		state.event(run.ID, event.Type, payload)
	}
	state.LastStepEstimate, state.LastStepPressure = record.Estimate, &record.Pressure
	state.LastStepSourceBytes, state.LastStepSignature = record.SourceBytes, record.Signature
	state.LastStepModel, state.LastStepChannelID = record.Model, record.ChannelID
	state.LastStepWindowTokens = record.WindowTokens
	if !state.VisionRequestTail {
		state.cloudAgentRecordImageDeliverySHA(requestCanonical)
	}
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
