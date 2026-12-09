package canvasruntime

import (
	"encoding/json"
	"fmt"
	"strings"

	storyboardagent "yingce/backend/internal/canvas/agentadapter/storyboard"
	"yingce/backend/internal/model"
)

// cloudAgentToolCompiler builds the ordered tool list. Tool order is part of the
// contract (schema artifact and prompt-cache prefix), so groups are added in a
// fixed sequence by compileCloudAgentTools.
type cloudAgentToolCompiler struct {
	tools   []map[string]any
	schemas SchemaHost
}

// Registered schemas are program-owned JSON. An invalid host contract must
// stop catalog construction instead of silently exposing a partial schema.
func decodeToolSchema[T any](raw json.RawMessage) T {
	var schema T
	if !json.Valid(raw) || strings.TrimSpace(string(raw)) == "null" {
		panic("registered agent schema must contain a JSON object or array")
	}
	if err := json.Unmarshal(raw, &schema); err != nil {
		panic(fmt.Errorf("decode registered agent schema: %w", err))
	}
	switch value := any(schema).(type) {
	case map[string]any:
		normalizeToolSchema(value, "")
	case []map[string]any:
		for _, tool := range value {
			normalizeToolSchema(tool, "")
		}
	}
	return schema
}

// Schema builders historically use []string and []map[string]any. Restore
// those containers after transport so in-process schema consumers stay valid.
func normalizeToolSchema(value any, key string) any {
	switch value := value.(type) {
	case map[string]any:
		for name, child := range value {
			value[name] = normalizeToolSchema(child, name)
		}
	case []any:
		stringsOnly := len(value) > 0 || key == "required" || key == "enum" || key == "type"
		objectsOnly := len(value) > 0 || key == "oneOf" || key == "anyOf" || key == "allOf"
		for index, child := range value {
			value[index] = normalizeToolSchema(child, "")
			_, text := child.(string)
			_, object := child.(map[string]any)
			stringsOnly = stringsOnly && text
			objectsOnly = objectsOnly && object
		}
		if stringsOnly {
			out := make([]string, len(value))
			for index, child := range value {
				out[index] = child.(string)
			}
			return out
		}
		if objectsOnly {
			out := make([]map[string]any, len(value))
			for index, child := range value {
				out[index] = child.(map[string]any)
			}
			return out
		}
	}
	return value
}

func encodeToolSchema(schema any) json.RawMessage {
	raw, err := json.Marshal(schema)
	if err != nil {
		panic(fmt.Errorf("encode registered agent schema: %w", err))
	}
	return raw
}

func (c *cloudAgentToolCompiler) add(name, description string, properties map[string]any, required ...string) {
	if required == nil {
		required = []string{}
	}
	parameters := map[string]any{"type": "object", "properties": properties, "required": required, "additionalProperties": false}
	cloudAgentToolParameterContracts(c.schemas, name, parameters)
	if name == "generate_media" {
		description += " " + cloudAgentToolText("model_selection")
	}
	c.tools = append(c.tools, map[string]any{"type": "function", "function": map[string]any{"name": name, "description": description, "parameters": parameters}})
}

// BuildToolSchema applies the same contracts used by the ordered catalog.
func BuildToolSchema(schemas SchemaHost, name, description string, properties json.RawMessage, required ...string) json.RawMessage {
	c := &cloudAgentToolCompiler{schemas: schemas}
	c.add(name, description, decodeToolSchema[map[string]any](properties), required...)
	return encodeToolSchema(c.tools[0])
}

func cloudAgentToolStringSchema(description string) map[string]any {
	return map[string]any{"type": "string", "description": description}
}

