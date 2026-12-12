package ecommerceagent

import (
	"bytes"
	"encoding/json"
	"io"
	"yingce/backend/internal/kernel"
)

type WorkbenchInput struct {
	Metadata json.RawMessage
	Model    string
}
type workbenchInput struct {
	Metadata map[string]any
	Config   struct{ Model string }
}

// PrepareWorkbenchTask edits only the explicit task input boundary. Its caller
// keeps the original typed task request and transaction hooks.
func (s *CreativeApplication) PrepareWorkbenchTask(userID string, input json.RawMessage, prompt string) (string, json.RawMessage, error) {
	if err := s.ready(); err != nil {
		return "", nil, err
	}
	var values map[string]any
	if err := decodeCreativeJSON(input, &values); err != nil {
		return "", nil, err
	}
	updated, err := s.prepareEcommerceWorkbenchTask(userID, values, prompt)
	if err != nil {
		return "", nil, err
	}
	encoded, err := json.Marshal(values)
	if err != nil {
		return "", nil, err
	}
	return updated, encoded, nil
}
func (s *CreativeApplication) ValidateWorkbenchResult(userID string, input WorkbenchInput, result json.RawMessage) (json.RawMessage, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	var internal workbenchInput
	internal.Config.Model = input.Model
	if len(input.Metadata) > 0 {
		if err := decodeCreativeJSON(input.Metadata, &internal.Metadata); err != nil {
			return nil, err
		}
	}
	var values map[string]any
	if err := decodeCreativeJSON(result, &values); err != nil {
		return nil, err
	}
	if err := s.validateEcommerceWorkbenchResult(userID, internal, values); err != nil {
		return nil, err
	}
	return json.Marshal(values)
}

// PreparePlanningAdmission checks feature, ownership and stage before the
// caller invokes its existing CreateTask with the same typed request.
func (s *CreativeApplication) PreparePlanningAdmission(userID, projectID, taskType string, input json.RawMessage) (json.RawMessage, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := s.deps.RequireFeature(); err != nil {
		return nil, err
	}
	if _, err := s.deps.Projects.EcommerceProject(userID, projectID); err != nil {
		return nil, err
	}
	var values map[string]any
	if err := decodeCreativeJSON(input, &values); err != nil {
		return nil, err
	}
	metadata, _ := values["metadata"].(map[string]any)
	stage := stringValue(metadata["stage"])
	if taskType != "canvas_text" || stringValue(values["mode"]) != "text" || (stage != "planning" && stage != "creative-directions" && stage != "product-understanding") {
		return nil, kernel.BadAuthRequest("电商策划入口只接收商品分析、风格推荐或策划文本任务")
	}
	metadata["source"], metadata["ecommerceProjectId"] = "ecommerce-agent", projectID
	return json.Marshal(values)
}
func TaskUsesModel(ref AgentModelRef, logicalModelID string, input json.RawMessage) (bool, error) {
	var values map[string]any
	if err := decodeCreativeJSON(input, &values); err != nil {
		return false, err
	}
	return ecommerceTaskUsesModel(ref, logicalModelID, values), nil
}

// Preserve every JSON number token on writeback, including integers above 2^53.
// Do not normalize unrelated task fields or compact the canvas snapshot here.
func decodeCreativeJSON(raw json.RawMessage, out any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(out); err != nil {
		return err
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err != nil {
			return err
		}
		return kernel.BadAuthRequest("JSON 包含多余内容")
	}
	return nil
}
