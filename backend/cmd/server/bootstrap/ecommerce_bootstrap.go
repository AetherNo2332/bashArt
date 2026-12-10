package bootstrap

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"

	"yingce/backend/internal/access/modelaccess"
	"yingce/backend/internal/authz"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/ecommerceagent"
	agentapp "yingce/backend/internal/ecommerceagent/application"
	catalogapp "yingce/backend/internal/ecommercecatalog/application"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	ecommerceadapter "yingce/backend/internal/taskadapters/ecommerce"
)

// prepareEcommerceDomains constructs the three instances before publishing any
// of them. Deferred callbacks capture the local instances, never an old embedded
// pointer or a second control authority. Constructors do not start workers.
func prepareEcommerceDomains(repo *repository.Repository, svc *Host, dataDir string) (func(), error) {
	if repo == nil || svc == nil || svc.Platform() == nil || svc.WorkerRuntime() == nil {
		return nil, kernel.NewAppError(503, "电商组合根依赖未配置")
	}
	if svc.EcommerceCatalogRuntime != nil || svc.EcommerceAgentRuntime != nil || svc.EcommerceCreativeApplication != nil {
		return nil, errors.New("ecommerce domains are already configured")
	}
	var creative *ecommerceagent.CreativeApplication
	catalog, err := newEcommerceCatalogRuntime(repo, dataDir, catalogapp.Host{
		RequireFeature: func() error { return svc.Platform().RequireFeature(platform.FeatureEcommerce) },
		RequireAdmin:   svc.RequireAdmin,
		OpenResource: func(owner, id string) (*model.Resource, io.ReadCloser, error) {
			if svc.ResourceService == nil {
				return nil, nil, kernel.NewAppError(503, "资源服务未配置")
			}
			return svc.OpenResource(owner, id)
		},
		RunLoop: svc.WorkerRuntime().GoLoop,
		RetrieveKnowledge: func(raw json.RawMessage) (*catalogapp.KnowledgeRetrieval, error) {
			if creative == nil {
				return nil, catalogapp.ErrUnavailable
			}
			var request ecommerceagent.DirectionsRequest
			if err := json.Unmarshal(raw, &request); err != nil {
				return nil, err
			}
			result, err := creative.RetrieveKnowledge(request)
			if err != nil {
				return nil, err
			}
			if result == nil {
				return nil, catalogapp.ErrUnavailable
			}
			return &catalogapp.KnowledgeRetrieval{Category: result.Category, Selected: result.Selected, SourcesBlocked: result.SourcesBlocked}, nil
		},
	})
	if err != nil {
		return nil, err
	}
	agent, err := newEcommerceAgentRuntime(repo, ecommerceAgentDependencies(svc, func() *ecommerceagent.CreativeApplication { return creative }))
	if err != nil {
		return nil, err
	}
	admin := channeladmin.New(repo, channeladmin.Deps{})
	creative, err = newEcommerceCreativeRuntime(repo, ecommerceagent.CreativeDeps{
		Models:         ecommerceCreativeModels{svc: svc},
		Projects:       catalog,
		Knowledge:      catalog,
		Provider:       agent,
		Directions:     catalog,
		RequireFeature: func() error { return svc.Platform().RequireFeature(platform.FeatureEcommerce) },
		RequireAdmin:   svc.RequireAdmin,
		Audit: func(actor *model.User, action, targetType, targetID, summary string, raw json.RawMessage) error {
			var metadata any
			if len(raw) != 0 {
				// Keep arbitrary audit numbers exact until the existing redactor.
				decoder := json.NewDecoder(bytes.NewReader(raw))
				decoder.UseNumber()
				if err := decoder.Decode(&metadata); err != nil {
					return err
				}
			}
			return admin.AppendAdminAudit(actor, action, targetType, targetID, summary, metadata)
		},
		NewID: kernel.NewID,
	})
	if err != nil {
		return nil, err
	}
	svc.EcommerceCatalogRuntime, svc.EcommerceAgentRuntime, svc.EcommerceCreativeApplication = catalog, agent, creative
	svc.EcommerceTaskHookFactory = ecommerceAgentRepositoryHook
	return catalog.StartWorkers, nil
}

