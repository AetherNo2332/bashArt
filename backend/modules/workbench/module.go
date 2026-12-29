package workbench

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"bashart/backend/modules/workbench/api"
	"bashart/backend/modules/workbench/batch"
	"bashart/backend/modules/workbench/catalog"
	"bashart/backend/modules/workbench/governance"
	"bashart/backend/modules/workbench/views"
)

// Module is the workbench aggregate. Its only state is the frozen set of
// immutable facades and narrow ports.
type Module struct {
	store       api.Store
	tasks       api.Tasks
	agentModels api.AgentModelDirectory
	catalog     *catalog.T
	batch       *batch.T
	governance  *governance.T
	views       *views.T
	now         func() time.Time
	newID       func() (string, error)
}

// New is the only constructor of modules/workbench.
func New(deps api.Deps) (*Module, error) {
	if deps.Store == nil || deps.Tasks == nil || deps.Access == nil || deps.Resources == nil ||
		deps.Features == nil || deps.Audit == nil {
		return nil, fmt.Errorf("%w: workbench Store, Tasks, Access, Resources, Features and Audit are required", api.ErrInvalid)
	}
	if deps.Now == nil || deps.NewID == nil {
		return nil, fmt.Errorf("%w: workbench Now and NewID are required", api.ErrInvalid)
	}
	catalogSvc, err := catalog.New(catalog.Deps{Store: deps.Store, Now: deps.Now, NewID: deps.NewID})
	if err != nil {
		return nil, err
	}
	batchSvc, err := batch.New(batch.Deps{})
	if err != nil {
		return nil, err
	}
	governanceSvc, err := governance.New(governance.Deps{
		Access: deps.Access, Resources: deps.Resources, Features: deps.Features, Audit: deps.Audit,
	})
	if err != nil {
		return nil, err
	}
	viewsSvc, err := views.New(views.Deps{Store: deps.Store, Tasks: deps.Tasks})
	if err != nil {
		return nil, err
	}
	return &Module{store: deps.Store, tasks: deps.Tasks, agentModels: deps.AgentModels, catalog: catalogSvc, batch: batchSvc,
		governance: governanceSvc, views: viewsSvc, now: deps.Now, newID: deps.NewID}, nil
}

// Submit validates the workbench request, resolves its tool/preset contract,
// submits one task through the assembly adapter and persists the batch slot.
func (m *Module) Submit(ctx context.Context, principal api.Principal, request api.TaskRequest) (api.Result, error) {
	return m.submit(ctx, principal, request, "workbench")
}

// AgentModels returns the enabled, profile-backed image or video model menu.
func (m *Module) AgentModels(ctx context.Context, kind string) ([]api.AgentModel, error) {
	kind = strings.ToLower(strings.TrimSpace(kind))
	if kind != "image" && kind != "video" {
		return nil, fmt.Errorf("%w: kind must be image or video", api.ErrInvalid)
	}
	if m.agentModels == nil {
		return nil, fmt.Errorf("%w: agent model directory is unavailable", api.ErrUnavailable)
	}
	models, err := m.agentModels.Models(ctx, kind)
	if err != nil {
		return nil, err
	}
	return models, nil
}

// AgentQuote prices the exact text-only single-output request Home Agent submits.
func (m *Module) AgentQuote(ctx context.Context, principal api.Principal, request api.TaskRequest) (api.AgentQuote, error) {
	if err := validateAgentRequest(request); err != nil {
		return api.AgentQuote{}, err
	}
	quoter, ok := m.tasks.(api.AgentTaskQuoter)
	if !ok {
		return api.AgentQuote{}, fmt.Errorf("%w: task quote is unavailable", api.ErrUnavailable)
	}
	return quoter.Quote(ctx, principal, request)
}

// AgentSubmit pins task source to Home Agent, independent of caller input.
func (m *Module) AgentSubmit(ctx context.Context, principal api.Principal, request api.TaskRequest) (api.Result, error) {
	if err := validateAgentRequest(request); err != nil {
		return api.Result{}, err
	}
	return m.submit(ctx, principal, request, "home")
}

// AgentStatus requires both task owner scope and the trusted Home source fact.
func (m *Module) AgentStatus(ctx context.Context, principal api.Principal, taskID string) (api.TaskView, error) {
	if strings.TrimSpace(principal.UserID) == "" || principal.OwnerKind != "user" {
		return api.TaskView{}, fmt.Errorf("%w: a user principal is required", api.ErrInvalid)
	}
	if strings.TrimSpace(taskID) == "" {
		return api.TaskView{}, fmt.Errorf("%w: invalid task or source", api.ErrInvalid)
	}
	view, err := m.tasks.Snapshot(ctx, principal, strings.TrimSpace(taskID))
	if err != nil {
		return api.TaskView{}, err
	}
	if view.UserID != principal.UserID || view.Application != "home" {
		return api.TaskView{}, fmt.Errorf("%w: task is outside Home Agent scope", api.ErrNotFound)
	}
	return view, nil
}

