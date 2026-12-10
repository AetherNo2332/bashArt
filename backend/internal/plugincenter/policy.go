package plugincenter

import (
	"strings"
	"yingce/backend/internal/payment"
	"yingce/backend/internal/sms"
	workflowtools "yingce/backend/internal/tools/workflow"
)

const (
	PluginEagleAssetConnector = "eagle-asset-connector"
	PluginPromptOptimizer     = "prompt-optimizer"
	PluginPortraitClearance   = "portrait-clearance"
	PluginAIArtCritique       = "ai-art-critique"
	PluginMediaConversion     = "media-conversion"
	PluginEditorShell         = "editor-shell"
	PluginUserFeedback        = "user-feedback"

	PluginOriginOfficial = "official"
	PluginOriginSystem   = "system"
	PluginOriginUploaded = "uploaded"

	PluginKindProtocol    = "protocol"
	PluginKindApplication = "application"
	PluginKindPayment     = "payment"
	PluginKindSMS         = "sms"

	PluginScopeSystem = "system"
	PluginScopeUser   = "user"

	PluginConfigurationNone   = "none"
	PluginConfigurationSystem = "system"
	PluginConfigurationUser   = "user"
)

// PluginManagementView is computed by the host. Uploaded manifests cannot
// choose their own privilege or activation scope.
type PluginManagementView struct {
	Origin             string `json:"origin"`
	Kind               string `json:"kind"`
	ActivationScope    string `json:"activationScope"`
	ConfigurationScope string `json:"configurationScope"`
}

var OfficialApplicationPolicies = map[string]PluginManagementView{
	workflowtools.WorkflowPluginRunningHub: {
		Origin: PluginOriginOfficial, Kind: PluginKindApplication,
		ActivationScope: PluginScopeUser, ConfigurationScope: PluginConfigurationUser,
	},
	PluginEagleAssetConnector: {
		Origin: PluginOriginOfficial, Kind: PluginKindApplication,
		ActivationScope: PluginScopeUser, ConfigurationScope: PluginConfigurationUser,
	},
	PluginPromptOptimizer: {
		Origin: PluginOriginOfficial, Kind: PluginKindApplication,
		ActivationScope: PluginScopeUser, ConfigurationScope: PluginConfigurationNone,
	},
	PluginPortraitClearance: {
		Origin: PluginOriginOfficial, Kind: PluginKindApplication,
		ActivationScope: PluginScopeUser, ConfigurationScope: PluginConfigurationNone,
	},
	PluginAIArtCritique: {
		Origin: PluginOriginOfficial, Kind: PluginKindApplication,
		ActivationScope: PluginScopeUser, ConfigurationScope: PluginConfigurationNone,
	},
	PluginMediaConversion: {
		Origin: PluginOriginOfficial, Kind: PluginKindApplication,
		ActivationScope: PluginScopeUser, ConfigurationScope: PluginConfigurationNone,
	},
	PluginEditorShell: {
		Origin: PluginOriginOfficial, Kind: PluginKindApplication,
		ActivationScope: PluginScopeUser, ConfigurationScope: PluginConfigurationNone,
	},
	PluginUserFeedback: {
		Origin: PluginOriginOfficial, Kind: PluginKindApplication,
		ActivationScope: PluginScopeUser, ConfigurationScope: PluginConfigurationNone,
	},
}

var SystemPaymentPolicies = map[string]PluginManagementView{
	payment.PluginWeChatNative: {
		Origin: PluginOriginSystem, Kind: PluginKindPayment,
		ActivationScope: PluginScopeSystem, ConfigurationScope: PluginConfigurationSystem,
	},
	payment.PluginAlipayPage: {
		Origin: PluginOriginSystem, Kind: PluginKindPayment,
		ActivationScope: PluginScopeSystem, ConfigurationScope: PluginConfigurationSystem,
	},
}

func PluginManagement(pluginID string, source string) PluginManagementView {
	if strings.TrimSpace(source) == PluginOriginUploaded {
		return PluginManagementView{
			Origin: PluginOriginUploaded, Kind: PluginKindProtocol,
			ActivationScope: PluginScopeSystem, ConfigurationScope: PluginConfigurationSystem,
		}
	}
	if policy, ok := OfficialApplicationPolicies[strings.TrimSpace(pluginID)]; ok {
		return policy
	}
	if policy, ok := SystemPaymentPolicies[strings.TrimSpace(pluginID)]; ok {
		return policy
	}
	if policy, ok := SystemSMSPolicies[strings.TrimSpace(pluginID)]; ok {
		return policy
	}
	return PluginManagementView{
		Origin: PluginOriginOfficial, Kind: PluginKindProtocol,
		ActivationScope: PluginScopeSystem, ConfigurationScope: PluginConfigurationSystem,
	}
}

func PluginManagementFromView(plugin PluginView) PluginManagementView {
	policy := PluginManagement(plugin.Manifest.ID, plugin.Source)
	if policy.Kind != PluginKindProtocol || len(plugin.Manifest.Contributes.PaymentProviders) == 0 {
		return policy
	}
	origin := strings.TrimSpace(plugin.Source)
	if origin == "" {
		origin = PluginOriginOfficial
	}
	return PluginManagementView{
		Origin: origin, Kind: PluginKindPayment,
		ActivationScope: PluginScopeSystem, ConfigurationScope: PluginConfigurationSystem,
	}
}

func KnownPluginIDs(items []PluginView) []string {
	seen := make(map[string]struct{}, len(items)+len(OfficialApplicationPolicies)+len(SystemPaymentPolicies))
	ids := make([]string, 0, len(items)+len(OfficialApplicationPolicies)+len(SystemPaymentPolicies))
	for id := range OfficialApplicationPolicies {
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	for id := range SystemPaymentPolicies {
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	for id := range SystemSMSPolicies {
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	for _, item := range items {
		if _, exists := seen[item.Manifest.ID]; exists {
			continue
		}
		seen[item.Manifest.ID] = struct{}{}
		ids = append(ids, item.Manifest.ID)
	}
	return ids
}

func RuntimePluginByID(items []PluginView, pluginID string) (PluginView, bool) {
	for _, item := range items {
		if item.Manifest.ID == pluginID {
			return item, true
		}
	}
	return PluginView{}, false
}

var SystemSMSPolicies = map[string]PluginManagementView{
	sms.PluginAliyun:  {Origin: PluginOriginSystem, Kind: "sms", ActivationScope: PluginScopeSystem, ConfigurationScope: PluginConfigurationSystem},
	sms.PluginTencent: {Origin: PluginOriginSystem, Kind: "sms", ActivationScope: PluginScopeSystem, ConfigurationScope: PluginConfigurationSystem},
}

func IsSystemSMSPluginID(id string) bool { _, ok := SystemSMSPolicies[id]; return ok }