func compileCloudAgentTools(req CloudAgentRequest) []map[string]any {
	c := &cloudAgentToolCompiler{tools: []map[string]any{}, schemas: req.Environment.Schemas}
	str := cloudAgentToolStringSchema
	if req.WebSearchEnabled {
		c.add("web_search", cloudAgentToolText("web_search"), map[string]any{"query": map[string]any{"type": "string", "minLength": 1, "maxLength": 500, "description": "要联网查询的问题或关键词"}}, "query")
	}
	c.addControlTools()
	if len(req.ContextScope) > 0 {
		c.addConversationTools(req)
		c.addCanvasReadTools(req)
	}
	c.add("task_get", cloudAgentToolText("task_get"), map[string]any{"taskId": str(cloudAgentToolText("parameter_022"))}, "taskId")
	if req.BusinessScopeType == "drama" {
		// 短剧分集是短视频业务自己的正文，用具名工具读取；通用 read 只留给 Skill。
		c.add("drama_read_episode", cloudAgentToolText("drama_read_episode"), map[string]any{
			"episodeId": str("当前短剧项目内的分集 ID"),
			"offset":    map[string]any{"type": "integer", "minimum": 0, "description": "起始 Unicode 字符位置，省略为 0"},
			"limit":     map[string]any{"type": "integer", "minimum": 1, "maximum": cloudAgentDramaReadMaxRunes, "description": "本次读取的 Unicode 字符数，省略为上限"},
		}, "episodeId")
	}
	if req.VisionEnabled && len(req.ContextScope) > 0 {
		c.add("canvas_inspect_image", cloudAgentToolText("canvas_inspect_image"), map[string]any{"nodeId": str(cloudAgentToolText("parameter_023")), "refresh": map[string]any{"type": "boolean", "description": "true：在每图和本轮预算内重新附送真实图片，单图也有效；已保存摘要仍可重看，重复时 repeat=true"}, "purpose": map[string]any{"type": "string", "enum": []string{"inspect", "compare"}, "description": "默认 inspect 读取指定节点；compare 在同一工具批次逐个读取待对比节点，仍遵守图片数量和成本预算"}}, "nodeId")
	}
	if !req.ReadOnlyProfile && (req.MemoryMode == model.AgentMemoryDocumentModeAuto || req.MemoryMode == model.AgentMemoryDocumentModeReview) {
		c.addMemoryTool()
	}
	if len(req.ContextScope) > 0 {
		c.addStoryboardTools(req)
	}
	if !req.ReadOnlyProfile && len(req.ContextScope) > 0 {
		c.addCanvasWriteTools(req)
		c.addGenerationTools()
		c.tools = append(c.tools, decodeToolSchema[[]map[string]any](c.schemas.BatchProductionTools())...)
	}
	return c.tools
}

