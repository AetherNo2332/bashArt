package main

import (
	"bytes"
	"encoding/json"
	"io"
	"yingce/backend/internal/analytics"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
)

func prepareStep14ModelDomain(repo *repository.Repository, svc *service.Service) error {
	if svc == nil {
		return logicalmodel.ErrRuntimeUnavailable
	}
	runtime, err := newStep14ModelRuntime(repo, svc.PlatformCoordinator(), logicalmodel.RuntimeDependencies{
		UserAccess: svc.ModelUserAccess, SystemAccess: svc.ModelSystemAccess, CreditPolicy: svc.CreditPolicy,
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
		ProtectTaskSecrets: svc.ProtectTaskSecretsRaw, DecryptTaskInputJSON: svc.DecryptTaskInputJSON,
		EstimateTaskBilling: svc.EstimateTaskBillingRaw, RequireAdmin: svc.RequireAdmin,
		AppendAudit: svc.AppendAdminAuditRaw, NewAudit: svc.NewAdminAuditRaw,
		CreateDirectAttempt: svc.CreateDirectTaskAttempt, FailureFacts: svc.RouteFailureFacts,
	})
	if err != nil {
		return err
	}
	svc.ModelRuntime = runtime
	return nil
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
