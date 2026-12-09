package storyboard

import (
	"context"
	"encoding/json"
	"strings"
	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/kernel"

	"yingce/backend/internal/canvas/capability"
	"yingce/backend/internal/canvas/references"
	"yingce/backend/internal/repository"
)

const (
	maxFullReadRows = 20
	readPageBytes   = 64 << 10
)

type ReadArgs struct {
	Action           string   `json:"action,omitempty"`
	OperationIDs     []string `json:"operationIds,omitempty"`
	NodeID           string   `json:"nodeId"`
	View             string   `json:"view"`
	Mode             string   `json:"mode"`
	Offset           int      `json:"offset"`
	Rows             int      `json:"rows"`
	RowIDs           []string `json:"rowIds"`
	Fields           []string `json:"fields"`
	MissingAnyFields []string `json:"missingAnyFields"`
}

func (a *Adapter) ReadStoryboard(repo *repository.Repository, userID, canvasID string, source CallSource) (any, error) {
	call := source.StoryboardCall()
	var args ReadArgs
	if err := agenttool.DecodeJSONObject(call.Arguments, &args); err != nil {
		return nil, a.host.JSONArgumentError(err)
	}
	if args.Action != "" && args.Action != "read" {
		return nil, kernel.BadAuthRequest("此路径只允许读取分镜")
	}
	if err := validateID(args.NodeID, "分镜节点ID", 80); err != nil {
		return nil, err
	}
	var provided map[string]json.RawMessage
	_ = json.Unmarshal([]byte(call.Arguments), &provided)
	if err := a.ValidateReadFields(args, provided); err != nil {
		return nil, err
	}
	if err := a.NormalizeReadArgs(&args); err != nil {
		return nil, err
	}
	var result any
	err := repo.CanvasReadTransaction(context.Background(), func(tx *repository.Repository) error {
		var err error
		result, err = a.ReadStoryboardSnapshot(tx, userID, canvasID, args)
		return err
	})
	return result, err
}

// ValidateReadFields checks the optional list arguments
// that were present in the call: operationIds, fields and missingAnyFields.
func (a *Adapter) ValidateReadFields(args ReadArgs, provided map[string]json.RawMessage) error {
	if _, exists := provided["operationIds"]; exists && len(args.OperationIDs) == 0 {
		return a.host.FieldError("operationIds", "invalid_value", "operationIds 不能为空")
	}
	if _, exists := provided["operationIds"]; exists {
		if err := a.ValidateOperationIDs(args.OperationIDs); err != nil {
			return err
		}
	}
	for key, fields := range map[string][]string{"fields": args.Fields, "missingAnyFields": args.MissingAnyFields} {
		if _, exists := provided[key]; !exists {
			continue
		}
		if len(fields) == 0 {
			return a.host.FieldError(key, "invalid_value", key+" 不能为空")
		}
		seen := map[string]bool{}
		for _, field := range fields {
			if (field != "durationSeconds" && field != "locked" && field != "mediaReview" && !TextField(field)) || seen[field] {
				return a.host.FieldError(key, "invalid_value", key+" 含有未知或重复的创作字段: "+field)
			}
			seen[field] = true
		}
	}
	return nil
}

// NormalizeReadArgs defaults the view and checks view,
// mode and paging ranges.
func (a *Adapter) NormalizeReadArgs(args *ReadArgs) error {
	if args.View == "" {
		args.View = "creative"
	}
	if args.View != "summary" && args.View != "bindings" && args.View != "full" && args.View != "creative" {
		return a.host.FieldError("view", "invalid_value", "view 必须是 creative、summary、bindings 或 full")
	}
	if args.Mode != "" && args.Mode != "image" && args.Mode != "video" {
		return a.host.FieldError("mode", "invalid_value", "mode 必须是 image 或 video；省略只解析声明引用")
	}
	if args.Offset < 0 || args.Rows < 0 || args.Rows > 100 || len(args.RowIDs) > 100 || (args.View == "full" && args.Rows > maxFullReadRows) {
		return kernel.BadAuthRequest("分镜分页范围无效；full 最多20行，轻量视图最多100行")
	}
	if len(args.RowIDs) > 0 && args.Offset != 0 {
		return kernel.BadAuthRequest("rowIds 与 offset 不能同时使用")
	}
	return nil
}

