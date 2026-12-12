package ecommerceagent

import (
	"encoding/json"
	"strings"

	"yingce/backend/internal/kernel"
)

// PrepareTaskInput pins the configured stage model and thinking level on an
// ecommerce planning, direction or product-understanding text task before
// admission. Non-ecommerce tasks are returned unchanged. It only rewrites the
// explicit task input boundary; routing, billing and admission stay with the
// task owner. decode must be the shared exact JSON codec so this owner does not
// import the logical-model package back into the ecommerce domain.
func (s *CreativeApplication) PrepareTaskInput(logicalModelID string, raw json.RawMessage, decode func(json.RawMessage, any) error) (json.RawMessage, error) {
	if s == nil || decode == nil {
		return nil, kernel.NewAppError(503, "电商创意服务未配置")
	}
	var input map[string]any
	if err := decode(raw, &input); err != nil {
		return nil, err
	}
	metadata, _ := input["metadata"].(map[string]any)
	source, _ := metadata["source"].(string)
	stage, _ := metadata["stage"].(string)
	if source != "ecommerce-agent" || (stage != "planning" && stage != "creative-directions" && stage != "product-understanding") {
		return raw, nil
	}
	setting, err := s.EcommerceAgentSetting()
	if err != nil {
		return nil, err
	}
	ref := setting.VisionRef()
	thinking := setting.VisionThinkingLevel
	if stage == "planning" {
		ref = setting.PlanningRef()
		thinking = setting.ThinkingLevel
	}
	matches, err := TaskUsesModel(ref, logicalModelID, raw)
	if err != nil {
		return nil, err
	}
	if !matches {
		if stage == "planning" {
			return nil, kernel.InvalidModelSelection("电商 Agent 策划模型已由管理员更新，请刷新页面后重试")
		}
		return nil, kernel.InvalidModelSelection("电商 Agent 识图模型已由管理员更新，请刷新页面后重试")
	}
	options, _ := input["textOptions"].(map[string]any)
	if options == nil {
		options = map[string]any{}
	}
	options["thinkingLevel"] = kernel.DefaultString(strings.TrimSpace(thinking), "auto")
	input["textOptions"] = options
	return json.Marshal(input)
}
