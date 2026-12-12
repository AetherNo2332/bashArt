package capability

import "strings"

// TaskContract is the single declaration of the task-observer arbitration
// contract. Backend write gate and front-end rebase both read this exported
// shape; neither keeps a mirrored literal list any more.
type TaskContract struct {
	MetadataPrefix string   `json:"metadataPrefix"`
	FencePath      string   `json:"fencePath"`
	TimestampPath  string   `json:"timestampPath"`
	Prefix         string   `json:"prefix"`
	ResultKeys     []string `json:"resultKeys"`
	ProgressPath   string   `json:"progressPath"`
}

// IsResultPath reports whether a node dotted path belongs to the task result
// namespace declared above. The write gate uses this instead of matching
// literal metadata keys.
func (contract TaskContract) IsResultPath(path string) bool {
	if !strings.HasPrefix(path, contract.MetadataPrefix) {
		return false
	}
	key := strings.TrimPrefix(path, contract.MetadataPrefix)
	if contract.Prefix != "" && strings.HasPrefix(key, contract.Prefix) {
		return true
	}
	return containsString(contract.ResultKeys, key)
}

// MetadataRoot is the container key addressed by MetadataPrefix.
func (contract TaskContract) MetadataRoot() string {
	return strings.TrimSuffix(contract.MetadataPrefix, ".")
}

// KeyOf strips the metadata prefix from a declared path.
func (contract TaskContract) KeyOf(path string) string {
	return strings.TrimPrefix(path, contract.MetadataPrefix)
}

var declaredTaskRules = TaskContract{
	MetadataPrefix: "metadata.",
	FencePath:      "metadata.taskId",
	TimestampPath:  "metadata.taskUpdatedAt",
	Prefix:         "task",
	ResultKeys:     []string{"status", "content", "storageKey", "assetId", "richText"},
	ProgressPath:   "metadata.progress",
}

// declaredTaskTimestampField and declaredTaskResultField are Field-level
// declarations of the two task merge policies. They are virtual node fields
// (system paths), so they intentionally do not appear in descriptor Fields.
var declaredTaskTimestampField = Field{
	Path:          declaredTaskRules.TimestampPath,
	Kind:          KindString,
	Label:         "任务更新时间",
	Order:         1,
	Writable:      true,
	MergePolicy:   MergePolicyLWWTimestamp,
	FencePath:     declaredTaskRules.FencePath,
	TimestampPath: declaredTaskRules.TimestampPath,
}

var declaredTaskResultField = Field{
	Kind:          KindMap,
	Label:         "任务结果",
	Order:         2,
	Writable:      true,
	MergePolicy:   MergePolicyTaskFence,
	FencePath:     declaredTaskRules.FencePath,
	TimestampPath: declaredTaskRules.TimestampPath,
}

// declaredDocumentFields replaces the former canvasOperationFields /
// canvasOptionalOperationFields literals. Order preserves the original
// set_field emission sequence; Optional preserves the old wire compatibility.
var declaredDocumentFields = Fields{
	"title":            {Path: "title", Kind: KindString, Label: "画布标题", Order: 1, Writable: true},
	"projectId":        {Path: "projectId", Kind: KindString, Label: "项目 ID", Order: 2, Writable: true, Optional: true},
	"chatSessions":     {Path: "chatSessions", Kind: KindCollection, Label: "会话列表", Order: 3, Writable: true},
	"activeChatId":     {Path: "activeChatId", Kind: KindString, Label: "当前会话", Order: 4, Writable: true},
	"starterMode":      {Path: "starterMode", Kind: KindString, Label: "起始模式", Order: 5, Writable: true, Optional: true},
	"appearance":       {Path: "appearance", Kind: KindMap, Label: "外观", Order: 6, Writable: true, Optional: true},
	"backgroundMode":   {Path: "backgroundMode", Kind: KindString, Label: "背景模式", Order: 7, Writable: true},
	"showImageInfo":    {Path: "showImageInfo", Kind: KindBoolean, Label: "显示图片信息", Order: 8, Writable: true},
	"previsScenes":     {Path: "previsScenes", Kind: KindCollection, Label: "预演分镜", Order: 9, Writable: true},
	"timeline":         {Path: "timeline", Kind: KindMap, Label: "时间线", Order: 10, Writable: true, Optional: true},
	"idCounters":       {Path: "idCounters", Kind: KindMap, Label: "ID 计数器", Order: 11, Writable: true, MergePolicy: MergePolicyHighWater},
	"edgePresentation": {Path: "edgePresentation", Kind: KindMap, Label: "连线呈现", Order: 12, Writable: true, Optional: true},
}

func init() {
	for key, field := range declaredDocumentFields {
		if field.Path != key {
			panic("canvas document field path/key mismatch: " + key)
		}
		if err := validateDeclaredMergePolicy(field); err != nil {
			panic("canvas document field " + key + ": " + err.Error())
		}
	}
	for _, field := range []Field{declaredTaskTimestampField, declaredTaskResultField} {
		if err := validateDeclaredMergePolicy(field); err != nil {
			panic("canvas task field: " + err.Error())
		}
	}
	if !declaredTaskRules.IsResultPath(declaredTaskRules.FencePath) {
		panic("canvas task fence path is not a declared result path")
	}
}

// DocumentFields returns a defensive copy of the top-level set_field table.
func DocumentFields() Fields {
	return cloneDeclaredFieldMap(declaredDocumentFields)
}

// DocumentField resolves one declared top-level document field.
func DocumentField(name string) (Field, bool) {
	field, ok := declaredDocumentFields[name]
	return cloneDeclaredField(field), ok
}

// TaskRules returns a defensive copy of the task contract.
func TaskRules() TaskContract {
	contract := declaredTaskRules
	contract.ResultKeys = append([]string(nil), contract.ResultKeys...)
	return contract
}

// TaskTimestampField declares the lww-timestamp policy for task timestamps.
func TaskTimestampField() Field {
	return cloneDeclaredField(declaredTaskTimestampField)
}

// TaskResultField declares the task-fence policy for task observer results.
func TaskResultField() Field {
	return cloneDeclaredField(declaredTaskResultField)
}