// readPage accumulates one storyboard read page: the selected
// rows, the projected items, the summary lists and the byte budget.
type readPage struct {
	args             ReadArgs
	resolve          func(references.Scope) map[string]any
	adapter          *Adapter
	selected         []map[string]any
	limit            int
	includeRows      bool
	rows             []any
	missingMedia     []string
	invalid          []string
	unavailable      []string
	unknown          []string
	migration        []string
	missingImage     []string
	missingVideo     []string
	processed, next  int
	bytes            int
	contentTruncated bool
}

func (a *Adapter) ReadStoryboardSnapshot(repo *repository.Repository, userID, canvasID string, args ReadArgs) (any, error) {
	_, _, doc, err := repo.CanvasDocumentMap(userID, canvasID)
	if err != nil {
		return nil, err
	}
	node, board, all, err := NodeFromDocument(doc, args.NodeID)
	if err != nil {
		return nil, err
	}
	selected, selectionRows, err := a.SelectRows(all, args)
	if err != nil {
		return nil, err
	}
	limit := args.Rows
	if limit == 0 {
		limit = 100
		if args.View == "full" {
			limit = 1
		}
	}
	read := &readPage{args: args, resolve: a.host.ReferenceResolver(repo, userID, canvasID, doc), adapter: a, selected: selected, limit: limit,
		includeRows: args.View != "summary" || len(args.Fields) > 0, rows: []any{}, bytes: 4096,
		missingMedia: []string{}, invalid: []string{}, unavailable: []string{}, unknown: []string{}, migration: []string{}, missingImage: []string{}, missingVideo: []string{}}
	header, _ := json.Marshal(map[string]any{"referenceNodeIds": stringIDs(board["referenceNodeIds"]), "visibleColumns": visibleColumns(board), "rowIds": args.RowIDs})
	read.bytes += len(header)
	if err := read.collect(); err != nil {
		return nil, err
	}
	result := read.result(doc, node, board, len(all), selectionRows)
	revision, err := a.Revision(repo, userID, canvasID, doc, args.NodeID)
	if err != nil {
		return nil, err
	}
	result["storyboardRevision"] = revision
	if len(args.OperationIDs) > 0 {
		operations, err := a.OperationStatuses(repo, userID, canvasID, args.NodeID, args.OperationIDs)
		if err != nil {
			return nil, err
		}
		result["operations"] = operations
	}
	if body, err := json.Marshal(result); err != nil {
		return nil, err
	} else if len(body) > readPageBytes {
		return nil, kernel.BadAuthRequest("分镜读取结果超过预算，请缩小 rowIds 或 rows")
	}
	return result, nil
}

// SelectRows applies rowIds and missingAnyFields. The
// returned selectionRows is the count before the missing-field filter.
func (a *Adapter) SelectRows(all []map[string]any, args ReadArgs) ([]map[string]any, int, error) {
	selected := all
	if len(args.RowIDs) > 0 {
		if err := a.ValidateRowIDs(all, args.RowIDs, "rowIds"); err != nil {
			return nil, 0, err
		}
		selected = []map[string]any{}
		for _, id := range args.RowIDs {
			index := nodeIndex(all, id)
			selected = append(selected, all[index])
		}
	}
	selectionRows := len(selected)
	if len(args.MissingAnyFields) > 0 {
		matched := []map[string]any{}
		for _, row := range selected {
			if MissingAny(row, args.MissingAnyFields) {
				matched = append(matched, row)
			}
		}
		selected = matched
	}
	if args.Offset > len(selected) {
		return nil, 0, kernel.BadAuthRequest("分镜偏移超出范围")
	}
	return selected, selectionRows, nil
}

