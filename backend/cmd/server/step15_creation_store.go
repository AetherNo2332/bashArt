package main

import (
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	"reflect"
	"strings"
	"time"
	"yingce/backend/internal/canvas/commands"
	cp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
	taskmod "yingce/backend/internal/task"
	taskapp "yingce/backend/internal/task/application"
	canvasadapter "yingce/backend/internal/taskadapters/canvas"
)

type step15CreationStore struct {
	*repository.Repository
	svc *service.Service
}

var _ cp.RunStore = step15CreationStore{}

type step15CreationStoreError struct{ cause, semantic error }

func (e step15CreationStoreError) Error() string { return e.cause.Error() }
func (e step15CreationStoreError) Unwrap() error { return e.cause }
func (e step15CreationStoreError) Is(target error) bool {
	return target == e.semantic || errors.Is(e.cause, target)
}
func step15CreationError(err error) error {
	if err == nil {
		return nil
	}
	for _, pair := range [][2]error{{gorm.ErrRecordNotFound, cp.ErrRunNotFound}, {repository.ErrCreationConflict, cp.ErrCreationConflict}, {repository.ErrInsufficientCredits, cp.ErrInsufficientCredits}, {repository.ErrActiveTaskLimit, cp.ErrActiveTaskLimit}, {repository.ErrLogicalModelUnavailable, cp.ErrLogicalModelUnavailable}, {repository.ErrBillingChargeLimit, cp.ErrBillingChargeLimit}} {
		if errors.Is(err, pair[0]) {
			return step15CreationStoreError{err, pair[1]}
		}
	}
	return err
}

