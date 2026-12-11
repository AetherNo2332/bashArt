package store

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"time"

	"yingce/backend/internal/canvas/commands"
	cp "yingce/backend/internal/creationplatform"
	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	taskmod "yingce/backend/internal/task"
)

// TaskPrincipal derives the server-side principal for canvas writes.
type TaskPrincipal interface {
	TaskPrincipal(string) (identity.Principal, error)
}

// RunPolicy resolves the runtime quota policy when a check runs.
type RunPolicy interface {
	RuntimePolicy() (platform.RuntimePolicySetting, error)
}

// CanvasCommandFactory owns strict command assembly and the document
// comparison used to detect no-op or conflicting canvas saves. The function
// values are typed at construction so the exported options do not expose the
// canvas document map or a GORM repository.
type CanvasCommandFactory struct {
	Commands   any
	Comparable any
}

// ReferenceStore is the resource lookup port used by creation references.
type ReferenceStore interface {
	ResourceForUser(string, string) (*model.Resource, error)
}

// CreationStoreOptions binds the store to its repository and narrow owners.
type CreationStoreOptions struct {
	Repository *repository.Repository
	Principal  TaskPrincipal
	Policy     RunPolicy
	Canvas     CanvasCommandFactory
	References ReferenceStore
}

// CreationStore implements the creation run store. Every transaction callback
// receives a store bound to the same scoped repository and owners.
type CreationStore struct {
	repo       *repository.Repository
	principal  TaskPrincipal
	policy     RunPolicy
	commands   func(*repository.Repository) (*commands.Service, error)
	comparable func(commands.Document) commands.Document
	references *cp.ReferenceService
}

var _ cpapp.RunStore = (*CreationStore)(nil)

func NewCreationStore(o CreationStoreOptions) (*CreationStore, error) {
	if o.Repository == nil || o.Principal == nil || o.Policy == nil || o.Canvas.Commands == nil || o.Canvas.Comparable == nil || o.References == nil {
		return nil, cpapp.ErrApplicationUnavailable
	}
	commandsFunc, ok := o.Canvas.Commands.(func(*repository.Repository) (*commands.Service, error))
	if !ok {
		return nil, cpapp.ErrApplicationUnavailable
	}
	comparableFunc, ok := o.Canvas.Comparable.(func(commands.Document) commands.Document)
	if !ok {
		return nil, cpapp.ErrApplicationUnavailable
	}
	return &CreationStore{
		repo: o.Repository, principal: o.Principal, policy: o.Policy,
		commands: commandsFunc, comparable: comparableFunc, references: cp.NewReferenceService(o.References),
	}, nil
}

// ReferenceService exposes the reference validation service assembled from the
// store's resource port.
func (s *CreationStore) ReferenceService() *cp.ReferenceService {
	if s == nil {
		return nil
	}
	return s.references
}

func (s *CreationStore) CreationRun(user, id string) (*model.CreationRun, error) {
	value, err := s.repo.CreationRun(user, id)
	return value, Error(err)
}

func (s *CreationStore) CreationRuns(user string) ([]model.CreationRun, error) {
	return s.repo.CreationRuns(user)
}

func (s *CreationStore) CreationRunByClientKey(user, key string) (*model.CreationRun, error) {
	value, err := s.repo.CreationRunByClientKey(user, key)
	return value, Error(err)
}

func (s *CreationStore) CreateCreationRun(value *model.CreationRun) error {
	return Error(s.repo.CreateCreationRun(value))
}

func (s *CreationStore) MutateCreationRun(user, id string, fn func(*model.CreationRun, cpapp.RunTx) error) error {
	return Error(s.repo.MutateCreationRun(user, id, func(run *model.CreationRun, tx *repository.Repository) error {
		scoped := &CreationStore{
			repo: tx, principal: s.principal, policy: s.policy,
			commands: s.commands, comparable: s.comparable, references: s.references,
		}
		return fn(run, scoped)
	}))
}

func (s *CreationStore) CreationSubmission(user, run, id string) (*model.CreationSubmission, error) {
	value, err := s.repo.CreationSubmission(user, run, id)
	return value, Error(err)
}

func (s *CreationStore) CreationSubmissions(user, run string) ([]model.CreationSubmission, error) {
	return s.repo.CreationSubmissions(user, run)
}

func (s *CreationStore) SaveCreationSubmission(value *model.CreationSubmission) error {
	return s.repo.SaveCreationSubmission(value)
}

func (s *CreationStore) RevokeCreationSubmissions(run string) error {
	return s.repo.RevokeCreationSubmissions(run)
}

func (s *CreationStore) CanvasProjectForUser(user, id string) (*model.CanvasProject, error) {
	value, err := s.repo.CanvasProjectForUser(user, id)
	return value, Error(err)
}

func (s *CreationStore) CanvasDocument(user, id string) (*model.CanvasProject, json.RawMessage, error) {
	project, err := s.CanvasProjectForUser(user, id)
	if err != nil {
		return nil, nil, err
	}
	raw, err := s.repo.CanvasDocumentJSON(project)
	return project, raw, err
}

func (s *CreationStore) CreationPriceSignature(task *model.Task, channelID, modelKey string) (string, error) {
	return s.repo.CreationPriceSignature(task, channelID, modelKey)
}

func (s *CreationStore) TaskForUser(user, id string) (*model.Task, error) {
	return s.repo.TaskForUser(user, id)
}

func (s *CreationStore) ResourceForUser(user, id string) (*model.Resource, error) {
	return s.repo.ResourceForUser(user, id)
}

