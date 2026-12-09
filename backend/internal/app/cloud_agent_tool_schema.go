package app

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"

	agenttool "yingce/backend/internal/agent/tool"
)

//go:embed agent-tool-descriptions.md
var cloudAgentToolMarkdown string

var cloudAgentToolTextOnce sync.Once
var cloudAgentToolTextCatalog *agenttool.TextCatalog

// 本地 JSON Schema 预检的实现在 internal/agent/tool；app 只把字段级错误翻译成
// 模型/界面认识的 cloudAgentFieldArgumentError，并保留 ops 项里的节点样式提示。
// 业务校验（节点是否存在、快照是否过期、额度与权限）仍在各工具自己负责。

// cloudAgentStrictArgumentObjectError 拒绝把非对象参数当成可执行调用。
func cloudAgentStrictArgumentObjectError(raw string) error {
	return cloudAgentToolFieldError(agenttool.ValidateArgumentObject(raw))
}

// validateCloudAgentToolArguments 校验一次工具调用的参数。
func validateCloudAgentToolArguments(parameters map[string]any, raw string) error {
	schema, err := json.Marshal(parameters)
	if err != nil {
		return cloudAgentFieldError("arguments", "schema_error", "工具参数 schema 无法序列化，本次调用未执行")
	}
	return cloudAgentToolFieldError(agenttool.ValidateArguments(schema, raw))
}

// validateCloudAgentSchemaValue 按 schema 校验一个值；field 是给人看的路径。
func validateCloudAgentSchemaValue(field string, schema map[string]any, value any, depth int) error {
	raw, err := json.Marshal(schema)
	if err != nil {
		return cloudAgentFieldError("arguments", "schema_error", "工具参数 schema 无法序列化，本次调用未执行")
	}
	return cloudAgentToolFieldError(agenttool.ValidateValue(field, raw, value, depth))
}

// cloudAgentToolFieldError 把通用字段错误翻译成 app 的错误类型。ops 项里直接
// 写尺寸/样式字段时给出节点样式提示，其余字段原样保留 Field/Issue。
func cloudAgentToolFieldError(err error) error {
	if err == nil {
		return nil
	}
	var fieldErr *agenttool.FieldError
	if !errors.As(err, &fieldErr) {
		return err
	}
	if fieldErr.Issue == "unknown_field" && strings.HasPrefix(fieldErr.Field, "ops[") {
		if path, name, ok := splitCloudAgentToolField(fieldErr.Field); ok && cloudAgentNodeStyleField(name) {
			return cloudAgentNodeStyleError(path, name)
		}
	}
	return cloudAgentFieldError(fieldErr.Field, fieldErr.Issue, fieldErr.Message)
}

func splitCloudAgentToolField(field string) (string, string, bool) {
	index := strings.LastIndex(field, ".")
	if index < 0 || index == len(field)-1 {
		return "", "", false
	}
	return field[:index], field[index+1:], true
}

func cloudAgentSchemaStrings(value any) []string { return agenttool.SchemaStrings(value) }

func cloudAgentSchemaNumber(value any) (float64, bool) { return agenttool.SchemaNumber(value) }

func cloudAgentSchemaPath(parent, name string) string { return agenttool.SchemaPath(parent, name) }

func cloudAgentSchemaBranchList(raw any) []map[string]any {
	if branches, ok := raw.([]map[string]any); ok && len(branches) > 0 {
		return branches
	}
	generic, ok := raw.([]any)
	if !ok {
		return nil
	}
	branches := []map[string]any{}
	for _, item := range generic {
		if branch, ok := item.(map[string]any); ok {
			branches = append(branches, branch)
		}
	}
	return branches
}

func cloudAgentSchemaBranchDiscriminated(branch, object map[string]any) bool {
	encodedBranch, err := json.Marshal(branch)
	if err != nil {
		return false
	}
	encodedObject, err := json.Marshal(object)
	if err != nil {
		return false
	}
	return agenttool.SchemaBranchDiscriminated(encodedBranch, encodedObject)
}

// 工具描述正文属于平台工具合同，留在 app；解析规则在 internal/agent/tool。
func cloudAgentToolText(key string) string {
	cloudAgentToolTextOnce.Do(func() {
		cloudAgentToolTextCatalog = agenttool.NewTextCatalog(cloudAgentToolMarkdown)
	})
	return cloudAgentToolTextCatalog.Text(key)
}

func parseCloudAgentToolText(markdown string) map[string]string {
	return agenttool.ParseText(markdown)
}

// Only explicitly classified input errors may be repaired by the model;
// authorization and unsupported mutations still fail before any write/approval.
type cloudAgentArgumentError struct{ error }

func (e *cloudAgentArgumentError) Unwrap() error { return e.error }

type cloudAgentFieldArgumentError struct {
	error
	Field string
	Issue string
}

func (e *cloudAgentFieldArgumentError) Unwrap() error { return e.error }

func cloudAgentFieldError(field, issue, message string) error {
	return &cloudAgentFieldArgumentError{
		error: &cloudAgentArgumentError{BadAuthRequest(message)}, Field: field, Issue: issue,
	}
}

