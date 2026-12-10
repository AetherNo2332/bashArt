package bootstrap

import (
	"bytes"
	"encoding/json"
	"io"
	"yingce/backend/internal/analytics"
	"yingce/backend/internal/billing"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/policysettings/secret"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
	taskapp "yingce/backend/internal/task/application"
)

func prepareStep14ModelDomain(repo *repository.Repository, svc *Host) error {
	if svc == nil {
		return logicalmodel.ErrRuntimeUnavailable
	}
	deps := step14ModelDependencies(repo, svc)
	runtime, err := newStep14ModelRuntime(repo, svc.PlatformCoordinator(), deps)
	if err != nil {
		return err
	}
	svc.ModelRuntime = runtime
	svc.ModelRuntimeForStore = func(tx *repository.Repository) (*logicalmodel.Runtime, error) {
		return newStep16TransactionModelRuntime(tx, deps)
	}
	return nil
}

func step14ModelDependencies(repo *repository.Repository, svc *Host) logicalmodel.RuntimeDependencies {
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
		ProtectTaskSecrets: step14ProtectTaskSecrets(svc.SettingsSecrets), DecryptTaskInputJSON: step14DecryptTaskInputJSON(svc.SettingsSecrets),
		EstimateTaskBilling: step14EstimateTaskBilling(svc.MediaBillingRuntime), RequireAdmin: channeladmin.RequireAdmin,
		AppendAudit: svc.AppendAdminAuditRaw, NewAudit: func(actor *model.User, action, kind, id, summary string, raw json.RawMessage) (*model.AdminAuditEvent, error) {
			return channeladmin.NewAdminAuditEvent(actor, action, kind, id, summary, raw)
		},
		CreateDirectAttempt: func(t *model.Task) (*model.RouteAttempt, error) {
			return taskapp.CreateDirectAttempt(step16TaskStore{Repository: repo}, t)
		}, FailureFacts: step16TaskRouteFailureFacts,
	}
}
func step14ProtectTaskSecrets(secrets *secret.Service) func(json.RawMessage) (json.RawMessage, error) {
	return func(raw json.RawMessage) (json.RawMessage, error) {
		if secrets == nil {
			return nil, secret.ErrUnavailable
		}
		return secrets.ProtectTaskSecretsRaw(raw)
	}
}

func step14DecryptTaskInputJSON(secrets *secret.Service) func(string) (string, error) {
	return func(raw string) (string, error) {
		if secrets == nil {
			return "", secret.ErrUnavailable
		}
		return secrets.DecryptTaskInputJSON(raw)
	}
}

func step14EstimateTaskBilling(estimator *billing.MediaEstimator) func(string, json.RawMessage, string) billing.TokenEstimate {
	return func(user string, raw json.RawMessage, capability string) billing.TokenEstimate {
		if estimator == nil {
			return billing.TokenEstimate{}
		}
		return estimator.EstimateTaskBillingRaw(user, raw, capability)
	}
}

func decodeStep14ModelValue(raw json.RawMessage, value any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(value); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return kernel.BadAuthRequest("模型参数格式无效")
	}
	return nil
}