// addControlTools adds plan, question and finish tools present in every run.
func (c *cloudAgentToolCompiler) addControlTools() {
	str := cloudAgentToolStringSchema
	c.add("plan_update", cloudAgentToolText("plan_update"),
		map[string]any{"items": map[string]any{"type": "array", "maxItems": 20, "items": map[string]any{"type": "object", "properties": map[string]any{"id": str(cloudAgentToolText("parameter_001")), "title": str(cloudAgentToolText("parameter_002")), "status": map[string]any{"type": "string", "enum": []string{"pending", "doing", "done"}}}, "required": []string{"id", "title", "status"}, "additionalProperties": false}}},
		"items")
	fieldOption := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"label":       str("候选文字"),
			"detail":      str("补充说明"),
			"recommended": map[string]any{"type": "boolean"},
		},
		"required": []string{"label"}, "additionalProperties": false,
	}
	c.add("ask_user", cloudAgentToolText("ask_user"),
		map[string]any{
			"question": str(cloudAgentToolText("parameter_003")),
			"options": map[string]any{"type": "array", "minItems": 2, "maxItems": cloudAgentAskUserMaxOptions, "items": map[string]any{
				"type":       "object",
				"properties": map[string]any{"label": str(cloudAgentToolText("parameter_004")), "detail": str(cloudAgentToolText("parameter_005"))},
				"required":   []string{"label"}, "additionalProperties": false,
			}},
			"fields": map[string]any{
				"type": "array", "maxItems": cloudAgentAskUserMaxFields,
				"items": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"id":           str("字段 ID"),
						"title":        str("标题"),
						"type":         map[string]any{"type": "string", "enum": []string{"segmented", "single_select", "multi_select", "textarea", "text"}},
						"required":     map[string]any{"type": "boolean"},
						"allowCustom":  map[string]any{"type": "boolean"},
						"section":      str("分组"),
						"defaultValue": map[string]any{},
						"placeholder":  str("输入提示"),
						"options":      map[string]any{"type": "array", "maxItems": cloudAgentAskUserMaxFieldOptions, "items": fieldOption},
					},
					"required": []string{"id", "title", "type"}, "additionalProperties": false,
				},
			},
			"round":               map[string]any{"type": "integer", "minimum": 1},
			"maxRounds":           map[string]any{"type": "integer", "minimum": 1},
			"previousQuestionIds": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
			"recordDecision":      map[string]any{"type": "boolean"},
			"allowFreeform":       map[string]any{"type": "boolean", "description": cloudAgentToolText("parameter_006")},
		},
		"question")
	c.add("finish_run", cloudAgentToolText("finish_run"),
		map[string]any{
			"summary": str(cloudAgentToolText("parameter_007")),
			"continuation": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"when":        map[string]any{"type": "string", "enum": []string{model.AgentGenerationContinuationAllTerminal}},
					"instruction": str("续接指令"),
				},
				"required": []string{"when", "instruction"}, "additionalProperties": false,
			},
		},
		"summary")
}

// addConversationTools adds the flat conversation family. Status is readable in
// every mode; create and send write another run and stay out of read-only profiles.
func (c *cloudAgentToolCompiler) addConversationTools(req CloudAgentRequest) {
	str := cloudAgentToolStringSchema
	c.add("conversation_status", cloudAgentToolText("conversation_status"), map[string]any{})
	if req.ReadOnlyProfile {
		return
	}
	c.add("conversation_create", cloudAgentToolText("conversation_create"), map[string]any{
		"name":            str("语义化短名（≤24 字符，如：分镜处理），不接受随机字符串"),
		"prompt":          str("第一条消息：写清目标与「完成后用会话消息发送工具回报给谁」"),
		"taskProfile":     str("挂载技能 presets.json 中的子工序配方名；服务端冻结声明的工具与只读预执行程序"),
		"skillIds":        map[string]any{"type": "array", "maxItems": 8, "items": str("要挂载的技能 ID；不传即不挂载，不继承本会话技能"), "description": "按需挂载或留空"},
		"focusNodeTitles": map[string]any{"type": "array", "items": str("子会话首轮聚焦的画布节点标题，如「第 3 集正文」「BIB-01」；服务端解析成真实节点 ID")},
		"prewarm":         map[string]any{"type": "string", "description": "子会话首轮前的只读画布命令程序；结果作为普通工具消息进入上下文。写命令拒绝；Skill 文本由 Worker 原生 read 读取"},
	}, "name", "prompt")
	c.add("conversation_send", cloudAgentToolText("conversation_send"), map[string]any{
		"to":           str("目标会话 name"),
		"toParent":     map[string]any{"type": "boolean"},
		"text":         str("消息正文"),
		"continueTurn": map[string]any{"type": "boolean", "description": "默认 true：目标已结束时新起一轮（新计费）；false 只入队"},
	}, "text")
}

