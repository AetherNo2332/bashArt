package ecommerceagent

// OrchestrationModel names one catalog text model in the stage configuration.
type OrchestrationModel struct {
	ChannelModelID string `json:"channelModelId,omitempty"`
	LogicalModelID string `json:"logicalModelId,omitempty"`
}

// OrchestrationRole is one stage: primary model, optional fallback, whether it
// reuses another stage, and the thinking level applied to the call.
type OrchestrationRole struct {
	Model         OrchestrationModel `json:"model"`
	Fallback      OrchestrationModel `json:"fallback"`
	Reuse         string             `json:"reuse,omitempty"`
	ThinkingLevel string             `json:"thinkingLevel,omitempty"`
}

// OrchestrationSetting is the administrator's ecommerce Agent stage
// configuration. Director may reuse Marketing, the older planning stage name.
type OrchestrationSetting struct {
	Version   int               `json:"version"`
	Enabled   bool              `json:"enabled"`
	Vision    OrchestrationRole `json:"vision"`
	Marketing OrchestrationRole `json:"marketing"`
	Director  OrchestrationRole `json:"director"`
}

// EmptyOrchestrationModel reports whether no model was selected.
func EmptyOrchestrationModel(value OrchestrationModel) bool {
	return value.ChannelModelID == "" && value.LogicalModelID == ""
}
