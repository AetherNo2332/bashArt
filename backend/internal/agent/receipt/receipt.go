// Package receipt 是 Cloud Agent 工具回执的契约层（L1）。
//
// 它只回答"给模型看什么"：按工具族决定极简回执形态，并把最重的字段信封
// 投影规则收在可委托的注册表里。令牌脱敏与陈旧语义改写提供纯规则，
// app 侧 L2 安全网关负责调用时机、隐藏字段、令牌记账与事件/CLI 同源出口。
//
// 本包保持产品中立：业务包通过 Projector 注册自己的专用投影，而不是让这里
// import 业务类型；字段信封的标记与截断长度也由调用方传入。
package receipt

import (
	"encoding/json"
	"strings"
	"unicode/utf8"
)

// Family 是工具的语义族；族决定成功/失败回执的最小形态。
type Family uint8

const (
	// FamilyUnchanged 保留既有回执：信息获取、过程语义与需要结构化步骤的复合命令。
	FamilyUnchanged Family = iota
	// FamilyWrite 是简单写 CRUD：成功只回 done + 后续必须引用的最小 ID。
	FamilyWrite
	// FamilyCompound 是复合命令：成功保留结构化输出（其中可能含读取结果），
	// 失败附带最小首错步定位锚点。
	FamilyCompound
)

// writeTools 是"副作用确认"型工具。新增写工具时只在这里登记，不再按名单
// 在投影出口补 applied/outcome。
var writeTools = map[string]bool{
	"canvas_apply_ops":        true,
	"canvas_undo":             true,
	"canvas_redo":             true,
	"canvas_bind_asset":       true,
	"canvas_arrange_nodes":    true,
	"canvas_edit_batch_table": true,
	"canvas_create_character": true,
	"canvas_build_board":      true,
	"shortplay_asset":         true,
	"conversation_create":     true,
	"conversation_send":       true,
}

// compoundTools 是同一次调用内串多个原子动作的工具。
var compoundTools = map[string]bool{
	"canvas": true,
}

// Classify 返回工具所属回执族。
func Classify(toolName string) Family {
	if compoundTools[toolName] {
		return FamilyCompound
	}
	if writeTools[toolName] {
		return FamilyWrite
	}
	return FamilyUnchanged
}

// Projector 是把一条结果投影成模型视界的规则。handled=false 表示该规则
// 不认识这条结果，交给下一条规则 / 通用递归。
type Projector func(toolName string, value any) (any, bool)

// Registry 是全部投影规则的委托注册表；新增/调整规则只加改这里。
type Registry struct {
	projectors []Projector
}

// NewRegistry 按顺序装配投影规则。
func NewRegistry(projectors ...Projector) *Registry {
	return &Registry{projectors: projectors}
}

// DefaultRegistry 只装配不依赖业务类型的投影。业务适配器应在此基础上追加
// 自己的 Projector，而不是把业务类型搬进本包。
func DefaultRegistry() *Registry {
	return NewRegistry()
}

// Delegate 只执行委托投影（不套工具族契约），供 L2 网关在脱敏前把
// 强类型回执转成可递归清洗的中性结构。
func (r *Registry) Delegate(toolName string, value any) any {
	if r == nil {
		return value
	}
	for _, projector := range r.projectors {
		if projected, handled := projector(toolName, value); handled {
			return projected
		}
	}
	return value
}

// Project 先走委托投影，再按工具族收口回执形态。
func (r *Registry) Project(toolName string, value any) any {
	if r != nil {
		for _, projector := range r.projectors {
			if projected, handled := projector(toolName, value); handled {
				value = projected
				break
			}
		}
	}
	switch Classify(toolName) {
	case FamilyWrite:
		if errText := ErrorText(value); errText != "" {
			return map[string]any{"err": errText}
		}
		return MinimalDone(value).fields()
	case FamilyCompound:
		return compoundReceipt(value)
	default:
		return value
	}
}

// ErrorText 从回执里取已脱敏的短错误；没有错误返回空串。
func ErrorText(value any) string {
	fields, ok := value.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"err", "message", "error"} {
		text := strings.TrimSpace(stringValue(fields[key]))
		if text == "" {
			continue
		}
		return Truncate(strings.ReplaceAll(strings.ReplaceAll(text, "\r", " "), "\n", " "), 200)
	}
	return ""
}

// WriteDone 是写工具成功后的最小回执：只有后续调用必须引用的 ID 会留下。
type WriteDone struct {
	NodeID       string
	BatchID      string
	TaskID       string
	SessionID    string
	GenerationID string
	NodeIDs      []string
}

// MinimalDone 只保留"已执行"与后续必须引用的最小 ID 白名单。
func MinimalDone(value any) WriteDone {
	done := WriteDone{}
	fields, ok := value.(map[string]any)
	if !ok {
		return done
	}
	ids := []struct {
		key    string
		target *string
	}{
		{"nodeId", &done.NodeID},
		{"batchId", &done.BatchID},
		{"taskId", &done.TaskID},
		{"sessionId", &done.SessionID},
		{"generationId", &done.GenerationID},
	}
	for _, entry := range ids {
		*entry.target = strings.TrimSpace(stringValue(fields[entry.key]))
	}
	for _, key := range []string{"nodeIds", "createdNodeIds"} {
		if nodeIDs := stringSlice(fields[key]); len(nodeIDs) > 0 {
			done.NodeIDs = nodeIDs
			break
		}
	}
	return done
}

// WriteDoneField 是写工具最小回执里的一条 ID 引用。
type WriteDoneField struct {
	Key string
	ID  string
}

