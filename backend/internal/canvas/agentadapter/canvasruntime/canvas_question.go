package canvasruntime

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	agenttool "yingce/backend/internal/agent/tool"
)

type cloudAgentPlanItem struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Status string `json:"status"`
}

func cloudAgentPendingPlanItems(plan []cloudAgentPlanItem) []string {
	pending := make([]string, 0, len(plan))
	for _, item := range plan {
		if item.Status != "done" {
			pending = append(pending, item.Title)
		}
	}
	return pending
}

const cloudAgentPlanBlockMarker = "\n\n## 本轮待办清单\n\n"

func cloudAgentPlanApprovalPreview(call cloudAgentCall) (cloudAgentApprovalPreview, bool) {
	var args struct {
		Items []cloudAgentPlanItem `json:"items"`
	}
	if err := agenttool.DecodeJSONObject(call.Function.Arguments, &args); err != nil {
		return cloudAgentApprovalPreview{}, false
	}
	items := make([]cloudAgentApprovalPreviewItem, 0, len(args.Items))
	for _, entry := range args.Items {
		title := strings.TrimSpace(entry.Title)
		if title == "" {
			continue
		}
		items = append(items, cloudAgentApprovalPreviewItem{Operation: "plan_step", Summary: truncateRunes(title, 240)})
	}
	if len(items) < 2 {
		return cloudAgentApprovalPreview{}, false
	}
	return cloudAgentApprovalPreview{
		Kind:        "plan",
		Title:       "确认执行计划",
		Description: fmt.Sprintf("Agent 把这轮任务拆成 %d 步。确认后才会开始执行；暂不执行则会让它改用别的做法。", len(items)),
		Items:       items,
	}, true
}

type cloudAgentAskUserFieldOption struct {
	Label       string `json:"label"`
	Detail      string `json:"detail"`
	Recommended bool   `json:"recommended"`
}

type cloudAgentAskUserField struct {
	ID          string                         `json:"id"`
	Title       string                         `json:"title"`
	Type        string                         `json:"type"`
	Required    bool                           `json:"required"`
	AllowCustom bool                           `json:"allowCustom"`
	Section     string                         `json:"section"`
	Default     json.RawMessage                `json:"defaultValue"`
	Placeholder string                         `json:"placeholder"`
	Options     []cloudAgentAskUserFieldOption `json:"options"`
}

func cloudAgentAskUser(call cloudAgentCall) (any, error) {
	var args struct {
		Question string `json:"question"`
		Options  []struct {
			Label  string `json:"label"`
			Detail string `json:"detail"`
		} `json:"options"`
		Fields              []cloudAgentAskUserField `json:"fields"`
		AllowFreeform       *bool                    `json:"allowFreeform"`
		Round               int                      `json:"round"`
		MaxRounds           int                      `json:"maxRounds"`
		PreviousQuestionIDs []string                 `json:"previousQuestionIds"`
		RecordDecision      bool                     `json:"recordDecision"`
	}
	if err := agenttool.DecodeJSONObject(call.Function.Arguments, &args); err != nil {
		return nil, BadAuthRequest("工具参数必须是只含支持字段的JSON对象")
	}
	question := strings.TrimSpace(args.Question)
	if question == "" {
		return nil, BadAuthRequest("ask_user 必须给出 question：把要用户拍板的那一个问题一句话写清")
	}
	options := make([]map[string]any, 0, len(args.Options))
	for _, option := range args.Options {
		label := strings.TrimSpace(option.Label)
		if label == "" {
			continue
		}
		entry := map[string]any{"label": truncateRunes(label, 120)}
		if detail := strings.TrimSpace(option.Detail); detail != "" {
			entry["detail"] = truncateRunes(detail, 240)
		}
		options = append(options, entry)
	}
	if len(options) > cloudAgentAskUserMaxOptions {
		options = options[:cloudAgentAskUserMaxOptions]
	}
	fields, err := cloudAgentAskUserFields(args.Fields)
	if err != nil {
		return nil, err
	}
	if len(fields) == 0 && len(options) < cloudAgentAskUserMinOptions {
		return nil, BadAuthRequest("ask_user 至少要给 2 个候选项，或给至少 1 个 field 组成表单；若你自己能定，直接做完继续，不要问")
	}
	allowFreeform := true
	if args.AllowFreeform != nil {
		allowFreeform = *args.AllowFreeform
	}

	fingerprint := cloudAgentAskUserFingerprint(options, fields)
	questionID := cloudAgentAskUserQuestionID(fingerprint)
	currentRound := args.Round
	if currentRound < 1 {
		currentRound = 1
	}
	maxRounds := args.MaxRounds
	if maxRounds < 1 || maxRounds > cloudAgentAskUserMaxRounds {
		maxRounds = cloudAgentAskUserMaxRounds
	}
	duplicate := slices.Contains(args.PreviousQuestionIDs, questionID)

	payload := map[string]any{
		"phase":         "question",
		"kind":          "choice",
		"question":      truncateRunes(question, 400),
		"options":       options,
		"questionId":    questionID,
		"round":         currentRound,
		"maxRounds":     maxRounds,
		"allowFreeform": allowFreeform,
	}
	if len(fields) > 0 {
		payload["kind"] = "form"
		payload["fields"] = fields
		if args.RecordDecision {
			payload["recordDecision"] = true
		}
	}
	if duplicate || currentRound > maxRounds {
		payload["phase"] = "defaulted"
		payload["defaulted"] = true
		payload["reason"] = "repeated_confirmation_point"
		if currentRound > maxRounds {
			payload["reason"] = "confirmation_round_limit"
		}
		payload["text"] = "确认次数已达到上限或确认点已重复。请使用安全默认方案继续，不要再次询问；最终回复中列出采用的默认假设。"
		return payload, nil
	}
	return payload, nil
}

