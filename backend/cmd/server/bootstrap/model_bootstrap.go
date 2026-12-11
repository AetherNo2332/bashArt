package bootstrap

import (
	"encoding/json"
	"yingce/backend/internal/analytics"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/repository/taskstore"
	"yingce/backend/internal/service"
	taskapp "yingce/backend/internal/task/application"
)

func composeModelRuntime(repo *repository.Repository, svc *Host) error {
	if svc == nil {
		return logicalmodel.ErrRuntimeUnavailable
	}
	deps := modelDependencies(repo, svc)
	runtime, err := newModelRuntime(repo, svc.PlatformCoordinator(), deps)
	if err != nil {
		return err
	}
	svc.ModelRuntime = runtime
	svc.ModelRuntimeForStore = func(tx *repository.Repository) (*logicalmodel.Runtime, error) {
		return newTransactionModelRuntime(tx, deps)
	}
	return nil
}

func modelDependencies(repo *repository.Repository, svc *Host) logicalmodel.RuntimeDependencies {
	return logicalmodel.RuntimeDependencies{
		UserAccess: svc.ModelAccessPort.ModelUserAccess, SystemAccess: svc.ModelAccessPort.ModelSystemAccess, CreditPolicy: svc.BillingApplication.CreditPolicy,
		FeatureEnabled: svc.Platform().FeatureEnabled,
		NormalizeCapability: func(capability, protocolID, modelName string, raw json.RawMessage) (json.RawMessage, error) {
			if svc.ChannelRuntime == nil {
				return nil, logicalmodel.ErrRuntimeUnavailable
			}
			return svc.ChannelRuntime.NormalizeCapabilityRaw(capability, protocolID, modelName, raw)
		},
		TextWire: func(capability string, id model.ChannelInterfaceType) string {
			if analytics.NormalizeCapability(capability) != "text" {
				return ""
			}
			adapter, ok := svc.ProtocolRegistry().Resolve(string(id))
			if !ok {
				return ""
			}
			return adapter.Metadata().TextWire
		},
		ValidateThinking: service.ValidateThinkingLevelRequest, ValidateWorkflow: service.ValidateWorkflowProviderConfigRaw,
		ProtectTaskSecrets: svc.SettingsSecrets.ProtectTaskSecretsRaw, DecryptTaskInputJSON: svc.SettingsSecrets.DecryptTaskInputJSON,
		EstimateTaskBilling: svc.MediaBillingRuntime.EstimateTaskBillingRaw, RequireAdmin: channeladmin.RequireAdmin,
		AppendAudit: svc.AppendAdminAuditRaw, NewAudit: func(actor *model.User, action, kind, id, summary string, raw json.RawMessage) (*model.AdminAuditEvent, error) {
			return channeladmin.NewAdminAuditEvent(actor, action, kind, id, summary, raw)
		},
		CreateDirectAttempt: func(t *model.Task) (*model.RouteAttempt, error) {
			return taskapp.CreateDirectAttempt(taskstore.NewTaskStore(repo), t)
		}, FailureFacts: taskRouteFailureFacts,
	}
}