// collect walks rows from offset until the row limit or byte budget is hit;
// next records where the following page starts.
func (read *readPage) collect() error {
	args := read.args
	for index := args.Offset; index < len(read.selected); index++ {
		if read.processed >= read.limit {
			read.next = index
			break
		}
		row := read.selected[index]
		id := kernel.StringValue(row["id"])
		resolved := read.resolve(references.Scope{Kind: "storyboard-row", NodeID: args.NodeID, RowID: id, Mode: args.Mode})
		item := read.rowItem(row, id, resolved)
		rowBytes, err := read.measure(item, row, id)
		if err != nil {
			return err
		}
		// Reserve space for every summary list as well as the projected row.
		if read.bytes+rowBytes+8*len(id)+128 > readPageBytes-1024 {
			if read.processed == 0 {
				return kernel.BadAuthRequest("单行超过读取预算；先用 summary 检查引用状态，再精读所需内容")
			}
			read.next = index
			break
		}
		read.bytes += rowBytes + 8*len(id) + 128
		if read.includeRows {
			read.rows = append(read.rows, item)
			if _, exists := item["nextReads"]; exists {
				read.contentTruncated = true
			}
		}
		read.processed++
		read.summarize(row, id, resolved)
	}
	return nil
}

func (read *readPage) rowItem(row map[string]any, id string, resolved map[string]any) map[string]any {
	args := read.args
	item := map[string]any{"rowId": id, "shotNumber": row["shotNumber"], "assetBindings": BindingFields(row, "assetBindings"), "characters": BindingFields(row, "characters"), "references": resolved,
		"imageNodeId": kernel.StringValue(row["imageNodeId"]), "videoNodeId": kernel.StringValue(row["videoNodeId"]),
		"hasImagePrompt": strings.TrimSpace(kernel.StringValue(row["imageGenerationPrompt"])) != "", "hasVideoPrompt": strings.TrimSpace(kernel.StringValue(row["videoMotionPrompt"])) != ""}
	if args.View == "full" && len(args.Fields) == 0 {
		page := read.adapter.host.FullState(map[string]any{"rows": []map[string]any{row}}, read.limit)
		for _, full := range mapsOf(page["rows"]) {
			for key, value := range full {
				item[key] = value
			}
		}
	}
	if args.View == "creative" {
		item = CreativeRow(args.NodeID, row, resolved)
	}
	item["locked"], item["mediaReview"], item["shotSize"] = row["locked"], row["mediaReview"], row["shotSize"]
	PromptMetadata(item, row)
	if len(args.Fields) > 0 {
		FieldsOnly(item, args.NodeID, row, args.Fields)
	} else if args.View == "full" {
		FullContinuations(item, args.NodeID, row)
	}
	return item
}

// FieldsOnly drops every row field and projects only the
// requested ones, keeping bindings.
func FieldsOnly(item map[string]any, nodeID string, row map[string]any, fields []string) {
	for field := range capability.StoryboardRowFields() {
		if field == "assetBindings" || field == "characters" {
			continue
		}
		delete(item, field)
		delete(item, field+"Truncated")
	}
	delete(item, "nextReads")
	ProjectFields(item, nodeID, row, fields, 2000)
}

// FullContinuations replaces truncated text with the exact
// source prefix and records where each continuation read starts.
func FullContinuations(item map[string]any, nodeID string, row map[string]any) {
	reads := map[string]any{}
	for _, field := range TextFields {
		if item[field+"Truncated"] == true {
			text, _ := item[field].(string)
			// The state projection appends a display ellipsis. Expose the
			// exact source prefix so continuation offsets never count it.
			offset := len([]rune(strings.TrimSuffix(text, "...")))
			original, _ := row[field].(string)
			item[field] = string([]rune(original)[:offset])
			reads[field] = ContentContinuation(nodeID, row["id"], field, offset)
		}
	}
	if len(reads) > 0 {
		item["nextReads"] = reads
	}
}

