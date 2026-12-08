package app

import (
	_ "embed"
	"encoding/json"
	"errors"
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