func (s step15CreationStore) CreationRun(user, id string) (*model.CreationRun, error) {
	v, e := s.Repository.CreationRun(user, id)
	return v, step15CreationError(e)
}
func (s step15CreationStore) CreationRunByClientKey(user, key string) (*model.CreationRun, error) {
	v, e := s.Repository.CreationRunByClientKey(user, key)
	return v, step15CreationError(e)
}
func (s step15CreationStore) CreateCreationRun(v *model.CreationRun) error {
	return step15CreationError(s.Repository.CreateCreationRun(v))
}
func (s step15CreationStore) MutateCreationRun(user, id string, fn func(*model.CreationRun, cp.RunTx) error) error {
	return step15CreationError(s.Repository.MutateCreationRun(user, id, func(run *model.CreationRun, tx *repository.Repository) error {
		return fn(run, step15CreationStore{tx, s.svc})
	}))
}
func (s step15CreationStore) CreationSubmission(user, run, id string) (*model.CreationSubmission, error) {
	v, e := s.Repository.CreationSubmission(user, run, id)
	return v, step15CreationError(e)
}
func (s step15CreationStore) CanvasProjectForUser(user, id string) (*model.CanvasProject, error) {
	v, e := s.Repository.CanvasProjectForUser(user, id)
	return v, step15CreationError(e)
}
func (s step15CreationStore) CanvasDocument(user, id string) (*model.CanvasProject, json.RawMessage, error) {
	v, e := s.CanvasProjectForUser(user, id)
	if e != nil {
		return nil, nil, e
	}
	raw, e := s.Repository.CanvasDocumentJSON(v)
	return v, raw, e
}
func (s step15CreationStore) ValidateCreationStorage(user string, creating bool, delta int64) error {
	usage, e := s.Repository.UserStorageUsage(user)
	if e != nil {
		return e
	}
	_, bytes, e := s.Repository.CreationStorageUsage(user)
	if e != nil {
		return e
	}
	policy, e := s.svc.Platform().RuntimePolicy()
	if e != nil {
		return e
	}
	return taskmod.ValidateStructuredQuota(usage, "canvas", creating, bytes+delta, policy.Resource)
}
func (s step15CreationStore) ValidateCanvasStorage(user string, creating bool, bytes int64) error {
	usage, e := s.Repository.UserStorageUsage(user)
	if e != nil {
		return e
	}
	policy, e := s.svc.Platform().RuntimePolicy()
	if e != nil {
		return e
	}
	return taskmod.ValidateStructuredQuota(usage, "canvas", creating, bytes, policy.Resource)
}
func (s step15CreationStore) CommitCreationTask(task *model.Task, order *model.BillingOrder, policy platform.RuntimePolicySetting) error {
	usage, e := s.Repository.UserStorageUsage(task.UserID)
	if e != nil {
		return e
	}
	bytes := int64(len(task.Prompt) + len(task.InputJSON) + len(task.Error))
	if e = taskmod.ValidateTaskQuota(usage, bytes, policy.Resource); e != nil {
		return e
	}
	if order != nil {
		return step15CreationError(s.Repository.CreateTaskWithCreditReservation(task, order, policy.Task.ActiveTaskLimit))
	}
	return step15CreationError(s.Repository.CreateTaskWithActiveLimit(task, policy.Task.ActiveTaskLimit))
}
func step15StrictCanvasCommands(repo *repository.Repository, svc *service.Service) (*commands.Service, error) {
	a, e := canvasadapter.NewAuthorizer(canvasadapter.AuthorizerOptions{Repository: repo})
	if e != nil {
		return nil, e
	}
	return commands.NewServiceStrict(repo, commands.ServiceOptions{Authorize: canvasadapter.CommandAuthorizer(a), Validation: svc.CanvasCommandValidation})
}
func (s step15CreationStore) CreateCreationCanvas(principal identity.Principal, id, title string, raw json.RawMessage) error {
	cs, e := step15StrictCanvasCommands(s.Repository, s.svc)
	if e != nil {
		return e
	}
	var doc commands.Document
	if e = json.Unmarshal(raw, &doc); e != nil {
		return e
	}
	_, e = cs.CommitDocumentInTx(s.Repository, commands.DocumentCommitRequest{Principal: principal, CanvasID: id, ClientID: "program:creation", Surface: repository.CanvasChangeSurfaceProgram, Actor: repository.CanvasChangeActorBrowser, LeaseHolder: repository.LeaseHolder{Kind: repository.LeaseHolderBrowser}, AllowCreate: true, Mutate: func(*repository.Repository, *model.CanvasProject, commands.Document, time.Time) (commands.DocumentCommitMutation, error) {
		return commands.DocumentCommitMutation{Document: doc, Title: &title}, nil
	}})
	return step15CreationError(e)
}
func step15CanvasComparable(doc commands.Document) commands.Document {
	out := commands.Document{}
	for k, v := range doc {
		switch k {
		case "updatedAt", "revision", "remoteContentHash":
		default:
			out[k] = v
		}
	}
	return out
}
func (s step15CreationStore) SaveCreationCanvas(project *model.CanvasProject, before, after json.RawMessage) error {
	var old, next commands.Document
	if e := json.Unmarshal(before, &old); e != nil {
		return e
	}
	if e := json.Unmarshal(after, &next); e != nil {
		return e
	}
	principal, e := s.svc.TaskPrincipal(project.UserID)
	if e != nil {
		return e
	}
	cs, e := step15StrictCanvasCommands(s.Repository, s.svc)
	if e != nil {
		return e
	}
	revision := project.Revision
	result, e := cs.CommitDocumentInTx(s.Repository, commands.DocumentCommitRequest{Principal: principal, CanvasID: project.ID, ClientID: "program:bridge", Surface: repository.CanvasChangeSurfaceAgent, Actor: repository.CanvasChangeActorAgent, ActorKind: commands.ActorKindAgent, LeaseHolder: repository.LeaseHolder{Kind: repository.LeaseHolderAgent}, ExpectedRevision: &revision, PreserveHistory: true, HistoryReason: "automatic", Mutate: func(_ *repository.Repository, current *model.CanvasProject, doc commands.Document, now time.Time) (commands.DocumentCommitMutation, error) {
		if !reflect.DeepEqual(step15CanvasComparable(doc), step15CanvasComparable(old)) {
			return commands.DocumentCommitMutation{}, repository.ErrCreationConflict
		}
		if reflect.DeepEqual(step15CanvasComparable(next), step15CanvasComparable(doc)) {
			return commands.DocumentCommitMutation{NoOp: true}, nil
		}
		delete(next, "revision")
		delete(next, "remoteContentHash")
		next["id"], next["updatedAt"] = current.ID, now.Format(time.RFC3339Nano)
		m := commands.DocumentCommitMutation{Document: next, PreserveTitle: true}
		if title, ok := next["title"].(string); ok {
			v := strings.TrimSpace(title)
			m.Title = &v
			m.PreserveTitle = false
		}
		if projectID, ok := next["projectId"].(string); ok {
			v := strings.TrimSpace(projectID)
			m.ProjectID = &v
		}
		return m, nil
	}})
	if errors.Is(e, repository.ErrCanvasRevisionConflict) {
		e = repository.ErrCreationConflict
	}
	if e != nil {
		return step15CreationError(e)
	}
	if !result.NoOp && result.Row != nil {
		project.Title, project.ProjectID = result.Row.Title, result.Row.ProjectID
		project.Revision, project.UpdatedAt = result.Row.Revision, result.Row.UpdatedAt
	}
	return nil
}

type step15CreationCanvas struct {
	svc      *service.Service
	validate func(string, json.RawMessage) error
}

func (h step15CreationCanvas) TaskPrincipal(user string) (identity.Principal, error) {
	return h.svc.TaskPrincipal(user)
}
func (h step15CreationCanvas) ValidateCanvasMediaAssets(user string, raw json.RawMessage) error {
	return h.validate(user, raw)
}
func newStep15CreationApplication(repo *repository.Repository, svc *service.Service, validate func(string, json.RawMessage) error) (*cp.Application, error) {
	if repo == nil || svc == nil || validate == nil {
		return nil, cp.ErrApplicationUnavailable
	}
	return cp.NewApplication(cp.ApplicationOptions{Store: step15CreationStore{repo, svc}, Prepare: step16CreationTasks{svc: svc, Runtime: func() *taskapp.Runtime { return svc.TaskApplication }}, Secrets: svc, Policy: svc.Platform(), Canvas: step15CreationCanvas{svc, validate}, Locker: svc.ResourceStorageLocker(), References: cp.NewReferenceService(step15PlatformResources{repo}), Wake: svc.WakeTaskDispatcher})
}
