package bootstrap

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"time"
	"yingce/backend/internal/canvas/commands"
	cp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"

	"gorm.io/gorm"
	taskmod "yingce/backend/internal/task"
)

type legacyFixtureStep15CreationStore struct {
	*repository.Repository
	svc *Host
}

var _ cp.RunStore = legacyFixtureStep15CreationStore{}

type legacyFixtureStep15CreationStoreError struct{ cause, semantic error }

func (e legacyFixtureStep15CreationStoreError) Error() string { return e.cause.Error() }
func (e legacyFixtureStep15CreationStoreError) Unwrap() error { return e.cause }
func (e legacyFixtureStep15CreationStoreError) Is(target error) bool {
	return target == e.semantic || errors.Is(e.cause, target)
}
func legacyFixtureStep15CreationError(err error) error {
	if err == nil {
		return nil
	}
	for _, pair := range [][2]error{{gorm.ErrRecordNotFound, cp.ErrRunNotFound}, {repository.ErrCreationConflict, cp.ErrCreationConflict}, {repository.ErrInsufficientCredits, cp.ErrInsufficientCredits}, {repository.ErrActiveTaskLimit, cp.ErrActiveTaskLimit}, {repository.ErrLogicalModelUnavailable, cp.ErrLogicalModelUnavailable}, {repository.ErrBillingChargeLimit, cp.ErrBillingChargeLimit}} {
		if errors.Is(err, pair[0]) {
			return legacyFixtureStep15CreationStoreError{err, pair[1]}
		}
	}
	return err
}

