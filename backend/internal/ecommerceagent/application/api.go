package application

import (
	"context"
	"encoding/json"
	"yingce/backend/internal/ecommerceagent"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// Public transport DTOs do not expose the legacy Event.Data/PosterCanvas.Meta maps.
type Event struct {
	Event          string          `json:"event"`
	TaskID         string          `json:"task_id,omitempty"`
	ConversationID string          `json:"conversation_id,omitempty"`
	Answer         string          `json:"answer,omitempty"`
	Data           json.RawMessage `json:"data,omitempty"`
}

func (s *Runtime) GenerateEcommerceAgent(ctx context.Context, userID string, req ecommerceagent.Request, emit func(Event) error) (*EcommerceAgentTaskView, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if ctx == nil || emit == nil {
		return nil, kernel.BadAuthRequest("电商生成上下文与事件接收器不能为空")
	}
	return s.generateEcommerceAgent(ctx, userID, req, func(event ecommerceagent.Event) error {
		var raw json.RawMessage
		if event.Data != nil {
			encoded, err := json.Marshal(event.Data)
			if err != nil {
				return err
			}
			raw = encoded
		}
		return emit(Event{Event: event.Event, TaskID: event.TaskID, ConversationID: event.ConversationID, Answer: event.Answer, Data: raw})
	})
}
func (s *Runtime) HelpWriteEcommerceAgent(ctx context.Context, userID, text, platform, language string) (json.RawMessage, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	value, err := s.helpWriteEcommerceAgent(ctx, userID, text, platform, language)
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}
func (s *Runtime) QuoteEcommerceAgent(userID string, req ecommerceagent.Request) (json.RawMessage, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	value, err := s.quoteEcommerceAgent(userID, req)
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}
func (s *Runtime) SaveEcommerceAgentCanvas(userID, projectID string, raw json.RawMessage) (*model.EcommerceAgentCanvasVersion, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	// Decode only inside the application. The request remains the same JSON document.
	var canvas ecommerceagent.PosterCanvas
	if err := decodeJSONUseNumber(raw, &canvas); err != nil {
		return nil, err
	}
	return s.saveEcommerceAgentCanvas(userID, projectID, canvas)
}
func (s *Runtime) CreativeMode() string { return ecommerceConfig().Mode }
func (s *Runtime) CreativeReference(userID, url string) (string, error) {
	if err := s.ready(); err != nil {
		return "", err
	}
	uri, _, _, err := s.ecommerceReference(userID, url)
	return uri, err
}
func (s *Runtime) CreativeVisionSession(userID string) (ecommerceagent.CreativeTextSession, error) {
	if err := s.ready(); err != nil {
		return ecommerceagent.CreativeTextSession{}, err
	}
	cfg, err := s.ecommerceVisionText(userID, ecommerceConfig())
	if err != nil {
		return ecommerceagent.CreativeTextSession{}, err
	}
	if err := cfg.validate(); err != nil {
		return ecommerceagent.CreativeTextSession{}, err
	}
	return ecommerceagent.CreativeTextSession{Mode: cfg.Mode, TextModel: cfg.TextModel, Chat: func(ctx context.Context, taskID, system, prompt string, images []string) (json.RawMessage, error) {
		var result json.RawMessage
		if err := s.ecommerceChatJSON(ctx, cfg, taskID, system, prompt, images, &result); err != nil {
			return nil, err
		}
		return result, nil
	}}, nil
}
func (s *Runtime) RequireOwnedEcommerceProject(userID, projectID string) error {
	if err := s.ready(); err != nil {
		return err
	}
	return s.requireOwnedEcommerceProject(userID, projectID)
}
func (s *Runtime) RequireTaskGenerationFeaturesRaw(userID, projectID, taskType, operation, kind string, raw json.RawMessage) error {
	if err := s.ready(); err != nil {
		return err
	}
	var input map[string]any
	if len(raw) > 0 {
		if err := decodeJSONUseNumber(raw, &input); err != nil {
			return err
		}
	}
	return s.requireTaskGenerationFeatures(userID, projectID, taskType, operation, kind, input)
}

func (s *Runtime) HelpWriteEcommerceAgentRaw(ctx context.Context, userID, text, platform, language string) (json.RawMessage, error) {
	return s.HelpWriteEcommerceAgent(ctx, userID, text, platform, language)
}
func (s *Runtime) QuoteEcommerceAgentRaw(userID string, req ecommerceagent.Request) (json.RawMessage, error) {
	return s.QuoteEcommerceAgent(userID, req)
}
func (s *Runtime) SaveEcommerceAgentCanvasRaw(userID, projectID string, raw json.RawMessage) (*model.EcommerceAgentCanvasVersion, error) {
	return s.SaveEcommerceAgentCanvas(userID, projectID, raw)
}
func (s *Runtime) GenerateEcommerceAgentRaw(ctx context.Context, userID string, req ecommerceagent.Request, emit func(json.RawMessage) error) (json.RawMessage, error) {
	if emit == nil {
		return nil, kernel.BadAuthRequest("电商事件接收器不能为空")
	}
	view, err := s.GenerateEcommerceAgent(ctx, userID, req, func(event Event) error {
		raw, err := json.Marshal(event)
		if err != nil {
			return err
		}
		return emit(raw)
	})
	if view == nil {
		return nil, err
	}
	raw, marshalErr := json.Marshal(view)
	if err != nil {
		return raw, err
	}
	return raw, marshalErr
}

var _ ecommerceagent.CreativeProviderPort = (*Runtime)(nil)

func (s *Runtime) Ready() error { return s.ready() }
