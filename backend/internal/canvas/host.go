package canvas

import (
	"context"

	"yingce/backend/internal/assets"
	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// Host 由组合根注入，避免 canvas → service 回环。
type Host interface {
	EncryptSecret(value string) (string, error)
	DecryptSecret(value string) (string, error)
	OpenResourceRange(userID string, resource *model.Resource, rangeHeader string) (*assets.ResourceStream, error)
	PrepareResourceDelivery(userID string, resource *model.Resource, options assets.AccessOptions, rangeHeader string) (*assets.ResourceDelivery, error)
	WithStorageLock(fn func() error) error
	StructuredQuota(userID, kind string, creating bool, deltaBytes int64) error
	CanvasQuotaCheck(userID string) (func(*repository.Repository, bool, int64) error, error)
	StructuredReplacementQuota(userID, kind string, count int, bytes int64) error
	DeleteUserAssetWithResources(userID, assetID string, purge bool) error
	PurgeUserAssetsWithResources(userID string, assetIDs []string) error
	RecordActivity(userID, event string, count int)
	CanvasCommands() *commands.Service
}

type nopHost struct{}

func (nopHost) EncryptSecret(value string) (string, error) { return value, nil }
func (nopHost) DecryptSecret(value string) (string, error) { return value, nil }
func (nopHost) OpenResourceRange(string, *model.Resource, string) (*assets.ResourceStream, error) {
	return nil, nil
}
func (nopHost) PrepareResourceDelivery(string, *model.Resource, assets.AccessOptions, string) (*assets.ResourceDelivery, error) {
	return nil, nil
}
func (nopHost) WithStorageLock(fn func() error) error {
	if fn == nil {
		return nil
	}
	return fn()
}
func (nopHost) CanvasQuotaCheck(string) (func(*repository.Repository, bool, int64) error, error) {
	return func(*repository.Repository, bool, int64) error { return nil }, nil
}
func (nopHost) StructuredQuota(string, string, bool, int64) error           { return nil }
func (nopHost) StructuredReplacementQuota(string, string, int, int64) error { return nil }
func (nopHost) DeleteUserAssetWithResources(string, string, bool) error     { return nil }
func (nopHost) PurgeUserAssetsWithResources(string, []string) error         { return nil }
func (nopHost) RecordActivity(string, string, int)                          {}
func (nopHost) CanvasCommands() *commands.Service                           { return nil }

type Service struct {
	repo     *repository.Repository
	host     Host
	commands *commands.Service
}

func New(repo *repository.Repository, host Host) *Service {
	if host == nil {
		host = nopHost{}
	}
	return &Service{repo: repo, host: host}
}

func (s *Service) commandService() *commands.Service {
	if cmds := s.host.CanvasCommands(); cmds != nil {
		return cmds
	}
	if s.commands == nil {
		cmds, err := commands.NewServiceStrict(s.repo, commands.ServiceOptions{Authorize: denyCanvasCommand})
		if err != nil {
			// The canvas domain cannot import the task adapter without reversing
			// the dependency direction, so a host without a command service keeps
			// a deny-all authorizer instead of falling back to the legacy owner
			// check. A nil repository cannot build the strict service; the
			// authorizer still denies every call.
			cmds = commands.NewService(s.repo, commands.ServiceOptions{Authorize: denyCanvasCommand})
		}
		s.commands = cmds
	}
	return s.commands
}

// denyCanvasCommand keeps the domain fallback fail-closed until the composition
// root injects Host.CanvasCommands.
func denyCanvasCommand(context.Context, *repository.Repository, identity.Principal, string, string) error {
	return commands.ErrAuthorizeRequired
}