// addCanvasReadTools adds the canvas read tools; director is read-only for read-only profiles.
func (c *cloudAgentToolCompiler) addCanvasReadTools(req CloudAgentRequest) {
	str := cloudAgentToolStringSchema
	directorReadOnly := req.ReadOnlyProfile
	c.add("director", cloudAgentToolText("director"), decodeToolSchema[map[string]any](c.schemas.DirectorToolSchema(directorReadOnly)), "action")
	c.add("canvas_list_node_types", "查询可创建节点和可编辑字段。传 nodeType 返回该类型的完整字段 schema；编辑复杂内容前先查字段合同。", map[string]any{"nodeType": str("可选节点类型；空值列出摘要")})
	c.add("canvas_list_assets", "搜索当前用户素材库，返回可用于绑定的 assetId、标题和类型，不暴露下载凭证。", map[string]any{"query": str("可选搜索文字"), "kind": map[string]any{"type": "string", "enum": []string{"image", "video", "audio", "text"}}, "page": map[string]any{"type": "integer", "minimum": 1}})
	c.add("shortplay_list_assets", "当前集画布所属短剧项目的资产库：角色/道具/场景的项目内整数 id、设定、外貌、音色与图/音状态；非集画布返回 linked=false。只读，不含下载凭证。", map[string]any{"query": str("可选搜索文字，匹配名称与别名"), "kind": map[string]any{"type": "string", "enum": []string{"character", "prop", "scene"}}, "page": map[string]any{"type": "integer", "minimum": 1}})
	c.add("canvas_read_content", "分页读取节点正文或分镜行文本。分镜续读须同时指定 rowId 和 field。offset/limit 是 Unicode 字符计数；hasMore=false 才表示读到末尾；返回内容可用于精确编辑。", map[string]any{
		"nodeId": str("当前画布节点 ID"), "rowId": str("分镜行 ID，普通正文省略"), "field": map[string]any{"type": "string", "enum": append([]string{"content", "composerContent"}, storyboardagent.TextFields...)},
		"offset": map[string]any{"type": "integer", "minimum": 0}, "limit": map[string]any{"type": "integer", "minimum": 1, "maximum": 16000},
	}, "nodeId")
	c.add("canvas_search_nodes", "按标题和正文搜索当前画布节点；返回基础索引和新快照。需要编辑时继续精读目标。", map[string]any{
		"includeArchived": map[string]any{"type": "boolean", "description": "默认排除归档节点；查历史资料时设 true"},
		"query":           str("搜索文字，大小写不敏感"), "type": str("可选业务 kind 或底层存储 type，角色卡可用 character"), "offset": map[string]any{"type": "integer", "minimum": 0},
	}, "query")
	c.add("canvas_get_state", cloudAgentToolText("canvas_get_state"), map[string]any{
		"view":             map[string]any{"type": "string", "enum": []string{"catalog", "detail", "references", "edit", "media_versions"}, "description": "默认目录；指定节点默认 detail。media_versions 指定单个媒体 nodeId，返回全部版本（最多30）；references 查关系；edit 才返回 editable/richText"},
		"connections":      map[string]any{"type": "string", "enum": []string{"none", "selected", "incident"}, "description": "默认不返回连线；子图默认 selected；incident 包含所读节点的关联边"},
		"offset":           map[string]any{"type": "integer", "minimum": 0, "description": cloudAgentToolText("parameter_008")},
		"connectionOffset": map[string]any{"type": "integer", "minimum": 0, "description": cloudAgentToolText("parameter_009")},
		"storyboardOffset": map[string]any{"type": "integer", "minimum": 0, "description": cloudAgentToolText("parameter_010")},
		"nodeIds":          map[string]any{"type": "array", "maxItems": 8, "items": str(cloudAgentToolText("parameter_011")), "description": cloudAgentToolText("parameter_012")},
		"focusNodeIds":     map[string]any{"type": "array", "maxItems": 8, "items": str(cloudAgentToolText("parameter_083")), "description": cloudAgentToolText("parameter_084")},
		"depth":            map[string]any{"type": "integer", "minimum": 0, "maximum": 3, "description": cloudAgentToolText("parameter_085")},
		"includeRelated":   map[string]any{"type": "boolean", "description": cloudAgentToolText("parameter_086")},
	})
	c.add("canvas", cloudAgentToolText("canvas"), map[string]any{
		"command": str("命令行：pwd/ls/cat/grep/wc/head/tail/find/help/log/preset 只读；new/dup/mv/rm/edit/sed 与 cat > 写画布；run 按节点字段批量生成并走批次审批。支持 &&、;、换行与 cat/head/tail 管道；rm 任何权限模式都要审批"),
	}, "command")
	c.add("canvas_read_batch_table", cloudAgentToolText("canvas_read_batch_table"), map[string]any{"nodeId": str(cloudAgentToolText("parameter_013")), "offset": map[string]any{"type": "integer", "minimum": 0}}, "nodeId")
}