func cloudAgentAskUserFields(fields []cloudAgentAskUserField) ([]map[string]any, error) {
	if len(fields) > cloudAgentAskUserMaxFields {
		return nil, cloudAgentFieldError("fields", "item_count", fmt.Sprintf("表单字段最多 %d 个，请合并相关项", cloudAgentAskUserMaxFields))
	}
	result := make([]map[string]any, 0, len(fields))
	seen := map[string]bool{}
	for _, field := range fields {
		if len(field.Options) > cloudAgentAskUserMaxFieldOptions {
			return nil, cloudAgentFieldError("fields.options", "item_count", fmt.Sprintf("单个字段的候选项最多 %d 个", cloudAgentAskUserMaxFieldOptions))
		}
		id, title := strings.TrimSpace(field.ID), strings.TrimSpace(field.Title)
		if id == "" || title == "" {
			return nil, cloudAgentFieldError("fields", "required", "每个字段必须有非空 id 和 title")
		}
		if validateCloudAgentID(id, "字段 ID", 80) != nil || seen[id] {
			return nil, cloudAgentFieldError("fields.id", "invalid_value", "字段 id 必须合法且不能重复")
		}
		seen[id] = true
		typ := strings.ToLower(strings.TrimSpace(field.Type))
		if !slices.Contains([]string{"segmented", "single_select", "multi_select", "textarea", "text"}, typ) {
			return nil, cloudAgentFieldError("fields.type", "invalid_value", "字段 type 只能是 segmented、single_select、multi_select、textarea 或 text")
		}
		entry := map[string]any{
			"id":          truncateRunes(id, 80),
			"title":       truncateRunes(title, 80),
			"type":        typ,
			"required":    field.Required,
			"allowCustom": field.AllowCustom,
		}
		if section := strings.TrimSpace(field.Section); section != "" {
			entry["section"] = truncateRunes(section, 40)
		}
		defaultValue, err := cloudAgentAskUserFieldDefault(field.Default)
		if err != nil {
			return nil, err
		}
		if defaultValue != nil {
			entry["defaultValue"] = defaultValue
		}
		if placeholder := strings.TrimSpace(field.Placeholder); placeholder != "" {
			entry["placeholder"] = truncateRunes(placeholder, 200)
		}
		options, labels, err := cloudAgentAskUserFieldOptions(field)
		if err != nil {
			return nil, err
		}
		if len(options) > 0 {
			entry["options"] = options
		}
		if err := cloudAgentAskUserValidateChoice(entry, field, typ, options, labels); err != nil {
			return nil, err
		}
		result = append(result, entry)
	}
	return result, nil
}

func cloudAgentAskUserFieldDefault(raw json.RawMessage) (any, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var value any
	if json.Unmarshal(raw, &value) != nil {
		return nil, cloudAgentFieldError("fields.defaultValue", "invalid_type", "默认值必须为字符串或字符串数组")
	}
	switch typed := value.(type) {
	case nil:
		return nil, nil
	case string:
		if len([]rune(typed)) > 200 {
			return nil, cloudAgentFieldError("fields.defaultValue", "invalid_value", "默认值不能超过 200 字")
		}
		return typed, nil
	case []any:
		values := make([]string, 0, len(typed))
		for _, item := range typed {
			text, ok := item.(string)
			if !ok || len([]rune(text)) > 200 {
				return nil, cloudAgentFieldError("fields.defaultValue", "invalid_type", "默认值数组只能包含不超过 200 字的字符串")
			}
			values = append(values, text)
		}
		return values, nil
	default:
		return nil, cloudAgentFieldError("fields.defaultValue", "invalid_type", "默认值必须为字符串或字符串数组")
	}
}