// Fields 按模型可见顺序返回非空 ID 引用。
func (d WriteDone) Fields() []WriteDoneField {
	candidates := []WriteDoneField{
		{Key: "nodeId", ID: d.NodeID},
		{Key: "batchId", ID: d.BatchID},
		{Key: "taskId", ID: d.TaskID},
		{Key: "sessionId", ID: d.SessionID},
		{Key: "generationId", ID: d.GenerationID},
	}
	fields := make([]WriteDoneField, 0, len(candidates))
	for _, field := range candidates {
		if field.ID != "" {
			fields = append(fields, field)
		}
	}
	return fields
}

// fields 输出模型回执的 JSON 形态；空值不进入回执。
func (d WriteDone) fields() map[string]any {
	done := map[string]any{"done": true}
	for _, field := range d.Fields() {
		done[field.Key] = field.ID
	}
	if len(d.NodeIDs) > 0 {
		done["nodeIds"] = d.NodeIDs
	}
	return done
}

// compoundReceipt 保留复合命令的成功结构（可能含读取输出），失败补首错步锚点。
func compoundReceipt(value any) any {
	fields, ok := value.(map[string]any)
	if !ok {
		return value
	}
	errText := ErrorText(value)
	if errText == "" {
		return value
	}
	receipt := make(map[string]any, len(fields)+3)
	for key, item := range fields {
		if key == "err" || key == "error" {
			continue
		}
		receipt[key] = item
	}
	receipt["err"] = errText
	if index, step, ok := FirstErrorStep(fields["steps"]); ok {
		receipt["stepIndex"] = index
		if step != "" {
			receipt["step"] = step
		}
	}
	return receipt
}

// FirstErrorStep 在逐步回执里找第一条失败：返回 1 起的步号与短命令原文。
func FirstErrorStep(steps any) (int, string, bool) {
	list, ok := steps.([]any)
	if !ok {
		return 0, "", false
	}
	for index, item := range list {
		fields, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if strings.TrimSpace(stringValue(fields["status"])) != "error" {
			continue
		}
		return index + 1, Truncate(strings.TrimSpace(stringValue(fields["command"])), 120), true
	}
	return 0, "", false
}

// FieldEnvelope 描述 output 末尾的内部字段信封：标记行与单个默认字段值的
// 截断长度由业务适配器提供，回执层只负责拆分。
type FieldEnvelope struct {
	Marker   string
	MaxRunes int
}

// FieldProjection 是一条 output 拆分后的模型视界：正文与两份字段清单。
type FieldProjection struct {
	Output   string
	Written  []string
	Defaults []string
}

// ProjectFields 剥掉 output 里的内部字段信封，返回面向模型的首行与两份清单。
func ProjectFields(output string, envelope FieldEnvelope) FieldProjection {
	projected := FieldProjection{}
	if envelope.Marker == "" {
		projected.Output = strings.TrimSpace(output)
		return projected
	}
	var written, defaults []string
	kept := make([]string, 0, 1)
	for _, line := range strings.Split(output, "\n") {
		if !strings.HasPrefix(line, envelope.Marker) {
			kept = append(kept, line)
			continue
		}
		fields := decodeFieldEnvelope(strings.TrimPrefix(line, envelope.Marker))
		for _, field := range fields {
			name := strings.TrimSpace(field.Name)
			if name == "" || name == "title" || strings.HasPrefix(name, "title.") || strings.Contains(name, "=") {
				continue
			}
			if field.Explicit {
				written = append(written, name)
				continue
			}
			value := strings.TrimSpace(strings.ReplaceAll(field.Value, "\r", ""))
			value = strings.ReplaceAll(value, "\n", " / ")
			if value == "" {
				continue
			}
			defaults = append(defaults, name+"="+Truncate(value, envelope.MaxRunes))
		}
	}
	projected.Output = strings.TrimSpace(strings.Join(kept, "\n"))
	projected.Written = written
	projected.Defaults = defaults
	return projected
}

// HasEnvelope 递归报告值里是否带字段信封标记。
func HasEnvelope(value any, marker string) bool {
	if marker == "" {
		return false
	}
	switch typed := value.(type) {
	case string:
		return strings.Contains(typed, marker)
	case map[string]any:
		for _, item := range typed {
			if HasEnvelope(item, marker) {
				return true
			}
		}
	case []any:
		for _, item := range typed {
			if HasEnvelope(item, marker) {
				return true
			}
		}
	}
	return false
}

// Truncate 按 rune 截断并追加省略号；limit<=0 表示不截断。
func Truncate(text string, limit int) string {
	if limit <= 0 || utf8.RuneCountInString(text) <= limit {
		return text
	}
	return string([]rune(text)[:limit]) + "..."
}

type newFieldEntry struct {
	Name     string `json:"name"`
	Value    string `json:"value,omitempty"`
	Explicit bool   `json:"explicit,omitempty"`
}

type newFieldEnvelope struct {
	Fields []newFieldEntry `json:"fields"`
}

func decodeFieldEnvelope(raw string) []newFieldEntry {
	envelope := newFieldEnvelope{}
	if err := json.Unmarshal([]byte(raw), &envelope); err != nil {
		return nil
	}
	return envelope.Fields
}

func stringValue(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	return ""
}

func stringSlice(value any) []string {
	switch typed := value.(type) {
	case []string:
		return append([]string{}, typed...)
	case []any:
		out := make([]string, 0, len(typed))
		for _, item := range typed {
			if text := strings.TrimSpace(stringValue(item)); text != "" {
				out = append(out, text)
			}
		}
		return out
	default:
		return nil
	}
}