// addMemoryTool adds memory_update when long-term memory is writable for this run.
func (c *cloudAgentToolCompiler) addMemoryTool() {
	str := cloudAgentToolStringSchema
	c.add("memory_update", cloudAgentToolText("memory_update"),
		map[string]any{
			"operations": map[string]any{"type": "array", "minItems": 1, "maxItems": agentMemoryOpsMax, "items": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action":  map[string]any{"type": "string", "enum": []string{"add", "replace", "remove"}},
					"id":      str(cloudAgentToolText("memory_update_id")),
					"section": map[string]any{"type": "string", "enum": []string{model.AgentMemorySectionUser, model.AgentMemorySectionNotes}, "description": cloudAgentToolText("memory_update_section")},
					"text":    map[string]any{"type": "string", "maxLength": agentMemoryEntryMaxRunes, "description": cloudAgentToolText("memory_update_text")},
				},
				"required": []string{"action"}, "additionalProperties": false,
			}},
			"reason": map[string]any{"type": "string", "maxLength": agentMemoryReasonMaxRunes, "description": cloudAgentToolText("memory_update_reason")},
		},
		"operations")
}

// addStoryboardTools adds the storyboard tool plus the independent canvas
// workflow tools (undo/redo, asset binding, model listing) that historically
// registered alongside it.
func (c *cloudAgentToolCompiler) addStoryboardTools(req CloudAgentRequest) {
	c.addStoryboardIndependentTools(req)
	c.addStoryboardPlanTool(req)
}

