package application

import (
	"encoding/json"
	"time"
	"yingce/backend/internal/canvas/references"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func emptyCreationCanvas(id string, now time.Time) json.RawMessage {
	return marshalRaw(map[string]any{"id": id, "referenceFieldsVersion": references.Version, "title": "智能创作", "createdAt": now.Format(time.RFC3339Nano), "updatedAt": now.Format(time.RFC3339Nano), "nodes": []any{}, "connections": []any{}, "chatSessions": []any{}, "activeChatId": nil, "backgroundMode": "dots", "showImageInfo": true, "viewport": map[string]any{"x": 0, "y": 0, "k": 1}, "previsScenes": []any{}})
}

func creationApprovalBaselineForCanvas(store RunTx, userID, canvasID string, ops []creationCanvasOp) (string, error) {
	_, raw, err := store.CanvasDocument(userID, canvasID)
	if err != nil {
		return "", err
	}
	return creationApprovalBaseline(string(raw), ops)
}

func (s *Application) validateCreationTextReferences(channelID string, resolved map[string]any, task *model.Task, prepared *PreparedTask) error {
	var input struct {
		ReferenceImages []generation.ResourcePlaceholderReference `json:"referenceImages"`
		AgentRequests   json.RawMessage                           `json:"agentRequests"`
	}
	if err := json.Unmarshal([]byte(task.InputJSON), &input); err != nil {
		return err
	}
	if len(input.ReferenceImages) > 0 {
		cm := prepared.ChannelModel
		if cm == nil {
			var err error
			cm, err = s.store.ChannelModelByKey(channelID, stringValue(resolved["model"]))
			if err != nil {
				return err
			}
		}
		profile, err := generation.DecodeModelCapabilityConfig(cm.CapabilityConfigJSON)
		if err != nil || profile == nil || profile.Text == nil || profile.Text.References.MaxImages < len(input.ReferenceImages) {
			return kernel.BadAuthRequest("当前文本模型未配置足够的图片理解能力")
		}
	}
	_, err := generation.ResolveResourcePlaceholders(input.AgentRequests, input.ReferenceImages, false)
	return err
}

// CreationQuoteFor uses the same prepared task and order as submission admission.
func CreationQuoteFor(task *model.Task, order *model.BillingOrder, signature string, expires time.Time) CreationQuote {
	return creationQuoteFor(task, order, signature, expires)
}

func SafeConfigRaw(raw json.RawMessage) (json.RawMessage, error) {
	var input map[string]any
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &input); err != nil {
			return nil, err
		}
	}
	return json.Marshal(creationSafeConfig(input))
}
