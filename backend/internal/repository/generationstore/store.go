// Package generationstore adapts repository, channel and resource reads to the
// provider transport generation ports. Decryption, gorm error mapping and style
// profile projection stay here so capability packages never import repository.
package generationstore

import (
	"errors"
	"io"
	"strings"
	"time"

	"gorm.io/gorm"

	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	"yingce/backend/internal/provider/transport"
	"yingce/backend/internal/repository"
)

// SystemChannelReader is the decrypted system channel lookup owned by the
// channel capability. Repository reads alone would expose encrypted secrets.
type SystemChannelReader interface {
	SystemChannel(string) (*model.ModelChannel, error)
}

// ResourceSource is the resource capability surface needed for media hydration.
type ResourceSource interface {
	OpenResource(string, string) (*model.Resource, io.ReadCloser, error)
	ProviderResourceURL(*model.Resource, time.Time) (string, error)
}

// Store implements the transport config, media and style profile ports over one
// repository handle. The handle may be root or transaction scoped; callers own
// that choice.
type Store struct {
	repo      *repository.Repository
	channels  SystemChannelReader
	resources ResourceSource
	policy    func() (int64, error)
}

var (
	_ transport.ConfigStore       = Store{}
	_ transport.MediaSource       = Store{}
	_ transport.StyleProfileStore = Store{}
)

// New returns a store over repo with the owning channel channel and resource
// readers injected by the composition root.
func New(repo *repository.Repository, channels SystemChannelReader, resources ResourceSource, uploadLimit func() (int64, error)) Store {
	return Store{repo: repo, channels: channels, resources: resources, policy: uploadLimit}
}

// Ready reports whether the store has every non-nil dependency.
func (s Store) Ready() bool {
	return s.repo != nil && s.channels != nil && s.resources != nil && s.policy != nil
}

func (s Store) SystemChannel(id string) (*model.ModelChannel, error) {
	if s.channels == nil {
		return nil, generation.ErrExecutionUnavailable
	}
	return s.channels.SystemChannel(id)
}

func (s Store) ChannelModelByKey(id, key string) (*model.ChannelModel, error) {
	if s.repo == nil {
		return nil, generation.ErrExecutionUnavailable
	}
	return s.repo.ChannelModelByKey(id, key)
}

func (s Store) ChannelModels(id string, all bool) ([]model.ChannelModel, error) {
	if s.repo == nil {
		return nil, generation.ErrExecutionUnavailable
	}
	return s.repo.ChannelModels(id, all)
}

func (s Store) ChannelMediaTransport(id string) (*generation.ReferenceMediaTransport, error) {
	if s.repo == nil {
		return nil, generation.ErrExecutionUnavailable
	}
	return channeladmin.New(s.repo, channeladmin.Deps{}).ChannelMediaTransport(id)
}

func (s Store) OpenResource(user, id string) (*model.Resource, io.ReadCloser, error) {
	if s.resources == nil {
		return nil, nil, generation.ErrExecutionUnavailable
	}
	return s.resources.OpenResource(user, id)
}

func (s Store) ProviderResourceURL(resource *model.Resource, expires time.Time) (string, error) {
	if s.resources == nil {
		return "", generation.ErrExecutionUnavailable
	}
	return s.resources.ProviderResourceURL(resource, expires)
}

func (s Store) ResourceUploadLimitMB() (int64, error) {
	if s.policy == nil {
		return 0, generation.ErrExecutionUnavailable
	}
	return s.policy()
}

func (s Store) TaskProjectStyleProfile(userID string, canvasOrProjectID string) (string, string, bool, error) {
	if s.repo == nil {
		return "", "", false, generation.ErrExecutionUnavailable
	}
	id := strings.TrimSpace(canvasOrProjectID)
	if id == "" {
		return "", "", false, nil
	}
	if canvas, err := s.repo.CanvasProjectForUser(userID, id); err == nil {
		if strings.TrimSpace(canvas.ProjectID) == "" {
			return "", "", false, nil
		}
		project, projectErr := s.repo.ProjectForUser(userID, canvas.ProjectID)
		if projectErr != nil {
			return "", "", true, projectErr
		}
		return project.StyleProfileJSON, project.StylePresetID, true, nil
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return "", "", false, err
	}
	project, err := s.repo.ProjectForUser(userID, id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", "", false, nil
		}
		return "", "", false, err
	}
	return project.StyleProfileJSON, project.StylePresetID, true, nil
}
