// Model-selection contract: the opaque selectionId handle and the field rules
// that both the Agent media tools and other callers advertise. The handle only
// proves which channel-model record was chosen; price, capability, permission
// and budget are re-checked when the task is submitted.
package logicalmodel

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"

	"yingce/backend/internal/kernel"
)

// SelectionClaimVersion is the handle content version. Older versions cannot
// prove which record was selected and must be re-queried.
const SelectionClaimVersion = 2

const selectionSignatureDomain = "cloud-agent-selection"

// SelectionClaims is the signed payload of a selectionId. Only the record
// identity is bound; channel and model key are resolved from the record at use
// time.
type SelectionClaims struct {
	Version        int    `json:"v"`
	UserID         string `json:"u"`
	ChannelModelID string `json:"m"`
}

// SelectionTokenProblem classifies why a selectionId was rejected. Callers
// translate it to their own error contract without re-parsing messages.
type SelectionTokenProblem string

const (
	SelectionTokenMalformed     SelectionTokenProblem = "malformed"
	SelectionTokenSignature     SelectionTokenProblem = "signature"
	SelectionTokenPayload       SelectionTokenProblem = "payload"
	SelectionTokenVersion       SelectionTokenProblem = "version"
	SelectionTokenUser          SelectionTokenProblem = "user"
	SelectionTokenMissingRecord SelectionTokenProblem = "missing_record"
)

// SelectionTokenError carries a model-readable explanation with the problem.
type SelectionTokenError struct {
	Problem SelectionTokenProblem
	Message string
}

func (e *SelectionTokenError) Error() string { return e.Message }

func selectionTokenError(problem SelectionTokenProblem, message string) error {
	return &SelectionTokenError{Problem: problem, Message: message}
}

// SignSelectionPayload signs a claim payload with the service settings key.
func SignSelectionPayload(payload string, key []byte) string {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(selectionSignatureDomain + "\n" + payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// IssueSelectionToken encodes and signs one selection handle.
func IssueSelectionToken(userID, channelModelID string, key []byte) (string, error) {
	if strings.TrimSpace(userID) == "" {
		return "", kernel.BadAuthRequest("模型选择句柄缺少用户身份")
	}
	channelModelID = strings.TrimSpace(channelModelID)
	if channelModelID == "" {
		return "", kernel.BadAuthRequest("模型选择句柄缺少渠道模型记录身份")
	}
	claims, err := json.Marshal(SelectionClaims{Version: SelectionClaimVersion, UserID: strings.TrimSpace(userID), ChannelModelID: channelModelID})
	if err != nil {
		return "", err
	}
	payload := base64.RawURLEncoding.EncodeToString(claims)
	return payload + "." + SignSelectionPayload(payload, key), nil
}

// DecodeSelectionToken verifies and decodes a handle for the current user.
func DecodeSelectionToken(token, userID string, key []byte) (SelectionClaims, error) {
	payload, signature, ok := strings.Cut(strings.TrimSpace(token), ".")
	if !ok || payload == "" || signature == "" {
		return SelectionClaims{}, selectionTokenError(SelectionTokenMalformed, "selectionId 格式无效：请原样复制 model_list 返回的 selectionId；若句柄来自旧版本，请重新查询")
	}
	if !hmac.Equal([]byte(SignSelectionPayload(payload, key)), []byte(signature)) {
		return SelectionClaims{}, selectionTokenError(SelectionTokenSignature, "selectionId 校验失败（被改写或不是本服务签发）：请重新调用 model_list 取新的 selectionId")
	}
	raw, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return SelectionClaims{}, selectionTokenError(SelectionTokenPayload, "selectionId 内容无法解析：请重新调用 model_list")
	}
	var claims SelectionClaims
	if err := json.Unmarshal(raw, &claims); err != nil {
		return SelectionClaims{}, selectionTokenError(SelectionTokenPayload, "selectionId 内容无法解析：请重新调用 model_list")
	}
	if claims.Version != SelectionClaimVersion {
		return SelectionClaims{}, selectionTokenError(SelectionTokenVersion, "selectionId 来自旧版模型合同，无法确认选择的是哪一条渠道模型记录；请重新调用 model_list")
	}
	if strings.TrimSpace(claims.UserID) != strings.TrimSpace(userID) {
		return SelectionClaims{}, selectionTokenError(SelectionTokenUser, "selectionId 不属于当前用户：请用本账号重新调用 model_list")
	}
	if strings.TrimSpace(claims.ChannelModelID) == "" {
		return SelectionClaims{}, selectionTokenError(SelectionTokenMissingRecord, "selectionId 缺少渠道模型记录身份：请重新调用 model_list")
	}
	return claims, nil
}

// selectionFields are the only fields that may carry a model choice.
var selectionFields = []string{"selectionId", "logicalModelId", "channelId", "channelModelKey"}

// SelectionProvided reports whether the raw tool arguments contain any
// model-selection field at all, including an explicit empty/null one.
func SelectionProvided(raw string) bool {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &fields); err != nil || fields == nil {
		return true
	}
	for _, field := range selectionFields {
		if _, ok := fields[field]; ok {
			return true
		}
	}
	return false
}

