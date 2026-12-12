package logicalmodel

import (
	"errors"
	"strings"
	"time"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func (s *Runtime) adminLogicalModels(actor *model.User) ([]AdminLogicalModel, error) {

	if err := s.deps.RequireAdmin(actor); err != nil {

		return nil, err

	}

	return s.domainService().AdminModels()

}

func (s *Runtime) saveAdminLogicalModel(actor *model.User, id string, req LogicalModelRequest) (*AdminLogicalModel, error) {

	if err := s.deps.RequireAdmin(actor); err != nil {

		return nil, err

	}

	domain := s.domainService()

	bundle, err := domain.PrepareBundle(actor.ID, id, req)

	if err != nil {

		return nil, err

	}

	if err := s.repo.SaveLogicalModelBundle(bundle.Item, bundle.Revision, bundle.Routes, bundle.Creating); err != nil {

		return nil, err

	}

	s.invalidateRouteCatalog()

	action := map[bool]string{true: "logical_model.create", false: "logical_model.update"}[bundle.Creating]

	if err := s.appendAdminAudit(actor, action, "logical_model", bundle.Item.ID, "保存前台模型及供应线路", map[string]any{"revisionId": bundle.Revision.ID, "routeCount": len(bundle.Routes)}); err != nil {

		return nil, err

	}

	admin, err := domain.AdminModel(bundle.Item.ID)

	return admin, err

}

func (s *Runtime) deleteAdminLogicalModel(actor *model.User, id string) error {

	if err := s.deps.RequireAdmin(actor); err != nil {

		return err

	}

	item, err := s.repo.LogicalModel(strings.TrimSpace(id))

	if errors.Is(err, ErrNotFound) {

		return kernel.BadAuthRequest("前台模型不存在或已删除")

	}

	if err != nil {

		return err

	}

	if item.ArchivedAt != nil {

		return kernel.BadAuthRequest("前台模型不存在或已删除")

	}

	if item.SourceChannelModelID != "" {

		return kernel.BadAuthRequest("该前台模型由系统渠道自动同步，请在系统渠道模型中停用")

	}

	audit, err := s.newAdminAuditEvent(actor, "logical_model.archive", "logical_model", item.ID, "归档前台模型", map[string]any{"code": item.Code, "name": item.Name})

	if err != nil {

		return err

	}

	if err := s.repo.ArchiveLogicalModel(item.ID, audit, time.Now()); err != nil {

		if errors.Is(err, ErrLogicalModelInUse) {

			return kernel.BadAuthRequest("前台模型仍被排队中或进行中任务使用，请等待任务结束后再归档")

		}

		if errors.Is(err, ErrNotFound) {

			return kernel.BadAuthRequest("前台模型不存在或已删除")

		}

		return err

	}

	s.invalidateRouteCatalog()

	return nil

}

func (s *Runtime) logicalModelBundle(actor *model.User, id string, req LogicalModelRequest) (*model.LogicalModel, *model.LogicalModelRevision, []model.LogicalModelRoute, bool, error) {

	bundle, err := s.domainService().PrepareBundle(actor.ID, id, req)

	if err != nil {

		return nil, nil, nil, false, err

	}

	return bundle.Item, bundle.Revision, bundle.Routes, bundle.Creating, nil

}

func (s *Runtime) simulateLogicalModelRoute(actor *model.User, id string, intent Intent) (*RouteSimulationResult, error) {

	if err := s.deps.RequireAdmin(actor); err != nil {

		return nil, err

	}

	snapshot, err := s.routeCatalogSnapshot()

	if err != nil {

		return nil, err

	}

	cached, ok := snapshot.Models[id]

	if !ok {

		return nil, kernel.BadAuthRequest("前台模型未启用或尚未发布")

	}

	result := SimulateRoute(domainCatalogModel(cached), intent, SimulationOptions{

		Match: func(spec generation.CapabilitySpec, domainIntent Intent) CapabilityMatch {

			return domainCapabilityMatch(MatchCapability(spec, appModelRequestIntent(domainIntent)))

		},

		RouteBlocked: s.domainRouteBlocked,
	})

	return appSimulationResult(result), nil

}

func (s *Runtime) applyLogicalModelSource(req *LogicalModelRequest, sourceChannelModelID string, creating bool) (string, error) {

	source, err := s.repo.ChannelModel(sourceChannelModelID)

	if err != nil {

		return "", kernel.BadAuthRequest("系统渠道模型不存在")

	}

	if _, err := s.repo.AdminSystemChannel(source.ChannelID); err != nil {

		return "", kernel.BadAuthRequest("前台模型只能同步系统渠道模型")

	}

	spec, err := channelModelCapabilitySpec(*source, s)

	if err != nil {

		return "", err

	}

	defaults, err := channelModelDefaultOptions(*source, spec, s)

	if err != nil {

		return "", err

	}

	return ApplySource(req, *source, spec, defaults, creating), nil

}
