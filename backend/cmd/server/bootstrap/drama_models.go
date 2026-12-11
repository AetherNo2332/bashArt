package bootstrap

import (
	"encoding/json"
	"sync"

	"yingce/backend/internal/drama"
	dramastore "yingce/backend/internal/drama/store"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/production"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/skills"
)

// dramaModels is the composition shell for the drama model port. The catalog,
// capability and skill rules live in internal/drama; this type only binds the
// process owners and keeps the existing construction literal in drama_runtime.
type dramaModels struct {
	svc    *Host
	repo   *repository.Repository
	skills *skills.Service
	once   sync.Once
	port   *drama.ModelAdapter
}

var _ drama.ModelPort = (*dramaModels)(nil)

func (h *dramaModels) adapter() *drama.ModelAdapter {
	h.once.Do(func() {
		h.port = drama.NewModelAdapter(drama.ModelAdapterOptions{
			UserAccess: h.svc.ModelUserAccess,
			State:      h.svc.ModelRuntime,
			ChannelModel: func(channelID, modelKey string) (*model.ChannelModel, error) {
				row, err := h.repo.ChannelModelByKey(channelID, modelKey)
				return row, dramastore.Error(err)
			},
			SkillFile: func(userID, skillID, path string) (drama.ModelSkillFile, error) {
				file, err := h.skills.SkillPackageFile(userID, skillID, path)
				if err != nil {
					return drama.ModelSkillFile{}, err
				}
				return drama.ModelSkillFile{Content: file.Content, Binary: file.Binary}, nil
			},
			FrontendModels: func() (bool, error) {
				return h.svc.Platform().FeatureEnabled(platform.FeatureFrontendModels)
			},
		})
	})
	return h.port
}

func (h *dramaModels) UserAccess(userID string) (*logicalmodel.Access, error) {
	return h.adapter().UserAccess(userID)
}

func (h *dramaModels) ModelCatalogStateRaw(a *logicalmodel.Access, raw json.RawMessage) (json.RawMessage, error) {
	return h.adapter().ModelCatalogStateRaw(a, raw)
}

func (h *dramaModels) PublicLogicalModelsStateRaw(a *logicalmodel.Access, raw json.RawMessage) (json.RawMessage, error) {
	return h.adapter().PublicLogicalModelsStateRaw(a, raw)
}

func (h *dramaModels) ResolveTaskLogicalModelStateRaw(a *logicalmodel.Access, id string, raw json.RawMessage, pinned *logicalmodel.PinnedRoute) (json.RawMessage, error) {
	return h.adapter().ResolveTaskLogicalModelStateRaw(a, id, raw, pinned)
}

func (h *dramaModels) RouteCatalogStateRaw() (json.RawMessage, error) {
	return h.adapter().RouteCatalogStateRaw()
}

func (h *dramaModels) QuoteLogicalModelRaw(userID, id string, raw json.RawMessage) (json.RawMessage, error) {
	return h.adapter().QuoteLogicalModelRaw(userID, id, raw)
}

func (h *dramaModels) QuoteChannelModelRaw(userID string, raw json.RawMessage) (json.RawMessage, error) {
	return h.adapter().QuoteChannelModelRaw(userID, raw)
}

func (h *dramaModels) FrontendModelsEnabled() (bool, error) {
	return h.adapter().FrontendModelsEnabled()
}

func (h *dramaModels) CapabilityRaw(choice drama.ModelChoice) (json.RawMessage, error) {
	return h.adapter().CapabilityRaw(choice)
}

func (h *dramaModels) WritingSkill(userID string, ref *drama.SkillRef, label string) (*production.WritingSkill, error) {
	return h.adapter().WritingSkill(userID, ref, label)
}