func validateAgentRequest(request api.TaskRequest) error {
	request.Kind = strings.ToLower(strings.TrimSpace(request.Kind))
	if request.Kind != "image" && request.Kind != "video" {
		return fmt.Errorf("%w: kind must be image or video", api.ErrInvalid)
	}
	if strings.TrimSpace(request.Model) == "" || strings.TrimSpace(request.Prompt) == "" {
		return fmt.Errorf("%w: model and prompt are required", api.ErrInvalid)
	}
	if len(request.References) != 0 || request.Batch != nil || strings.TrimSpace(request.ToolID) != "" || strings.TrimSpace(request.PresetID) != "" {
		return fmt.Errorf("%w: Home Agent supports one text-only output", api.ErrInvalid)
	}
	if err := validateTaskRequest(request); err != nil {
		return err
	}
	return nil
}

func (m *Module) submit(ctx context.Context, principal api.Principal, request api.TaskRequest, application string) (api.Result, error) {
	if strings.TrimSpace(principal.UserID) == "" || principal.OwnerKind != "user" {
		return api.Result{}, fmt.Errorf("%w: a user principal is required", api.ErrInvalid)
	}
	if err := validateTaskRequest(request); err != nil {
		return api.Result{}, err
	}
	if err := m.batch.Validate(request.Batch); err != nil {
		return api.Result{}, err
	}
	if err := m.governance.RequireSubmit(ctx, request.Kind); err != nil {
		return api.Result{}, err
	}
	hash, err := requestHash(request)
	if err != nil {
		return api.Result{}, err
	}
	if application != "workbench" {
		sum := sha256.Sum256([]byte(application + ":" + hash))
		hash = hex.EncodeToString(sum[:])
	}
	if request.Batch != nil {
		if existing, found, err := m.store.SubmissionByBatch(ctx, principal.UserID, request.Batch.ID, request.Batch.Index); err != nil {
			return api.Result{}, err
		} else if found {
			replay, err := m.batch.Decide(existing.RequestHash, hash)
			if err != nil {
				return api.Result{}, err
			}
			if replay {
				return api.Result{TaskID: existing.TaskID, SubmissionID: existing.ID, Replayed: true}, nil
			}
		}
	}
	resolved, err := m.catalog.Resolve(ctx, catalog.ResolveInput{
		ToolID: request.ToolID, PresetID: request.PresetID, EnabledOnly: true, References: request.References,
	})
	if err != nil {
		return api.Result{}, err
	}
	refs := resolved.References
	if resolved.Tool.ID == "" {
		refs = request.References
		if err := validateGenericReferences(refs); err != nil {
			return api.Result{}, err
		}
	}
	if len(refs) > 0 {
		if err := m.governance.CheckReferences(ctx, principal.UserID, refs); err != nil {
			return api.Result{}, err
		}
	}
	parameters, err := mergedParameters(resolved, request.Parameters)
	if err != nil {
		return api.Result{}, err
	}
	resolution := strings.TrimSpace(request.Resolution)
	if raw, ok := parameters["resolution"].(string); ok {
		if resolution == "" {
			resolution = strings.TrimSpace(raw)
		}
		delete(parameters, "resolution")
	}
	if seconds, ok := parameters["seconds"]; ok {
		if _, exists := parameters["videoSeconds"]; !exists {
			parameters["videoSeconds"] = seconds
		}
		delete(parameters, "seconds")
	}
	if len(resolved.Options) > 0 || resolved.Tool.ID != "" {
		for key := range parameters {
			if !optionAllowed(resolved.Options, key) {
				return api.Result{}, fmt.Errorf("%w: parameter %q is not declared by the tool", api.ErrInvalid, key)
			}
		}
	}
	prompt := strings.TrimSpace(request.Prompt)
	if resolved.Preset.ID != "" {
		template := resolved.Preset.PromptTemplate
		if strings.Contains(template, "{{prompt}}") {
			prompt = strings.ReplaceAll(template, "{{prompt}}", prompt)
		} else if prompt == "" {
			prompt = template
		}
	}
	operation := strings.TrimSpace(request.Operation)
	if operation == "" {
		operation = resolved.Operation
	}
	idempotencyKey := strings.TrimSpace(request.IdempotencyKey)
	if request.Batch != nil {
		// The batch slot is the idempotency key, intentionally independent of
		// content so a differing fingerprint reaches the conflict check.
		idempotencyKey = "workbench:" + request.Batch.ID + ":" + strconv.Itoa(request.Batch.Index)
	} else if idempotencyKey == "" {
		idempotencyKey = "workbench:auto:" + hash
	}
	metadata := map[string]string{
		"tool_id": resolved.Tool.ID, "preset_id": resolved.Preset.ID,
		"tool_name": resolved.Tool.Name, "preset_name": resolved.Preset.Name,
	}
	if request.Batch != nil {
		metadata["batch_id"] = request.Batch.ID
		metadata["batch_index"] = strconv.Itoa(request.Batch.Index)
		metadata["batch_count"] = strconv.Itoa(request.Batch.Count)
	}
	handle, err := m.tasks.Submit(ctx, principal, api.TaskSubmission{
		Kind: request.Kind, ToolID: resolved.Tool.ID, PresetID: resolved.Preset.ID,
		Prompt: prompt, Model: strings.TrimSpace(request.Model), Operation: operation,
		Resolution: resolution, Width: request.Width, Height: request.Height,
		Parameters: parameters, References: refs, IdempotencyKey: idempotencyKey,
		ClientID: request.ClientID, OperationID: request.OperationID,
		MaxChargeMicrocredits: request.MaxChargeMicrocredits, Metadata: metadata, Application: application,
	})
	if err != nil {
		if request.Batch != nil && errors.Is(err, api.ErrFingerprintMismatch) {
			return api.Result{}, api.ErrBatchConflict
		}
		return api.Result{}, err
	}
	now := m.now().UTC()
	submission := api.Submission{UserID: principal.UserID, TaskID: handle.TaskID,
		ToolID: resolved.Tool.ID, PresetID: resolved.Preset.ID, RequestHash: hash, CreatedAt: now}
	submission.ID, err = m.newID()
	if err != nil {
		return api.Result{}, err
	}
	if request.Batch != nil {
		submission.BatchID = request.Batch.ID
		submission.BatchIndex = request.Batch.Index
		submission.BatchCount = request.Batch.Count
	} else {
		submission.BatchCount = 1
	}
	saved, created, err := m.store.SaveSubmission(ctx, submission)
	if err != nil {
		return api.Result{}, err
	}
	if created {
		return api.Result{TaskID: handle.TaskID, SubmissionID: saved.ID, Replayed: false}, nil
	}
	if request.Batch != nil {
		replay, err := m.batch.Decide(saved.RequestHash, hash)
		if err != nil {
			return api.Result{}, err
		}
		if replay {
			return api.Result{TaskID: saved.TaskID, SubmissionID: saved.ID, Replayed: true}, nil
		}
	}
	// A concurrent same-task replay (non-batch or identical batch) returns the
	// winner. A different task with the same row is an integrity conflict.
	if saved.TaskID == handle.TaskID {
		return api.Result{TaskID: saved.TaskID, SubmissionID: saved.ID, Replayed: true}, nil
	}
	return api.Result{}, api.ErrConflict
}