func cloudAgentAskUserFingerprint(options []map[string]any, fields []map[string]any) string {
	if len(fields) > 0 {
		// Field choices, requiredness and defaults all define the answer
		// contract. A changed contract must not reuse an old question ID.
		return creationHash(map[string]any{"options": options, "fields": fields})
	}
	parts := make([]string, 0, len(options)+len(fields))
	for _, option := range options {
		label := strings.ToLower(strings.Join(strings.Fields(stringValue(option["label"])), " "))
		detail := strings.ToLower(strings.Join(strings.Fields(stringValue(option["detail"])), " "))
		parts = append(parts, "option\x00"+label+"\x00"+detail)
	}
	for _, field := range fields {
		id := strings.ToLower(strings.Join(strings.Fields(stringValue(field["id"])), " "))
		typ := strings.ToLower(strings.Join(strings.Fields(stringValue(field["type"])), " "))
		parts = append(parts, "field\x00"+id+"\x00"+typ+"\x00"+stringValue(field["defaultValue"]))
	}
	sort.Strings(parts)
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:])
}

func cloudAgentAskUserQuestionID(fingerprint string) string {
	if len(fingerprint) < 24 {
		return fingerprint
	}
	return "q-" + fingerprint[:24]
}

func cloudAgentAskUserFieldOptions(field cloudAgentAskUserField) ([]map[string]any, map[string]bool, error) {
	options := make([]map[string]any, 0, len(field.Options))
	labels := map[string]bool{}
	for _, choice := range field.Options {
		label := strings.TrimSpace(choice.Label)
		if label == "" || len([]rune(label)) > 100 || labels[label] {
			return nil, nil, cloudAgentFieldError("fields.options", "invalid_value", "候选项 label 必须非空、不超过 100 字且不能重复")
		}
		labels[label] = true
		option := map[string]any{"label": truncateRunes(label, 100), "recommended": choice.Recommended}
		if detail := strings.TrimSpace(choice.Detail); detail != "" {
			option["detail"] = truncateRunes(detail, 180)
		}
		options = append(options, option)
	}
	return options, labels, nil
}

func cloudAgentAskUserValidateFieldDefault(entry map[string]any, typ string, choiceField, allowCustom bool, labels map[string]bool) error {
	if value, exists := entry["defaultValue"]; exists {
		values := []string{}
		switch v := value.(type) {
		case string:
			if typ == "multi_select" {
				entry["defaultValue"] = []string{v}
			}
			values = append(values, v)
		case []string:
			if typ != "multi_select" {
				return cloudAgentFieldError("fields.defaultValue", "invalid_type", "只有 multi_select 的默认值可以是数组")
			}
			values = v
		}
		selected := map[string]bool{}
		for _, v := range values {
			if selected[v] || (choiceField && !allowCustom && !labels[v]) {
				return cloudAgentFieldError("fields.defaultValue", "invalid_value", "默认值不能重复，且必须属于候选项或允许自定义")
			}
			selected[v] = true
		}
	}
	return nil
}

func cloudAgentAskUserValidateChoice(entry map[string]any, field cloudAgentAskUserField, typ string, options []map[string]any, labels map[string]bool) error {
	choiceField := typ == "segmented" || typ == "single_select" || typ == "multi_select"
	if choiceField && len(options) == 0 {
		return cloudAgentFieldError("fields.options", "required", "选择字段至少需要一个候选项")
	}
	if !choiceField && (len(options) > 0 || field.AllowCustom) {
		return cloudAgentFieldError("fields.options", "invalid_value", "文本字段不接受 options 或 allowCustom")
	}
	if err := cloudAgentAskUserValidateFieldDefault(entry, typ, choiceField, field.AllowCustom, labels); err != nil {
		return err
	}
	return nil
}

const cloudAgentAskUserMinOptions = 2
const cloudAgentAskUserMaxRounds = 2

type PlanItem = cloudAgentPlanItem
type AskUserField = cloudAgentAskUserField
type AskUserFieldOption = cloudAgentAskUserFieldOption
type PlanUpdate struct {
	Items         []PlanItem `json:"items"`
	PendingTitles []string   `json:"pendingTitles"`
}

func ParsePlanUpdate(call Call) (PlanUpdate, error) {
	var args struct {
		Items []cloudAgentPlanItem `json:"items"`
	}
	if err := agenttool.DecodeJSONObject(call.Function.Arguments, &args); err != nil {
		return PlanUpdate{}, BadAuthRequest("工具参数必须是只含支持字段的JSON对象")
	}
	if len(args.Items) > 20 {
		return PlanUpdate{}, BadAuthRequest("待办清单最多 20 项")
	}
	seen := map[string]bool{}
	for i := range args.Items {
		args.Items[i].ID = strings.TrimSpace(args.Items[i].ID)
		args.Items[i].Title = strings.TrimSpace(args.Items[i].Title)
		if args.Items[i].ID == "" || args.Items[i].Title == "" {
			return PlanUpdate{}, BadAuthRequest("待办的 id 和 title 不能为空")
		}
		if seen[args.Items[i].ID] {
			return PlanUpdate{}, BadAuthRequest("待办 id 重复：" + args.Items[i].ID)
		}
		seen[args.Items[i].ID] = true
		switch args.Items[i].Status {
		case "pending", "doing", "done":
		default:
			args.Items[i].Status = "pending"
		}
	}

	return PlanUpdate{Items: args.Items, PendingTitles: cloudAgentPendingPlanItems(args.Items)}, nil
}
