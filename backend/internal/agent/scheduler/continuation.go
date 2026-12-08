package scheduler

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"
)

const (
	// ContinuationHeaderRunes / ContinuationFooterRunes are the fixed prompt
	// overhead; the remaining budget is shared with the run prompt limit.
	ContinuationHeaderRunes = 160
	ContinuationFooterRunes = 90
	// ContinuationTaskIdentityRunes reserves room for index, taskId, nodeId,
	// mode and status. taskId and nodeId are both capped at 80 runes.
	ContinuationTaskIdentityRunes   = 240
	continuationTaskTitleRunes      = 48
	continuationTaskDetailRunes     = 160
	continuationMinInstructionRunes = 200
)

// ContinuationBatch is the terminal state of one generation batch.
type ContinuationBatch struct {
	ID            string
	ExpectedTasks int
	TerminalTasks int
	ResultsJSON   string
	Instruction   string
}

// ContinuationTask is one task row rendered into the continuation prompt.
type ContinuationTask struct {
	TaskID string
	NodeID string
	Mode   string
	Title  string
	Status string
}

// InstructionLimit returns how many instruction runes fit for a batch. The
// instruction plus header, footer and every task identity line must fit the
// same run prompt limit, so only batches that can be admitted are accepted.
func InstructionLimit(promptMaxRunes, expectedTasks int) int {
	if promptMaxRunes <= 0 {
		return 0
	}
	if expectedTasks < 0 {
		expectedTasks = 0
	}
	limit := promptMaxRunes - ContinuationHeaderRunes - ContinuationFooterRunes - expectedTasks*ContinuationTaskIdentityRunes
	if limit < continuationMinInstructionRunes {
		return continuationMinInstructionRunes
	}
	return limit
}

// BuildPrompt renders the internal continuation message. Tasks are sorted by
// taskId so retries produce the same prompt. Every degradation level keeps all
// task identities: the model must always be able to fetch each task by ID.
func BuildPrompt(batch ContinuationBatch, tasks []ContinuationTask, promptMaxRunes int) string {
	if promptMaxRunes <= 0 {
		promptMaxRunes = 16000
	}
	results := map[string]json.RawMessage{}
	if batch.ResultsJSON != "" {
		_ = json.Unmarshal([]byte(batch.ResultsJSON), &results)
	}
	tasks = sortedTasks(tasks)
	header := fmt.Sprintf("[系统生成结果] 这是你在上一轮提交的生成任务结果，不是用户新消息。\n批次：%s；任务数：%d；已终态：%d。\n", batch.ID, batch.ExpectedTasks, batch.TerminalTasks)
	footer := "请按以下指令继续：\n" + batch.Instruction + "\n失败、取消或缺失的任务只报告原因，不要自动重新提交付费生成。"
	// 指令在 finish_run 已按同一预算校验；这里再兜一次底，防止历史批次或人工
	// 改库把永远无法准入的提示词写进队列。
	if over := runeCount(header) + runeCount(footer) - promptMaxRunes; over > 0 {
		footer = truncateRunes(footer, max(0, runeCount(footer)-over))
	}
	budget := promptMaxRunes - runeCount(header) - runeCount(footer)
	// 逐级降级，但每一级都保留全部任务身份：先丢结果明细，再缩短标题，最后只留
	// taskId/nodeId/status。任何一级都不会整行省略任务，否则模型无法按 taskId 取回。
	for _, mode := range []struct{ title, detail int }{
		{continuationTaskTitleRunes, continuationTaskDetailRunes},
		{continuationTaskTitleRunes, 0},
		{0, 0},
	} {
		if lines := taskLines(tasks, results, mode.title, mode.detail); totalRunes(lines) <= budget {
			return header + strings.Join(lines, "") + footer
		}
	}
	// 任务数量超过身份行预算时（正常预算远达不到），列出全部 taskId 供逐条取回，
	// 再不够才截断并以批次 ID 明示剩余范围。
	lines := taskIDLines(tasks)
	if totalRunes(lines) > budget {
		lines = append(truncateTaskIDs(tasks, budget), fmt.Sprintf("其余 taskId 见批次 %s 的任务明细。\n", batch.ID))
	}
	return header + strings.Join(lines, "") + footer
}

func sortedTasks(tasks []ContinuationTask) []ContinuationTask {
	ordered := append([]ContinuationTask(nil), tasks...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].TaskID < ordered[j].TaskID })
	return ordered
}

func taskLines(tasks []ContinuationTask, results map[string]json.RawMessage, titleRunes, detailRunes int) []string {
	lines := make([]string, 0, len(tasks))
	for index, task := range tasks {
		var outcome struct {
			Status  string `json:"status"`
			Summary string `json:"summary"`
			Error   string `json:"error"`
		}
		_ = json.Unmarshal(results[task.TaskID], &outcome)
		label := strings.TrimSpace(task.Title)
		if label == "" {
			label = task.Mode
		}
		if titleRunes > 0 {
			label = truncateRunes(label, titleRunes)
		} else {
			label = ""
		}
		var line strings.Builder
		if label != "" {
			fmt.Fprintf(&line, "%d. %s（taskId %s，nodeId %s，mode %s）：%s", index+1, label, task.TaskID, task.NodeID, task.Mode, firstNonEmpty(outcome.Status, "terminal"))
		} else {
			fmt.Fprintf(&line, "%d. taskId %s，nodeId %s，mode %s：%s", index+1, task.TaskID, task.NodeID, task.Mode, firstNonEmpty(outcome.Status, "terminal"))
		}
		if detailRunes > 0 {
			if outcome.Summary != "" {
				line.WriteString("；" + truncateRunes(outcome.Summary, detailRunes))
			}
			if outcome.Error != "" {
				line.WriteString("；错误：" + truncateRunes(outcome.Error, detailRunes))
			}
		}
		line.WriteString("\n")
		lines = append(lines, line.String())
	}
	return lines
}

// taskIDLines 是最后的降级形态：只保留 taskId 与状态，确保每个任务都能被逐条取回。
func taskIDLines(tasks []ContinuationTask) []string {
	lines := make([]string, 0, len(tasks))
	for index, task := range tasks {
		lines = append(lines, fmt.Sprintf("%d. taskId %s：%s\n", index+1, task.TaskID, firstNonEmpty(task.Status, "terminal")))
	}
	return lines
}

// truncateTaskIDs 只用于任务数量本身超出提示词预算的极端情况：尽量多列 taskId，
// 剩余部分由批次 ID 指向任务明细。
func truncateTaskIDs(tasks []ContinuationTask, budget int) []string {
	kept := []string{}
	used := 0
	for _, line := range taskIDLines(tasks) {
		if used+runeCount(line) > budget {
			break
		}
		kept = append(kept, line)
		used += runeCount(line)
	}
	return kept
}

func runeCount(value string) int { return utf8.RuneCountInString(value) }

func totalRunes(values []string) int {
	total := 0
	for _, value := range values {
		total += runeCount(value)
	}
	return total
}

func truncateRunes(value string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit])
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