// ListTools returns the tool catalog in recommendation order.
func (m *Module) ListTools(ctx context.Context, includeDisabled bool) ([]api.Tool, error) {
	return m.catalog.List(ctx, includeDisabled)
}

// ListAdminTools returns every tool, including disabled entries, after the
// injected administrator gate allows the caller. The public read axis keeps
// using ListTools(false); both share the same catalog/store listing.
func (m *Module) ListAdminTools(ctx context.Context, principal api.Principal) ([]api.Tool, error) {
	if err := m.governance.RequireAdmin(ctx, principal); err != nil {
		return nil, err
	}
	return m.ListTools(ctx, true)
}

// ListPresets returns presets for a tool (or all when toolID is empty).
func (m *Module) ListPresets(ctx context.Context, toolID string, includeDisabled bool) ([]api.Preset, error) {
	return m.store.ListPresets(ctx, strings.TrimSpace(toolID), includeDisabled)
}

// SaveTool creates or versions one tool after the injected admin gate allows it.
func (m *Module) SaveTool(ctx context.Context, principal api.Principal, tool api.Tool) (api.Tool, error) {
	if err := m.governance.RequireAdmin(ctx, principal); err != nil {
		return api.Tool{}, err
	}
	command := &catalog.Command{Kind: "save_tool", Tool: tool, Actor: principal.UserID}
	if err := m.catalog.Apply(ctx, command); err != nil {
		return api.Tool{}, err
	}
	if err := m.governance.Record(ctx, principal.UserID, "workbench.tool.save", "workbench_tool",
		command.Tool.ID, "saved workbench tool", map[string]string{"version": strconv.FormatInt(command.Tool.Version, 10)}); err != nil {
		return api.Tool{}, err
	}
	return command.Tool, nil
}