// addStoryboardPlanTool adds only the storyboard tool itself.
func (c *cloudAgentToolCompiler) addStoryboardPlanTool(req CloudAgentRequest) {
	str := cloudAgentToolStringSchema
	readFields := append([]string{"durationSeconds", "locked", "mediaReview"}, storyboardagent.TextFields...)
	c.add("storyboard", "read 读取原表及当前状态。先用 ask_user 确认拆镜方案，再用 write_rows 批量写回原表，保留锁定行及产物。split/resplit 供明确要求的旧流程。", map[string]any{
		"action": map[string]any{"type": "string", "enum": []string{"read", "write_rows", "split", "resplit", "update", "lock", "unlock", "set_assets", "add_assets", "remove_assets", "upsert_assets", "set_references", "add_references", "remove_references", "bind_output", "unbind_output"}},
		"nodeId": str("分镜节点 ID"),
		"rowId":  str("单个真实 rowId"), "rowIds": map[string]any{"type": "array", "maxItems": 100, "uniqueItems": true, "items": str("真实分镜 rowId")},
		"view": map[string]any{"type": "string", "enum": []string{"creative", "summary", "bindings", "full"}}, "mode": map[string]any{"type": "string", "enum": []string{"image", "video"}},
		"offset": map[string]any{"type": "integer", "minimum": 0}, "rows": map[string]any{"type": "integer", "minimum": 1, "maximum": 100},
		"fields":           map[string]any{"type": "array", "minItems": 1, "maxItems": len(readFields), "uniqueItems": true, "items": map[string]any{"type": "string", "enum": readFields}},
		"missingAnyFields": map[string]any{"type": "array", "minItems": 1, "maxItems": len(readFields), "uniqueItems": true, "items": map[string]any{"type": "string", "enum": readFields}},
		"request":          map[string]any{"type": "string", "maxLength": 4000, "description": "resplit 的修改意见，尽量使用用户原话"},
		"shotCount":        map[string]any{"type": "integer", "minimum": 0, "maximum": 100}, "shotDurationSeconds": map[string]any{"type": "integer", "minimum": 0, "maximum": 60},
		"selectionId": str(cloudAgentToolText("model_selection_id")),
		"operationId": map[string]any{"type": "string", "minLength": 8, "maxLength": 128}, "operationIds": map[string]any{"type": "array", "minItems": 1, "maxItems": 20, "uniqueItems": true, "items": map[string]any{"type": "string", "minLength": 8, "maxLength": 128}}, "storyboardRevision": str("read 返回的表级版本"),
		"updates":      map[string]any{"type": "array", "minItems": 1, "maxItems": 100, "items": map[string]any{"type": "object", "properties": map[string]any{"rowId": str("真实镜头 ID"), "patch": storyboardagent.PatchSchema()}, "required": []string{"rowId", "patch"}, "additionalProperties": false}},
		"newRows":      map[string]any{"type": "array", "minItems": 1, "maxItems": storyboardagent.MaxRows, "items": storyboardagent.RowSchema()},
		"removeRowIds": map[string]any{"type": "array", "minItems": 1, "maxItems": storyboardagent.MaxRows, "uniqueItems": true, "items": str("已确认可删除的末尾镜头 ID")},
		"patch":        storyboardagent.PatchSchema(), "assets": storyboardagent.AssetsSchema(), "references": map[string]any{"type": "array", "maxItems": 100, "items": str("画布节点 ID 或唯一名称")}, "referenceNodeIds": map[string]any{"type": "array", "maxItems": 100, "items": str("画布节点 ID")},
		"outputMode": map[string]any{"type": "string", "enum": []string{"image", "video"}}, "outputNodeId": str("绑定或解除产物时的节点 ID"),
	}, "action", "nodeId")
	if req.ReadOnlyProfile {
		storyboardagent.ReadOnlySchema(c.tools[len(c.tools)-1])
	}
}

// addStoryboardIndependentTools adds the tools that registered alongside the
// storyboard tool but do not depend on it: undo/redo, asset binding and the
// model catalog. 分镜表开关关闭时它们必须照常提供。
func (c *cloudAgentToolCompiler) addStoryboardIndependentTools(req CloudAgentRequest) {
	str := cloudAgentToolStringSchema
	c.add("model_list", c.schemas.ModelListDescription(), decodeToolSchema[map[string]any](c.schemas.ModelListSchema()), "mode")
	if req.ReadOnlyProfile {
		return
	}
	for _, name := range []string{"canvas_undo", "canvas_redo"} {
		c.add(name, "撤销或重做本次运行的最新画布变更；画布有后续修改时返回冲突。已提交生成任务和费用不可撤销。", map[string]any{})
	}
	c.add("shortplay_asset", cloudAgentToolText("shortplay_asset"), decodeToolSchema[map[string]any](c.schemas.ShortplayAssetSchema()), "action")
	c.add("canvas_bind_asset", "用当前用户素材库的 assetId 替换匹配类型节点的内容；先读取画布并查询素材，不接受任意 URL。运行中的生成节点不能替换。", map[string]any{"nodeId": str("目标节点 ID"), "assetId": str("素材库 ID")}, "nodeId", "assetId")
}

