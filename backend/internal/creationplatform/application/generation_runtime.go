package application

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	taskmod "yingce/backend/internal/task"
)

type GenerationRuntime struct {
	store      GenerationStore
	prepare    TaskPreparer
	commit     GenerationCommitter
	catalog    ModelCatalogPort
	references *ReferenceService
	secrets    SecretProtector
	core       *ContractService
	workbench  WorkbenchPort
}

func NewGenerationRuntime(o GenerationOptions) (*GenerationRuntime, error) {
	for _, value := range []any{o.Store, o.Prepare, o.Commit, o.Catalog, o.References, o.Secrets, o.Core, o.Workbench} {
		if missing(value) {
			return nil, ErrApplicationUnavailable
		}
	}
	return &GenerationRuntime{store: o.Store, prepare: o.Prepare, commit: o.Commit, catalog: o.Catalog, references: o.References, secrets: o.Secrets, core: o.Core, workbench: o.Workbench}, nil
}

func (p *GenerationRuntime) ready() error {
	if p == nil {
		return ErrApplicationUnavailable
	}
	for _, value := range []any{p.store, p.prepare, p.commit, p.catalog, p.references, p.secrets, p.core, p.workbench} {
		if missing(value) {
			return ErrApplicationUnavailable
		}
	}
	return nil
}

func configOptionValue(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case json.Number:
		return v.String()
	default:
		return fmt.Sprint(value)
	}
}

func submissionFingerprint(in ResolvedSubmission) (string, error) {
	if in.Fingerprint != "" {
		return in.Fingerprint, nil
	}
	var input map[string]any
	if err := json.Unmarshal(in.Request.Input, &input); err != nil {
		return "", err
	}
	input, err := taskmod.NormalizeInput(input)
	if err != nil {
		return "", err
	}
	r := in.Request
	return taskmod.Fingerprint(taskmod.FingerprintInput{ProjectID: r.ProjectID, Type: r.Type, Operation: r.Operation, Prompt: r.Prompt, Provider: r.Provider, Model: r.Model, LogicalModelID: r.LogicalModelID, RouteKind: r.RouteKind, Input: input})
}

func (p *GenerationRuntime) prepareSubmission(in ResolvedSubmission) (*model.Task, *model.BillingOrder, error) {
	var value PreparedTask
	var err error
	if in.Prepare != nil {
		value, err = in.Prepare()
	} else {
		value, err = p.prepare.PrepareCreationTask(in.UserID, in.Request, nil, "")
	}
	if err != nil {
		return nil, nil, PlatformError(err)
	}
	if value.Task == nil {
		return nil, nil, ErrApplicationUnavailable
	}
	return value.Task, value.Order, nil
}

func (p *GenerationRuntime) commitSubmission(in ResolvedSubmission, task *model.Task, order *model.BillingOrder, record *model.PlatformSubmission) error {
	if err := p.protectPreparedTask(task); err != nil {
		return err
	}
	if in.Commit != nil {
		return in.Commit(task, order, record, in.DramaJob)
	}
	return p.commit.CommitCreationPlatformTask(task, order, record, in.DramaJob)
}

func (p *GenerationRuntime) commitPlatformTask(task *model.Task, order *model.BillingOrder, record *model.PlatformSubmission) error {
	if err := p.protectPreparedTask(task); err != nil {
		return err
	}
	return p.commit.CommitCreationPlatformTask(task, order, record, nil)
}

func (p *GenerationRuntime) protectPreparedTask(task *model.Task) error {
	if task == nil {
		return ErrApplicationUnavailable
	}
	raw, err := p.secrets.ProtectTaskSecretsRaw(json.RawMessage(task.InputJSON))
	if err != nil {
		return err
	}
	task.InputJSON = string(raw)
	return nil
}

func (p *GenerationRuntime) ModelCatalogFor(caller Caller, capability Capability) (ModelCatalog, error) {
	if err := p.ready(); err != nil {
		return ModelCatalog{}, err
	}
	return p.catalog.CreationModelCatalog(caller.UserID, capability)
}

func (p *GenerationRuntime) PlatformTaskRequestRaw(user string, raw json.RawMessage) (TaskRequest, error) {
	if err := p.ready(); err != nil {
		return TaskRequest{}, err
	}
	var request GenerationRequest
	if err := json.Unmarshal(raw, &request); err != nil {
		return TaskRequest{}, err
	}
	value, err := p.platformTaskRequest(user, request)
	if err != nil {
		return TaskRequest{}, err
	}
	result := value.TaskRequest
	result.Input, err = json.Marshal(value.Input)
	return result, err
}

func (p *GenerationRuntime) HydrateTaskMediaReferencesRaw(user string, raw json.RawMessage) (json.RawMessage, error) {
	if err := p.ready(); err != nil {
		return nil, err
	}
	var input map[string]any
	if err := json.Unmarshal(raw, &input); err != nil {
		return nil, err
	}
	if err := p.references.HydrateTaskMediaReferences(user, input); err != nil {
		if value, ok := AsError(err); ok {
			return nil, kernel.BadAuthRequest(value.Message)
		}
		return nil, creationError(err)
	}
	return json.Marshal(input)
}

func (p *GenerationRuntime) LoadOwnedReadyResource(user, id, kind string) (*model.Resource, error) {
	if err := p.ready(); err != nil {
		return nil, err
	}
	return p.references.LoadOwnedReadyResource(user, id, kind)
}

func (p *GenerationRuntime) ApplyRetryCap(user string, task *model.Task, order *model.BillingOrder) error {
	if err := p.ready(); err != nil {
		return err
	}
	record, err := p.store.PlatformSubmissionForTask(user, task.ID)
	if errors.Is(err, ErrReferenceNotFound) || (err == nil && !record.MaxChargeSet) {
		return nil
	}
	if err != nil {
		return err
	}
	if order == nil {
		return nil
	}
	if !WithinCostLimit(order.AmountMicrocredits, &record.MaxChargeMicrocredits) {
		return NewError(CodeCostLimitExceeded, "当前价格超过提交时授权的费用上限，未重试、未冻结")
	}
	order.ChargeLimitSet, order.ChargeLimitMicrocredits = true, record.MaxChargeMicrocredits
	task.AuthorizedChargeMicrocredits = record.MaxChargeMicrocredits
	return nil
}

func NormalizeAdapterApplication(value string) (string, error) {
	return adapterApplication(strings.TrimSpace(value))
}