// measure returns the encoded row size, shrinking field previews together for
// a first row that would not fit on its own.
func (read *readPage) measure(item, row map[string]any, id string) (int, error) {
	if !read.includeRows {
		return 0, nil
	}
	body, marshalErr := json.Marshal(item)
	if marshalErr != nil {
		return 0, marshalErr
	}
	rowBytes := len(body)
	// A field projection may request every text column on a single row.
	// Reduce previews together, keeping exact continuation offsets.
	for preview := 1000; read.processed == 0 && len(read.args.Fields) > 0 && read.bytes+rowBytes+8*len(id)+128 > readPageBytes-1024 && preview >= 1; preview /= 2 {
		ProjectFields(item, read.args.NodeID, row, read.args.Fields, preview)
		body, _ = json.Marshal(item)
		rowBytes = len(body)
	}
	return rowBytes, nil
}

func (read *readPage) summarize(row map[string]any, id string, resolved map[string]any) {
	if resolved["state"] == "invalid" {
		read.invalid = append(read.invalid, id)
	} else if resolved["state"] == "migration_required" {
		read.migration = append(read.migration, id)
	} else if resolved["state"] == "resolved" && resolved["mediaInputCount"] == 0 {
		read.missingMedia = append(read.missingMedia, id)
	}
	if count, ok := resolved["unknownInputs"].(int); ok && count > 0 {
		read.unknown = append(read.unknown, id)
	}
	if count, ok := resolved["unavailableInputs"].(int); ok && count > 0 {
		read.unavailable = append(read.unavailable, id)
	}
	if kernel.StringValue(row["imageNodeId"]) == "" {
		read.missingImage = append(read.missingImage, id)
	}
	if kernel.StringValue(row["videoNodeId"]) == "" {
		read.missingVideo = append(read.missingVideo, id)
	}
}

func (read *readPage) result(doc, node, board map[string]any, totalRows, selectionRows int) map[string]any {
	args := read.args
	tableComplete := args.Offset == 0 && read.processed == totalRows && len(read.selected) == totalRows
	coverage := map[string]any{"totalRows": totalRows, "selectionRows": selectionRows, "selectedRows": len(read.selected), "matchedRows": len(read.selected), "inspectedRows": read.processed, "offset": args.Offset, "complete": tableComplete, "selectionComplete": read.next == 0, "tableComplete": tableComplete, "contentTruncated": read.contentTruncated}
	resultBoard := map[string]any{"referenceNodeIds": stringIDs(board["referenceNodeIds"]), "rows": read.rows, "visibleColumns": visibleColumns(board), "totalRows": totalRows, "nextOffset": read.next, "hasMore": read.next > 0,
		"videoInputMode": kernel.FirstNonEmpty(kernel.StringValue(nodeMetadata(node)["storyboardVideoInputMode"]), "direct")}
	if read.next > 0 {
		resultBoard["nextRead"] = map[string]any{"tool": "storyboard", "arguments": read.nextArguments()}
	}
	return map[string]any{"nodeId": args.NodeID, "title": kernel.TruncateRunes(kernel.StringValue(node["title"]), 300), "snapshotHash": read.adapter.host.CanvasHash(doc), "view": args.View, "mode": kernel.FirstNonEmpty(args.Mode, "declared"), "storyboard": resultBoard, "coverage": coverage, "pageByteBudget": readPageBytes,
		"referenceMigration": map[string]any{"required": !references.Enabled(doc)}, "summary": map[string]any{"scope": "inspected_rows", "rowsWithoutMediaInputs": read.missingMedia, "rowsWithInvalidReferences": read.invalid, "rowsWithUnavailableInputs": read.unavailable, "rowsWithUnknownInputs": read.unknown, "rowsRequiringMigration": read.migration, "rowsWithoutImageOutput": read.missingImage, "rowsWithoutVideoOutput": read.missingVideo}}
}