func (s legacyFixtureStep15CreationStore) CreationRun(user, id string) (*model.CreationRun, error) {
	v, e := s.Repository.CreationRun(user, id)
	return v, legacyFixtureStep15CreationError(e)
}
func (s legacyFixtureStep15CreationStore) CreationRunByClientKey(user, key string) (*model.CreationRun, error) {
	v, e := s.Repository.CreationRunByClientKey(user, key)
	return v, legacyFixtureStep15CreationError(e)
}
func (s legacyFixtureStep15CreationStore) CreateCreationRun(v *model.CreationRun) error {
	return legacyFixtureStep15CreationError(s.Repository.CreateCreationRun(v))
}
func (s legacyFixtureStep15CreationStore) MutateCreationRun(user, id string, fn func(*model.CreationRun, cp.RunTx) error) error {
	return legacyFixtureStep15CreationError(s.Repository.MutateCreationRun(user, id, func(run *model.CreationRun, tx *repository.Repository) error {
		return fn(run, legacyFixtureStep15CreationStore{tx, s.svc})
	}))
}
func (s legacyFixtureStep15CreationStore) CreationSubmission(user, run, id string) (*model.CreationSubmission, error) {
	v, e := s.Repository.CreationSubmission(user, run, id)
	return v, legacyFixtureStep15CreationError(e)
}
func (s legacyFixtureStep15CreationStore) CanvasProjectForUser(user, id string) (*model.CanvasProject, error) {
	v, e := s.Repository.CanvasProjectForUser(user, id)
	return v, legacyFixtureStep15CreationError(e)
}
func (s legacyFixtureStep15CreationStore) CanvasDocument(user, id string) (*model.CanvasProject, json.RawMessage, error) {
	v, e := s.CanvasProjectForUser(user, id)
	if e != nil {
		return nil, nil, e
	}
	raw, e := s.Repository.CanvasDocumentJSON(v)
	return v, raw, e
}
func (s legacyFixtureStep15CreationStore) ValidateCreationStorage(user string, creating bool, delta int64) error {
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
func (s legacyFixtureStep15CreationStore) ValidateCanvasStorage(user string, creating bool, bytes int64) error {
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
func (s legacyFixtureStep15CreationStore) CommitCreationTask(task *model.Task, order *model.BillingOrder, policy platform.RuntimePolicySetting) error {
	usage, e := s.Repository.UserStorageUsage(task.UserID)
	if e != nil {
		return e
	}
	bytes := int64(len(task.Prompt) + len(task.InputJSON) + len(task.Error))
	if e = taskmod.ValidateTaskQuota(usage, bytes, policy.Resource); e != nil {
		return e
	}
	if order != nil {
		return legacyFixtureStep15CreationError(s.Repository.CreateTaskWithCreditReservation(task, order, policy.Task.ActiveTaskLimit))
	}
	return legacyFixtureStep15CreationError(s.Repository.CreateTaskWithActiveLimit(task, policy.Task.ActiveTaskLimit))
}
func legacyFixtureStep15StrictCanvasCommands(repo *repository.Repository, svc *Host) (*commands.Service, error) {
	host, err := legacyFixtureNewStep17CanvasHostForService(repo, svc)
	if err != nil {
		return nil, err
	}
	return host.strictCommands(repo)
}
func (s legacyFixtureStep15CreationStore) CreateCreationCanvas(principal identity.Principal, id, title string, raw json.RawMessage) error {
	cs, e := legacyFixtureStep15StrictCanvasCommands(s.Repository, s.svc)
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
	return legacyFixtureStep15CreationError(e)
}
func legacyFixtureStep15CanvasComparable(doc commands.Document) commands.Document {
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
func (s legacyFixtureStep15CreationStore) SaveCreationCanvas(project *model.CanvasProject, before, after json.RawMessage) error {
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
	cs, e := legacyFixtureStep15StrictCanvasCommands(s.Repository, s.svc)
	if e != nil {
		return e
	}
	revision := project.Revision
	result, e := cs.CommitDocumentInTx(s.Repository, commands.DocumentCommitRequest{Principal: principal, CanvasID: project.ID, ClientID: "program:bridge", Surface: repository.CanvasChangeSurfaceAgent, Actor: repository.CanvasChangeActorAgent, ActorKind: commands.ActorKindAgent, LeaseHolder: repository.LeaseHolder{Kind: repository.LeaseHolderAgent}, ExpectedRevision: &revision, PreserveHistory: true, HistoryReason: "automatic", Mutate: func(_ *repository.Repository, current *model.CanvasProject, doc commands.Document, now time.Time) (commands.DocumentCommitMutation, error) {
		if !reflect.DeepEqual(legacyFixtureStep15CanvasComparable(doc), legacyFixtureStep15CanvasComparable(old)) {
			return commands.DocumentCommitMutation{}, repository.ErrCreationConflict
		}
		if reflect.DeepEqual(legacyFixtureStep15CanvasComparable(next), legacyFixtureStep15CanvasComparable(doc)) {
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
		return legacyFixtureStep15CreationError(e)
	}
	if !result.NoOp && result.Row != nil {
		project.Title, project.ProjectID = result.Row.Title, result.Row.ProjectID
		project.Revision, project.UpdatedAt = result.Row.Revision, result.Row.UpdatedAt
	}
	return nil
}

type legacyFixtureStep15CreationCanvas struct {
	svc      *Host
	validate func(string, json.RawMessage) error
}

func (h legacyFixtureStep15CreationCanvas) TaskPrincipal(user string) (identity.Principal, error) {
	return h.svc.TaskPrincipal(user)
}
func (h legacyFixtureStep15CreationCanvas) ValidateCanvasMediaAssets(user string, raw json.RawMessage) error {
	return h.validate(user, raw)
}
func legacyFixtureNewStep15CreationApplication(repo *repository.Repository, svc *Host, validate func(string, json.RawMessage) error) (*cp.Application, error) {
	if repo == nil || svc == nil || validate == nil {
		return nil, cp.ErrApplicationUnavailable
	}
	return cp.NewApplication(cp.ApplicationOptions{Store: legacyFixtureStep15CreationStore{repo, svc}, Prepare: legacyFixtureStep16CreationTasks{svc: svc}, Secrets: svc, Policy: svc.Platform(), Canvas: legacyFixtureStep15CreationCanvas{svc, validate}, Locker: svc.ResourceStorageLocker(), References: cp.NewReferenceService(legacyFixtureStep15PlatformResources{repo}), Wake: svc.WakeTaskDispatcher})
}
