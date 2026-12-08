package capability

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"unicode/utf8"
)

// DirectoryVersion 是本构建唯一接受的冻结工具目录合同版本。旧版本必须发起
// 新一轮，而不是猜测迁移。
const DirectoryVersion = 2

// DirectoryView 是暴露给 Worker/前端的目录身份视图。
type DirectoryView struct {
	Version           int    `json:"version"`
	Hash              string `json:"hash"`
	DefinitionID      string `json:"definitionId,omitempty"`
	DefinitionVersion int    `json:"definitionVersion,omitempty"`
}

// 工具 schema 目录的字节预算。per-tool 上限先于总量检查，错误才能点名工具。
const (
	ToolSchemaTotalBudget   = 128000
	ToolSchemaPerToolBudget = 12000
)

// BudgetError 是工具目录超出字节预算的结构化结论。
type BudgetError struct {
	Budget     string
	Tool       string
	Actual     int
	Limit      int
	ToolTokens int
}

func (e *BudgetError) Error() string {
	target := "Agent 工具目录"
	if e.Tool != "" {
		target = "Agent 工具 " + e.Tool
	}
	return fmt.Sprintf("%s需要 %d 字节，上限 %d", target, e.Actual, e.Limit)
}

// DirectoryCost 校验每个工具与整张目录的字节预算，返回估算 Token 数。
// 工具 schema 以 JSON 原始字节传入，避免在 Agent 作用域导出未类型化 map。
func DirectoryCost(tools []json.RawMessage) (int, error) {
	raw, err := json.Marshal(tools)
	if err != nil {
		return 0, fmt.Errorf("工具目录无法序列化: %w", err)
	}
	for _, tool := range tools {
		if len(tool) > ToolSchemaPerToolBudget {
			return 0, &BudgetError{Budget: "tool_bytes", Tool: schemaName(tool), Actual: len(tool), Limit: ToolSchemaPerToolBudget}
		}
	}
	if len(raw) > ToolSchemaTotalBudget {
		return 0, &BudgetError{Budget: "directory_bytes", Actual: len(raw), Limit: ToolSchemaTotalBudget}
	}
	return EstimatedTokens(raw), nil
}

// DirectoryHash 计算冻结目录的稳定身份：目录字段 + 本轮工具 schema 表。
func DirectoryHash(snapshot Snapshot, tools []json.RawMessage) (string, error) {
	snapshot.DirectoryHash = ""
	raw, err := json.Marshal(struct {
		Capabilities Snapshot          `json:"capabilities"`
		Tools        []json.RawMessage `json:"tools"`
	}{snapshot, tools})
	if err != nil {
		return "", err
	}
	return TextDigest(string(raw)), nil
}

func schemaName(raw json.RawMessage) string {
	var schema map[string]any
	if err := json.Unmarshal(raw, &schema); err != nil {
		return ""
	}
	function, _ := schema["function"].(map[string]any)
	if function == nil {
		function = schema
	}
	name, _ := function["name"].(string)
	return name
}

// TextDigest 是单段文本的稳定身份（sha256，十六进制）。
func TextDigest(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// EstimatedTokens 故意对非 ASCII 文本保守：它是规划估算，不是上游分词器；
// 低估会让请求在到达 provider 后才失败。
func EstimatedTokens(value []byte) int {
	if len(value) == 0 {
		return 1
	}
	ascii, nonASCII := 0, 0
	for len(value) > 0 {
		r, size := utf8.DecodeRune(value)
		if r == utf8.RuneError && size == 1 {
			nonASCII++
			value = value[1:]
			continue
		}
		if r < 0x80 {
			ascii++
		} else {
			nonASCII++
		}
		value = value[size:]
	}
	return max(1, int(math.Ceil(float64(ascii)/4+float64(nonASCII)*1.5)))
}