func (s *CreationStore) AssetsForUserIDs(user string, ids []string) ([]model.Asset, error) {
	return s.repo.AssetsForUserIDs(user, ids)
}

func (s *CreationStore) SystemChannel(id string) (*model.ModelChannel, error) {
	return s.repo.SystemChannel(id)
}

func (s *CreationStore) ChannelModelByKey(channelID, modelKey string) (*model.ChannelModel, error) {
	return s.repo.ChannelModelByKey(channelID, modelKey)
}

func (s *CreationStore) ValidateCreationStorage(user string, creating bool, delta int64) error {
	usage, err := s.repo.UserStorageUsage(user)
	if err != nil {
		return err
	}
	_, bytes, err := s.repo.CreationStorageUsage(user)
	if err != nil {
		return err
	}
	policy, err := s.policy.RuntimePolicy()
	if err != nil {
		return err
	}
	return taskmod.ValidateStructuredQuota(usage, "canvas", creating, bytes+delta, policy.Resource)
}

func (s *CreationStore) ValidateCanvasStorage(user string, creating bool, bytes int64) error {
	usage, err := s.repo.UserStorageUsage(user)
	if err != nil {
		return err
	}
	policy, err := s.policy.RuntimePolicy()
	if err != nil {
		return err
	}
	return taskmod.ValidateStructuredQuota(usage, "canvas", creating, bytes, policy.Resource)
}

func (s *CreationStore) CommitCreationTask(task *model.Task, order *model.BillingOrder, policy platform.RuntimePolicySetting) error {
	usage, err := s.repo.UserStorageUsage(task.UserID)
	if err != nil {
		return err
	}
	bytes := int64(len(task.Prompt) + len(task.InputJSON) + len(task.Error))
	if err = taskmod.ValidateTaskQuota(usage, bytes, policy.Resource); err != nil {
		return err
	}
	if order != nil {
		return Error(s.repo.CreateTaskWithCreditReservation(task, order, policy.Task.ActiveTaskLimit))
	}
	return Error(s.repo.CreateTaskWithActiveLimit(task, policy.Task.ActiveTaskLimit))
}

func (s *CreationStore) CreateCreationCanvas(principal identity.Principal, id, title string, raw json.RawMessage) error {
	commandsService, err := s.commands(s.repo)
	if err != nil {
		return err
	}
	var doc commands.Document
	if err = json.Unmarshal(raw, &doc); err != nil {
		return err
	}
	_, err = commandsService.CommitDocumentInTx(s.repo, commands.DocumentCommitRequest{
		Principal: principal, CanvasID: id, ClientID: "program:creation",
		Surface: repository.CanvasChangeSurfaceProgram, Actor: repository.CanvasChangeActorBrowser,
		LeaseHolder: repository.LeaseHolder{Kind: repository.LeaseHolderBrowser}, AllowCreate: true,
		Mutate: func(*repository.Repository, *model.CanvasProject, commands.Document, time.Time) (commands.DocumentCommitMutation, error) {
			return commands.DocumentCommitMutation{Document: doc, Title: &title}, nil
		},
	})
	return Error(err)
}

func (s *CreationStore) SaveCreationCanvas(project *model.CanvasProject, before, after json.RawMessage) error {
	var old, next commands.Document
	if err := json.Unmarshal(before, &old); err != nil {
		return err
	}
	if err := json.Unmarshal(after, &next); err != nil {
		return err
	}
	principal, err := s.principal.TaskPrincipal(project.UserID)
	if err != nil {
		return err
	}
	commandsService, err := s.commands(s.repo)
	if err != nil {
		return err
	}
	revision := project.Revision
	result, err := commandsService.CommitDocumentInTx(s.repo, commands.DocumentCommitRequest{
		Principal: principal, CanvasID: project.ID, ClientID: "program:bridge",
		Surface: repository.CanvasChangeSurfaceAgent, Actor: repository.CanvasChangeActorAgent,
		ActorKind: commands.ActorKindAgent, LeaseHolder: repository.LeaseHolder{Kind: repository.LeaseHolderAgent},
		ExpectedRevision: &revision, PreserveHistory: true, HistoryReason: "automatic",
		Mutate: func(_ *repository.Repository, current *model.CanvasProject, doc commands.Document, now time.Time) (commands.DocumentCommitMutation, error) {
			if !reflect.DeepEqual(s.comparable(doc), s.comparable(old)) {
				return commands.DocumentCommitMutation{}, repository.ErrCreationConflict
			}
			if reflect.DeepEqual(s.comparable(next), s.comparable(doc)) {
				return commands.DocumentCommitMutation{NoOp: true}, nil
			}
			delete(next, "revision")
			delete(next, "remoteContentHash")
			next["id"], next["updatedAt"] = current.ID, now.Format(time.RFC3339Nano)
			mutation := commands.DocumentCommitMutation{Document: next, PreserveTitle: true}
			if title, ok := next["title"].(string); ok {
				value := strings.TrimSpace(title)
				mutation.Title = &value
				mutation.PreserveTitle = false
			}
			if projectID, ok := next["projectId"].(string); ok {
				value := strings.TrimSpace(projectID)
				mutation.ProjectID = &value
			}
			return mutation, nil
		},
	})
	if errors.Is(err, repository.ErrCanvasRevisionConflict) {
		err = repository.ErrCreationConflict
	}
	if err != nil {
		return Error(err)
	}
	if !result.NoOp && result.Row != nil {
		project.Title, project.ProjectID = result.Row.Title, result.Row.ProjectID
		project.Revision, project.UpdatedAt = result.Row.Revision, result.Row.UpdatedAt
	}
	return nil
}
