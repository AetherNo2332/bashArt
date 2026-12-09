package transport

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/provider"
)

func decodeJSONResponse(client *Client, req *http.Request, target any) error {
	data, mimeType, err := client.Do(req.Context(), req)
	if err != nil {
		return err
	}
	if !strings.Contains(mimeType, "json") && !json.Valid(data) {
		return provider.ResponseDecodeError{Err: fmt.Errorf("接口返回非 JSON 内容：%s", mimeType)}
	}
	if err := json.Unmarshal(data, target); err != nil {
		return provider.ResponseDecodeError{Err: err}
	}
	if payload, ok := target.(*generation.ImageResponse); ok {
		if payload.Error != nil && payload.Error.Message != "" {
			return errors.New(provider.PayloadErrorMessage(payload.Error.Message))
		}
		if payload.Code != nil && *payload.Code != 0 {
			return errors.New(provider.PayloadErrorMessage(payload.Msg))
		}
	}
	if payload, ok := target.(*map[string]interface{}); ok {
		if _, rawMessage, failed := provider.PayloadBusinessFailure(*payload); failed {
			return generation.NewPayloadError(rawMessage, provider.PayloadErrorMessage(rawMessage))
		}
		if errValue, ok := (*payload)["error"].(map[string]interface{}); ok && generation.StringField(errValue, "message") != "" {
			rawMessage := generation.StringField(errValue, "message")
			return generation.NewPayloadError(rawMessage, provider.PayloadErrorMessage(rawMessage))
		}
	}
	return nil
}