// SplitChannelModel parses the persisted "channel::modelKey" project default.
func SplitChannelModel(value string) (string, string, bool) {
	channelID, channelModelKey, ok := strings.Cut(strings.TrimSpace(value), "::")
	channelID, channelModelKey = strings.TrimSpace(channelID), strings.TrimSpace(channelModelKey)
	return channelID, channelModelKey, ok && channelID != "" && channelModelKey != ""
}

// ModeLabel is the user-facing generation mode name used in model errors.
func ModeLabel(mode string) string {
	if mode == "video" {
		return "视频"
	}
	return "图片"
}

// FirstLegacySelectionField returns the first legacy field explicitly set in
// the raw arguments. null and empty strings do not count as a selection.
func FirstLegacySelectionField(raw string) string {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &fields); err != nil {
		return ""
	}
	for _, field := range []string{"logicalModelId", "channelId", "channelModelKey"} {
		value, exists := fields[field]
		if !exists {
			continue
		}
		var text *string
		if err := json.Unmarshal(value, &text); err == nil && text != nil && strings.TrimSpace(*text) != "" {
			return field
		}
	}
	return ""
}

// FirstLegacySelectionFieldIn is the decoded-map variant used by callers whose
// arguments are already normalized.
func FirstLegacySelectionFieldIn(fields map[string]any) string {
	for _, field := range []string{"logicalModelId", "channelId", "channelModelKey"} {
		if value := strings.TrimSpace(selectionValue(fields[field])); value != "" {
			return field
		}
	}
	return ""
}

func selectionValue(value any) string {
	if value == nil {
		return ""
	}
	text := strings.TrimSpace(fmt.Sprint(value))
	if text == "<nil>" {
		return ""
	}
	return text
}

// SelectionFieldIssue is a field-level argument error the model can correct.
type SelectionFieldIssue struct {
	Field   string
	Reason  string
	Message string
}

func (e *SelectionFieldIssue) Error() string { return e.Message }

// ValidateSelectionFields checks presence and JSON type of each raw
// model-selection field before the decoded selection is interpreted. Go's JSON
// decoder accepts null for string fields; the tool contract does not.
func ValidateSelectionFields(raw string) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &fields); err != nil {
		return err
	}
	if value, exists := fields["selectionId"]; exists {
		var text *string
		if err := json.Unmarshal(value, &text); err != nil || text == nil {
			return &SelectionFieldIssue{Field: "selectionId", Reason: "type_mismatch", Message: "selectionId 必须是字符串，不能为 null"}
		}
	}
	for _, field := range selectionFields {
		value, exists := fields[field]
		if !exists {
			continue
		}
		var text *string
		if err := json.Unmarshal(value, &text); err != nil || text == nil {
			return &SelectionFieldIssue{Field: field, Reason: "type_mismatch", Message: "模型选择字段必须是字符串，不能为 null"}
		}
		if *text != "" && strings.TrimSpace(*text) == "" {
			return &SelectionFieldIssue{Field: field, Reason: "invalid_value", Message: "模型选择字段不能仅包含空白字符"}
		}
	}
	return nil
}