// DeleteTool removes one tool (and its presets) after the admin gate allows it.
func (m *Module) DeleteTool(ctx context.Context, principal api.Principal, id string) error {
	if err := m.governance.RequireAdmin(ctx, principal); err != nil {
		return err
	}
	if err := m.catalog.Apply(ctx, &catalog.Command{Kind: "delete_tool", ID: id, Actor: principal.UserID}); err != nil {
		return err
	}
	return m.governance.Record(ctx, principal.UserID, "workbench.tool.delete", "workbench_tool", id,
		"deleted workbench tool", nil)
}

// SavePreset creates or versions one preset after the admin gate allows it.
func (m *Module) SavePreset(ctx context.Context, principal api.Principal, preset api.Preset) (api.Preset, error) {
	if err := m.governance.RequireAdmin(ctx, principal); err != nil {
		return api.Preset{}, err
	}
	command := &catalog.Command{Kind: "save_preset", Preset: preset, Actor: principal.UserID}
	if err := m.catalog.Apply(ctx, command); err != nil {
		return api.Preset{}, err
	}
	if err := m.governance.Record(ctx, principal.UserID, "workbench.preset.save", "workbench_preset",
		command.Preset.ID, "saved workbench preset", map[string]string{"tool_id": command.Preset.ToolID}); err != nil {
		return api.Preset{}, err
	}
	return command.Preset, nil
}

// DeletePreset removes one preset after the admin gate allows it.
func (m *Module) DeletePreset(ctx context.Context, principal api.Principal, id string) error {
	if err := m.governance.RequireAdmin(ctx, principal); err != nil {
		return err
	}
	if err := m.catalog.Apply(ctx, &catalog.Command{Kind: "delete_preset", ID: id, Actor: principal.UserID}); err != nil {
		return err
	}
	return m.governance.Record(ctx, principal.UserID, "workbench.preset.delete", "workbench_preset", id,
		"deleted workbench preset", nil)
}

// ListTasks joins the user's submission history with task snapshots.
func (m *Module) ListTasks(ctx context.Context, principal api.Principal, limit, offset int) ([]api.TaskItem, int, error) {
	return m.views.List(ctx, principal, limit, offset)
}

func validateTaskRequest(request api.TaskRequest) error {
	kind := strings.ToLower(strings.TrimSpace(request.Kind))
	if kind != "image" && kind != "video" {
		return fmt.Errorf("%w: kind must be image or video", api.ErrInvalid)
	}
	if strings.TrimSpace(request.Model) == "" {
		return fmt.Errorf("%w: model is required", api.ErrInvalid)
	}
	if strings.TrimSpace(request.Prompt) == "" {
		return fmt.Errorf("%w: prompt is required", api.ErrInvalid)
	}
	if len(request.References) > 20 {
		return fmt.Errorf("%w: too many references", api.ErrInvalid)
	}
	if request.Width < 0 || request.Height < 0 || (request.Width == 0) != (request.Height == 0) {
		return fmt.Errorf("%w: width and height must be supplied together", api.ErrInvalid)
	}
	return validateGenericReferences(request.References)
}

func validateGenericReferences(refs []api.Reference) error {
	for _, ref := range refs {
		kind := strings.ToLower(strings.TrimSpace(ref.Kind))
		if strings.TrimSpace(ref.ResourceID) == "" || (kind != "image" && kind != "video" && kind != "audio") {
			return fmt.Errorf("%w: reference id and kind are required", api.ErrInvalid)
		}
	}
	return nil
}

func mergedParameters(resolved catalog.ResolveOutput, requested map[string]any) (map[string]any, error) {
	out := map[string]any{}
	if strings.TrimSpace(resolved.Preset.DefaultParamsJSON) != "" {
		if err := json.Unmarshal([]byte(resolved.Preset.DefaultParamsJSON), &out); err != nil {
			return nil, fmt.Errorf("%w: preset default params are not a JSON object", api.ErrInvalid)
		}
	}
	for key, value := range requested {
		out[key] = value
	}
	return out, nil
}

func optionAllowed(allowed []string, key string) bool {
	for _, candidate := range allowed {
		if candidate == key {
			return true
		}
	}
	return false
}

func requestHash(request api.TaskRequest) (string, error) {
	copy := request
	copy.IdempotencyKey, copy.ClientID, copy.OperationID = "", "", ""
	encoded, err := json.Marshal(copy)
	if err != nil {
		return "", fmt.Errorf("%w: request cannot be encoded", api.ErrInvalid)
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

var _ api.Service = (*Module)(nil)