func ecommerceAgentDependencies(svc *Host, creative func() *ecommerceagent.CreativeApplication) agentapp.Dependencies {
	return agentapp.Dependencies{
		RequireFeature: svc.Platform().RequireFeature,
		ImportImage: func(owner, url string) (*model.Resource, error) {
			if svc.ResourceService == nil {
				return nil, kernel.NewAppError(503, "资源服务未配置")
			}
			return svc.ImportResourceURL(owner, url, "image", 0, 0, 0)
		},
		OpenResource: func(owner, id string) (*model.Resource, io.ReadCloser, error) {
			if svc.ResourceService == nil {
				return nil, nil, kernel.NewAppError(503, "资源服务未配置")
			}
			return svc.OpenResource(owner, id)
		},
		UploadImage: func(owner, name string, data []byte) (*model.Resource, error) {
			if svc.ResourceService == nil {
				return nil, kernel.NewAppError(503, "资源服务未配置")
			}
			return svc.UploadResourceFile(owner, name, int64(len(data)), "image", 0, 0, 0, bytes.NewReader(data))
		},
		SystemChannel: func(id string) (agentapp.ChannelConnection, error) {
			row, err := svc.SystemChannel(id)
			if err != nil {
				return agentapp.ChannelConnection{}, err
			}
			if row == nil {
				return agentapp.ChannelConnection{}, kernel.NewAppError(503, "电商渠道未配置")
			}
			return agentapp.ChannelConnection{BaseURL: row.BaseURL, APIKey: row.APIKey}, nil
		},
		AgentSetting: func() (ecommerceagent.AgentSetting, error) {
			if creative() == nil {
				return ecommerceagent.AgentSetting{}, kernel.WrapAppError(503, "电商创意服务未配置", agentapp.ErrUnavailable)
			}
			return creative().EcommerceAgentSetting()
		},
		RequireUserAccess:                   func(user string) error { _, err := svc.ModelUserAccess(user); return err },
		RequireChannelForUser:               svc.ModelRuntime.RequireChannelForUser,
		ResolveLogicalModelRaw:              svc.ModelRuntime.ResolveLogicalModelRaw,
		ResolveProviderSnapshot:             func(raw json.RawMessage) (json.RawMessage, error) { return step16ResolveProviderSnapshot(svc, raw) },
		NormalizedChannelModelCapabilityRaw: svc.ModelRuntime.NormalizedChannelModelCapabilityRaw,
		RunTextJSON: func(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
			return step16RunTextJSON(svc, ctx, raw)
		},
		PostProviderForm: func(ctx context.Context, raw json.RawMessage, path, contentType string, body []byte) (json.RawMessage, error) {
			return step16PostProviderForm(svc, ctx, raw, path, contentType, body)
		},
		NewEcommerceBillingDraft: svc.NewEcommerceBillingDraft,
		MarkBillingRunning: func(id string) error {
			if svc.BillingApplication == nil {
				return kernel.NewAppError(503, "计费服务未配置")
			}
			return svc.BillingApplication.MarkBillingRunning(id)
		},
		// TaskApplication is installed after ecommerce. Resolve the shared owner
		// when invoked; a promoted method value here captures its current nil pointer.
		RegisterActiveTask: func(id string, cancel context.CancelFunc) {
			svc.TaskApplication.RegisterActiveTask(id, cancel)
		},
		UnregisterActiveTask: func(id string) { svc.TaskApplication.UnregisterActiveTask(id) },
		CancelActiveTask:     func(id string) { svc.TaskApplication.CancelActiveTask(id) },
		TaskPrincipal: func(userID string) (identity.Principal, error) {
			principal, err := svc.TaskPrincipal(userID)
			switch {
			case errors.Is(err, ErrTaskPrincipalUnavailable):
				return identity.Principal{}, ecommerceadapter.ErrUnavailable
			case errors.Is(err, ErrTaskPrincipalAccount):
				return identity.Principal{}, ecommerceadapter.ErrPrincipalRequired
			case errors.Is(err, modelaccess.ErrUnsupportedRole):
				return identity.Principal{}, authz.ErrInvalidUserFacts
			default:
				return principal, err
			}
		},
		GrantForTarget: svc.GrantTaskTarget,
	}
}
