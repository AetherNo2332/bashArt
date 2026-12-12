package worker

import (
	"errors"
	"reflect"
	identityworker "yingce/backend/internal/identity/worker"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

var ErrUnavailable = errors.New("Agent worker runtime unavailable")

type Credentials interface {
	Seed(string, string, string) error
	Authenticate(string, string) (*model.AgentWorker, error)
	Provision(string, string) (string, error)
	Revoke(string) error
	List() ([]model.AgentWorker, error)
}
type RunGrants interface {
	Issue(string, string, string, string, int64) (string, error)
	Check(string, string, string, string, int64) (string, bool)
}
type Admin interface{ RequireAdmin(*model.User) error }
type Service struct {
	registry Credentials
	grants   RunGrants
	admin    Admin
	lookup   func(string) string
}

func NewService(registry Credentials, grants RunGrants, admin Admin, lookup func(string) string) *Service {
	return &Service{registry: registry, grants: grants, admin: admin, lookup: lookup}
}
func nilPort(value any) bool {
	if value == nil {
		return true
	}
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Pointer, reflect.Func, reflect.Interface, reflect.Map, reflect.Slice, reflect.Chan:
		return v.IsNil()
	}
	return false
}
func (s *Service) Ready() error {
	if s == nil || nilPort(s.registry) || nilPort(s.grants) || nilPort(s.admin) || s.lookup == nil {
		return ErrUnavailable
	}
	return nil
}

type AgentRunGrant = identityworker.Grant

func (s *Service) AgentWorkerOwnsOwner(id, owner string) bool { return OwnsOwner(id, owner) }
func (s *Service) SeedAgentWorker() error {
	if err := s.Ready(); err != nil {
		return err
	}
	return s.registry.Seed(s.lookup("CANVAS_AGENT_WORKER_ID"), s.lookup("CANVAS_AGENT_WORKER_TOKEN"), s.lookup("CANVAS_AGENT_WORKER_USER_ID"))
}
func (s *Service) AuthenticateAgentWorker(id, secret string) (*model.AgentWorker, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	return s.registry.Authenticate(id, secret)
}
func (s *Service) IssueAgentRunGrant(workerID, owner, userID, runID string, epoch int64) (string, error) {
	if err := s.Ready(); err != nil {
		return "", err
	}
	return s.grants.Issue(workerID, owner, userID, runID, epoch)
}
func (s *Service) ValidateAgentRunGrant(token, userID, runID, owner string, epoch int64) bool {
	_, ok := s.CheckAgentRunGrant(token, userID, runID, owner, epoch)
	return ok
}
func (s *Service) CheckAgentRunGrant(token, userID, runID, owner string, epoch int64) (string, bool) {
	if s.Ready() != nil {
		return "", false
	}
	return s.grants.Check(token, userID, runID, owner, epoch)
}
func (s *Service) AdminProvisionAgentWorker(actor *model.User, id, userID string) (string, error) {
	if err := s.Ready(); err != nil {
		return "", err
	}
	if err := s.admin.RequireAdmin(actor); err != nil {
		return "", err
	}
	if !ValidID(id) {
		return "", kernel.BadAuthRequest("invalid worker ID")
	}
	return s.registry.Provision(id, userID)
}
func (s *Service) AdminRevokeAgentWorker(actor *model.User, id string) error {
	if err := s.Ready(); err != nil {
		return err
	}
	if err := s.admin.RequireAdmin(actor); err != nil {
		return err
	}
	return s.registry.Revoke(id)
}
func (s *Service) AdminAgentWorkers(actor *model.User) ([]model.AgentWorker, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	if err := s.admin.RequireAdmin(actor); err != nil {
		return nil, err
	}
	return s.registry.List()
}
