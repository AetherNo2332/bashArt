// Package agentmemory 是 internal/agent/memory 的兼容门面。
//
// 长期记忆条目的纯规则已迁入 internal/agent/memory；本包只保留旧导入面的
// 常量与单 return 转发，保持"根包纯规则、不 import repository/database/document"
// 的边界，不再承载实现。新代码应直接使用 internal/agent/memory。
package agentmemory

import (
	"time"

	agentmemorycore "yingce/backend/internal/agent/memory"
	"yingce/backend/internal/model"
)

const (
	// DefaultCapacity 是单用户记忆文档的默认字符容量。
	DefaultCapacity = agentmemorycore.DefaultCapacity
	// EntryMaxRunes 是单条记忆的默认字符上限。
	EntryMaxRunes = agentmemorycore.EntryMaxRunes
	// EntriesMax 是单用户记忆文档的条数上限。
	EntriesMax = agentmemorycore.EntriesMax
	// LessonImportSource 标记从旧版经验库导入的条目。
	LessonImportSource = agentmemorycore.LessonImportSource
)

// NormalizeText 规范空白。
func NormalizeText(text string) string {
	return agentmemorycore.NormalizeText(text)
}

// ValidateText 规范空白并做长度、隐形字符和泄露检查。
func ValidateText(raw, label string) (string, error) {
	return agentmemorycore.ValidateText(raw, label)
}

// Fingerprint 忽略大小写、空白和常见标点，用于识别重复条目。
func Fingerprint(text string) string {
	return agentmemorycore.Fingerprint(text)
}

// Duplicate 报告 text 是否与现有条目重复。
func Duplicate(entries []model.AgentMemoryEntry, text, exceptID string) bool {
	return agentmemorycore.Duplicate(entries, text, exceptID)
}

// CharCount 统计现有条目的字符总量。
func CharCount(entries []model.AgentMemoryEntry) int {
	return agentmemorycore.CharCount(entries)
}

// Hash 返回记忆文档正文的 SHA-256 十六进制摘要。
func Hash(raw []byte) string {
	return agentmemorycore.Hash(raw)
}

// EntryID 按分节与序号生成条目 ID。
func EntryID(section string, seq int64) string {
	return agentmemorycore.EntryID(section, seq)
}

// NextSeq 取文档计数与现有 ID 最大序号中较大者。
func NextSeq(docSeq int64, entries []model.AgentMemoryEntry) int64 {
	return agentmemorycore.NextSeq(docSeq, entries)
}

// TruncateRunes 规范空白后截到 limit 个字符。
func TruncateRunes(text string, limit int) string {
	return agentmemorycore.TruncateRunes(text, limit)
}

// LessonText 把一条旧经验写成一条记忆。
func LessonText(lesson model.AgentLesson) string {
	return agentmemorycore.LessonText(lesson)
}

// LessonSection 返回旧经验导入后的分节。
func LessonSection(lesson model.AgentLesson) string {
	return agentmemorycore.LessonSection(lesson)
}

// AppendLessons 把已批准经验追加到现有条目之后。
func AppendLessons(existing []model.AgentMemoryEntry, nextSeq int64, lessons []model.AgentLesson, capacity int, now time.Time) ([]model.AgentMemoryEntry, int64) {
	return agentmemorycore.AppendLessons(existing, nextSeq, lessons, capacity, now)
}
