package shortplay

import (
	"encoding/json"
	"errors"
	"strings"
	"yingce/backend/internal/kernel"
)

func (s *Service) ListAgentAssetsRaw(userID, canvasID, arguments string) (json.RawMessage, error) {
	if s == nil || nilDependency(s.store) {
		return nil, errors.New("shortplay: store is unavailable")
	}
	if strings.TrimSpace(canvasID) == "" {
		return nil, kernel.BadAuthRequest("短剧资产工具需要当前画布")
	}
	var query AgentAssetQuery
	if strings.TrimSpace(arguments) != "" {
		if err := json.Unmarshal([]byte(arguments), &query); err != nil {
			return nil, kernel.BadAuthRequest("短剧资产参数不是合法 JSON")
		}
	}
	value, err := s.ListAgentAssets(userID, canvasID, query)
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}
func (s *Service) ApplyAgentAssetRaw(userID, canvasID, arguments string) (json.RawMessage, error) {
	if s == nil || nilDependency(s.store) || nilDependency(s.runtime) {
		return nil, errors.New("shortplay: execution domain is not configured")
	}
	value, err := s.ApplyAgentAsset(userID, canvasID, arguments)
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}

// AgentError separates field validation from transport/storage errors without
// making this owner depend on the canvas adapter's argument-error type.
func AgentError(err error) (string, error) {
	var validation *ValidationError
	if errors.As(err, &validation) {
		return validation.Message, nil
	}
	return "", HTTPError(err)
}