// addCanvasWriteTools adds character, batch table, canvas ops and arrange tools.
func (c *cloudAgentToolCompiler) addCanvasWriteTools(req CloudAgentRequest) {
	str := cloudAgentToolStringSchema
	c.add("canvas_create_character", "把就绪图片打包成角色卡并保存媒体来源；自动分配节点 ID 和位置。可分别指定定妆主图和三视图，单图时明确复用。按权限审批。已有同名卡先复用；definition 只填有依据的设定。", decodeToolSchema[map[string]any](c.schemas.CharacterCreateSchema()), "name")
	c.add("canvas_edit_batch_table", cloudAgentToolText("canvas_edit_batch_table"), map[string]any{
		"nodeId":       str(cloudAgentToolText("parameter_013")),
		"action":       map[string]any{"type": "string", "enum": []string{"append", "update", "remove", "set_operation", "set_concurrency", "add_reference_column", "remove_reference_column", "set_global_prompt"}},
		"rowId":        str(cloudAgentToolText("parameter_054")),
		"patch":        decodeToolSchema[map[string]any](c.schemas.BatchTablePatchSchema()),
		"operation":    map[string]any{"type": "string", "enum": []string{"try_on", "creative"}},
		"concurrency":  map[string]any{"type": "integer", "enum": []int{1, 5, 10}},
		"globalPrompt": str(cloudAgentToolText("parameter_055")),
	}, "nodeId", "action")
	opProperties := map[string]any{
		"type":         map[string]any{"type": "string", "enum": []string{"add_node", "update_node", "delete_node", "duplicate_node", "set_parent", "replace_text", "reorder_nodes", "reorder_rows", "use_media_version", "extract_media_version"}},
		"versionId":    str("media_versions 返回的版本 id"),
		"nodeId":       str("extract_media_version 新节点 ID"),
		"id":           str(cloudAgentToolText("parameter_057")),
		"nodeType":     map[string]any{"type": "string", "enum": cloudAgentNodeTypeNames()},
		"title":        str(cloudAgentToolText("parameter_058")),
		"content":      str(cloudAgentToolText("parameter_059")),
		"patch":        decodeToolSchema[map[string]any](c.schemas.PatchSchema()),
		"x":            map[string]any{"type": "number"},
		"y":            map[string]any{"type": "number"},
		"sourceNodeId": str("复制来源节点；id 是副本的新 ID"),
		"parentId":     str("父容器 ID；空字符串表示脱离容器"),
		"match":        map[string]any{"type": "string", "minLength": 1, "maxLength": 16000},
		"replacement":  map[string]any{"type": "string", "maxLength": 16000},
		"nodeIds":      map[string]any{"type": "array", "maxItems": 2048, "items": map[string]any{"type": "string"}},
		"rowIds":       map[string]any{"type": "array", "maxItems": 2048, "items": map[string]any{"type": "string"}},
	}
	opItem := map[string]any{
		"type":                 "object",
		"properties":           opProperties,
		"required":             []string{"type", "id"},
		"additionalProperties": false,
		"oneOf": []map[string]any{
			{"properties": map[string]any{"type": map[string]any{"const": "add_node"}}, "required": []string{"nodeType"}},
			{"properties": map[string]any{"type": map[string]any{"const": "update_node"}}, "required": []string{"patch"}},
			{"properties": map[string]any{"type": map[string]any{"const": "delete_node"}}},
			{"properties": map[string]any{"type": map[string]any{"const": "duplicate_node"}}, "required": []string{"sourceNodeId"}},
			{"properties": map[string]any{"type": map[string]any{"const": "set_parent"}}, "required": []string{"parentId"}},
			{"properties": map[string]any{"type": map[string]any{"const": "replace_text"}}, "required": []string{"match", "replacement"}},
			{"properties": map[string]any{"type": map[string]any{"const": "reorder_nodes"}}, "required": []string{"nodeIds"}},
			{"properties": map[string]any{"type": map[string]any{"const": "reorder_rows"}}, "required": []string{"rowIds"}},
			{"properties": map[string]any{"type": map[string]any{"const": "use_media_version"}}, "required": []string{"versionId"}},
			{"properties": map[string]any{"type": map[string]any{"const": "extract_media_version"}}, "required": []string{"versionId", "nodeId"}},
		},
	}
	c.add("canvas_apply_ops", cloudAgentToolText("canvas_apply_ops"), map[string]any{"ops": map[string]any{"type": "array", "maxItems": 20, "items": opItem}}, "ops")
	c.add("canvas_arrange_nodes", cloudAgentToolText("canvas_arrange_nodes"), map[string]any{
		"nodeIds": map[string]any{"type": "array", "maxItems": cloudAgentArrangeMaxNodes, "items": str(cloudAgentToolText("parameter_064"))},
		"mode":    map[string]any{"type": "string", "enum": []any{"auto", "flow", "byType", "row", "column", "grid"}, "description": cloudAgentToolText("parameter_065")},
		"groups": map[string]any{"type": "array", "maxItems": cloudAgentArrangeMaxGroups, "items": map[string]any{
			"type": "object", "properties": map[string]any{
				"label":   str(cloudAgentToolText("parameter_066")),
				"nodeIds": map[string]any{"type": "array", "maxItems": cloudAgentArrangeMaxNodes, "items": str(cloudAgentToolText("parameter_067"))},
				"mode":    map[string]any{"type": "string", "enum": []any{"byType", "flow", "row", "column", "grid"}},
			}, "required": []string{"nodeIds"}, "additionalProperties": false,
		}},
		"align":  map[string]any{"type": "string", "enum": []any{"left", "centerX", "right", "top", "centerY", "bottom", "distributeX", "distributeY"}},
		"gap":    map[string]any{"type": "number", "minimum": 0, "maximum": cloudAgentArrangeMaxGap, "description": cloudAgentToolText("parameter_068")},
		"dryRun": map[string]any{"type": "boolean", "description": cloudAgentToolText("parameter_069")},
	})
}