// Decode operations individually so feedback identifies the failing array item.
// Only field names declared by our structs are echoed; arbitrary keys/values
// supplied by a model are never used as diagnostics.
func decodeCloudAgentCanvasArgs(raw string) (agentCanvasArgs, error) {
	var envelope struct {
		Ops []json.RawMessage `json:"ops"`
	}
	args := agentCanvasArgs{}
	if err := agenttool.DecodeJSONObject(raw, &envelope); err != nil {
		return args, cloudAgentJSONArgumentError(err)
	}
	if len(envelope.Ops) < 1 || len(envelope.Ops) > 20 {
		return args, cloudAgentFieldError("ops", "item_count", "画布参数 ops 必须包含1到20项操作")
	}
	ops := make([]agentCanvasOp, 0, len(envelope.Ops))
	for i, rawOp := range envelope.Ops {
		path := fmt.Sprintf("ops[%d]", i)
		var op agentCanvasOp
		if err := agenttool.DecodeJSONObject(string(rawOp), &op); err != nil {
			field, issue := path, "invalid_value"
			name := ""
			var typeErr *json.UnmarshalTypeError
			if errors.As(err, &typeErr) {
				issue = "type_mismatch"
				name = typeErr.Field
			} else if strings.HasPrefix(err.Error(), "json: unknown field ") {
				issue = "unexpected_field"
				name = strings.Trim(strings.TrimPrefix(err.Error(), "json: unknown field "), "\"")
				if cloudAgentNodeStyleField(name) {
					return args, cloudAgentNodeStyleError(path, name)
				}
			}
		knownField:
			for _, typ := range []reflect.Type{reflect.TypeOf(agentCanvasArgs{}), reflect.TypeOf(agentCanvasOp{})} {
				for j := 0; j < typ.NumField(); j++ {
					if strings.Split(typ.Field(j).Tag.Get("json"), ",")[0] == name {
						field += "." + name
						break knownField
					}
				}
			}
			return args, cloudAgentFieldError(field, issue, fmt.Sprintf("画布参数 %s 无效：%s", field, cloudAgentSafeToolError(cloudAgentJSONArgumentError(err))))
		}
		ops = append(ops, op)
	}
	for i, op := range ops {
		path := fmt.Sprintf("ops[%d]", i)
		// 连线端点与端口字段已从 canvas_apply_ops 合同删除。struct 里保留这些字段只为识别旧
		// 载荷：旧边操作由 validateCloudAgentReferenceOperations 统一判成
		// connection_ops_disabled（提示模型改用引用字段，而不是"缺 fromNodeId"），其他操作
		// 携带这些字段一律按不支持的字段拒绝，不能静默忽略模型输入。
		legacyConnection := cloudAgentConnectionOperationDisabled(op.Type)
		var rawFields map[string]json.RawMessage
		if json.Unmarshal(envelope.Ops[i], &rawFields) == nil {
			for _, key := range []string{"fromHandleId", "toHandleId"} {
				value, exists := rawFields[key]
				if !exists {
					continue
				}
				var handle *string
				if json.Unmarshal(value, &handle) != nil || handle == nil {
					return args, cloudAgentFieldError(path+"."+key, "type_mismatch", "handle 必须是字符串")
				}
				if legacyConnection {
					continue
				}
				return args, cloudAgentFieldError(path+"."+key, "unexpected_field", fmt.Sprintf("画布参数 %s.%s 不再属于 canvas_apply_ops：端口由服务端按引用字段派生", path, key))
			}
			if !legacyConnection {
				for _, key := range []string{"fromNodeId", "toNodeId"} {
					if _, exists := rawFields[key]; exists {
						return args, cloudAgentFieldError(path+"."+key, "unexpected_field", fmt.Sprintf("画布参数 %s.%s 不再属于 canvas_apply_ops：引用请写入 generationSpec.referenceBindings、metadata.inputBindings 或分镜行 assetBindings", path, key))
					}
				}
			}
		}
		required := ""
		switch {
		case op.Type == "":
			required = "type"
		case op.ID == "":
			required = "id"
		case op.Type == "add_node" && op.NodeType == "":
			required = "nodeType"
		case op.Type == "update_node" && len(op.Patch) == 0:
			required = "patch"
		case op.Type == "duplicate_node" && op.SourceNodeID == "":
			required = "sourceNodeId"
		case op.Type == "replace_text" && op.Match == "":
			required = "match"
		case op.Type == "reorder_nodes" && len(op.NodeIDs) == 0:
			required = "nodeIds"
		case op.Type == "reorder_rows" && len(op.RowIDs) == 0:
			required = "rowIds"
		case op.Type == "use_media_version" && op.VersionID == "":
			required = "versionId"
		case op.Type == "extract_media_version" && op.VersionID == "":
			required = "versionId"
		case op.Type == "extract_media_version" && op.NodeID == "":
			required = "nodeId"
		}
		if required != "" {
			field := path + "." + required
			return args, cloudAgentFieldError(field, "required", fmt.Sprintf("画布参数 %s 不能为空", field))
		}
		args.Ops = append(args.Ops, op)
	}
	return args, nil
}

// Report the failure category without echoing model-controlled keys or values.
// The runtime attaches compact hints from the advertised contract.
func cloudAgentJSONArgumentError(err error) error {
	message := "工具参数 JSON 格式无效，请按参数规范修正后重试"
	var typeErr *json.UnmarshalTypeError
	switch {
	case errors.Is(err, agenttool.ErrJSONSingleObject):
		message = "工具参数必须是单个 JSON 对象，不能是字符串、数组、null 或多个对象；无参数时传 {}"
	case errors.As(err, &typeErr):
		message = "工具参数字段类型不匹配，请按参数规范使用整数、字符串或数组，不要把数字或数组写成字符串"
	case strings.HasPrefix(err.Error(), "json: unknown field "):
		message = "工具参数含有不支持的字段，请移除参数规范以外的字段后重试"
	}
	return &cloudAgentArgumentError{BadAuthRequest(message)}
}