// nextArguments builds the storyboard read call for the following page.
func (read *readPage) nextArguments() map[string]any {
	args := read.args
	nextArgs := map[string]any{"action": "read", "nodeId": args.NodeID, "view": args.View, "offset": read.next, "rows": read.limit}
	if args.Mode != "" {
		nextArgs["mode"] = args.Mode
	}
	if len(args.RowIDs) > 0 {
		delete(nextArgs, "offset")
		ids := []string{}
		for _, row := range read.selected[read.next:] {
			ids = append(ids, kernel.StringValue(row["id"]))
		}
		nextArgs["rowIds"] = ids
	}
	if len(args.Fields) > 0 {
		nextArgs["fields"] = args.Fields
	}
	if len(args.MissingAnyFields) > 0 {
		nextArgs["missingAnyFields"] = args.MissingAnyFields
	}
	return nextArgs
}

func CreativeRow(nodeID string, row, resolved map[string]any) map[string]any {
	item := map[string]any{"rowId": row["id"], "shotNumber": row["shotNumber"], "durationSeconds": row["durationSeconds"], "inputs": resolved["effectiveInputs"], "inputState": resolved["state"], "imageNodeId": kernel.StringValue(row["imageNodeId"]), "videoNodeId": kernel.StringValue(row["videoNodeId"]), "hasImagePrompt": strings.TrimSpace(kernel.StringValue(row["imageGenerationPrompt"])) != "", "hasVideoPrompt": strings.TrimSpace(kernel.StringValue(row["videoMotionPrompt"])) != ""}
	if issue := resolved["issue"]; issue != nil {
		item["issue"] = issue
	}
	PromptMetadata(item, row)
	ProjectFields(item, nodeID, row, []string{"plotDescription", "dialogue"}, 2000)
	return item
}

func PromptMetadata(item, row map[string]any) {
	_, imageSource := EffectivePrompt(row, "image")
	_, videoSource := EffectivePrompt(row, "video")
	item["hasImagePromptOverride"] = imageSource == "imageGenerationPrompt"
	item["hasVideoPromptOverride"] = videoSource == "videoMotionPrompt"
	item["effectivePromptSource"] = map[string]any{"image": imageSource, "video": videoSource}
}

func MissingAny(row map[string]any, fields []string) bool {
	for _, field := range fields {
		if field == "durationSeconds" {
			if err := capability.ValidateEditableFields(capability.StoryboardRowFields(), map[string]any{field: row[field]}); err != nil {
				return true
			}
		} else if strings.TrimSpace(kernel.StringValue(row[field])) == "" {
			return true
		}
	}
	return false
}

func ProjectFields(item map[string]any, nodeID string, row map[string]any, fields []string, preview int) {
	reads := map[string]any{}
	for _, key := range fields {
		if key == "durationSeconds" {
			item[key] = row[key]
			continue
		}
		value, _ := row[key].(string)
		text := []rune(value)
		end := min(len(text), preview)
		item[key] = string(text[:end])
		delete(item, key+"Truncated")
		if end < len(text) {
			item[key+"Truncated"] = true
			reads[key] = ContentContinuation(nodeID, row["id"], key, end)
		}
	}
	if len(reads) > 0 {
		item["nextReads"] = reads
	} else {
		delete(item, "nextReads")
	}
}

func ContentContinuation(nodeID string, rowID any, field string, offset int) map[string]any {
	return map[string]any{"tool": "canvas_read_content", "arguments": map[string]any{"nodeId": nodeID, "rowId": rowID, "field": field, "offset": offset, "limit": 8000}}
}

func BindingFields(row map[string]any, collection string) []any {
	keys := []string{"nodeId", "role", "priority"}
	if collection == "characters" {
		keys = []string{"characterName", "characterAssetId", "characterVersionId", "characterImageNodeId"}
	}
	values := []any{}
	for _, entry := range mapsOf(row[collection]) {
		value := map[string]any{}
		for _, key := range keys {
			if text, ok := entry[key].(string); ok {
				value[key] = kernel.TruncateRunes(text, 240)
			} else if number, ok := safeNumber(entry[key]); ok {
				value[key] = number
			}
		}
		values = append(values, value)
	}
	return values
}