// addGenerationTools adds media generation and background batch tools.
func (c *cloudAgentToolCompiler) addGenerationTools() {
	str := cloudAgentToolStringSchema
	c.add("generate_media", cloudAgentToolText("generate_media"), map[string]any{
		"intent":           map[string]any{"type": "string", "enum": []string{"create", "new_version"}, "description": "默认 create；已有媒体须明确 new_version，在原节点生成新版本，期间旧版可用；成功自动采用，期间用户手动换过版本时只进历史，回执给 versionId 与 adopted。原任务未完成、接单未知或待保存时先恢复原任务，不重付生成"},
		"storyboardNodeId": str("分镜表节点 ID；分镜模式不传 prompt、引用和时长，由服务端读取行字段"), "storyboardRowId": str("分镜行 ID，与 storyboardNodeId 同时传入"),
		"mode": map[string]any{"type": "string", "enum": cloudAgentGenerationModeNames()}, "prompt": str(cloudAgentToolText("parameter_070")),
		"selectionId":                str(cloudAgentToolText("model_selection_id")),
		"imageParameters":            str("自定义图片参数 JSON 字符串；原样使用 model_list 的 effectiveSpecs.imageParameters"),
		"videoWatermark":             map[string]any{"type": "boolean", "description": "视频水印选项，须符合所选模型能力"},
		"videoArkPrivateAssetUpload": map[string]any{"type": "boolean", "description": "视频私有素材上传选项，须符合所选模型能力"},
		"videoStartFrameNodeId":      str("首帧图片节点 ID"),
		"videoEndFrameNodeId":        str("尾帧图片节点 ID"),
		"durationSeconds":            map[string]any{"type": "integer", "minimum": 0}, "size": str(cloudAgentToolText("parameter_074")), "quality": str(cloudAgentToolText("parameter_075")), "imageResolution": str("图片模型的分辨率档位，与模型目录一致"), "videoGenerateAudio": map[string]any{"type": "boolean", "description": cloudAgentToolText("parameter_076")},
		"nodeId": str(cloudAgentToolText("parameter_078")), "title": str(cloudAgentToolText("parameter_079")), "sourceNodeId": str(cloudAgentToolText("parameter_080")), "referenceNodeIds": map[string]any{"type": "array", "maxItems": 16, "items": str(cloudAgentToolText("parameter_081"))}, "referenceTransientIds": map[string]any{"type": "array", "maxItems": 4, "items": str(cloudAgentToolText("parameter_082"))},
	}, "mode")
}
