package canvasruntime

import (
	"errors"
	"fmt"
	"strings"
	agentprewarm "yingce/backend/internal/agent/prewarm"
)

type PrewarmOutcome struct {
	Source  string
	Err     error
	Skipped bool
}

// prewarm 程序的失败判据与回执。
//
// 判据是 shell 语义：**最后一条非 skipped 的 step 必须 ok**。
//   - `cat a && cat b`：a 失败 → b 被跳过 → 最后一条非 skipped 是 a（failed）→ 失败；
//   - `cat a || cat b`：a 失败 → b 执行且成功 → 最后一条非 skipped 是 b（ok）→ 通过；
//   - `cat a; cat b`：b 的结果说了算（与 shell 的退出码一致）。
//
// 为什么不是「任一步失败就算失败」：那会把 `cat a || cat b` 这种合法兜底写法判死，
// 也与画布命令面自己的回执语义（逐步结果、整条命令只在无任何进展时算失败）冲突。
// 为什么不是「任一步成功就算成功」：预执行是「会话开工前先知道什么」，最后一条命令
// 失败说明创建方要的正文没拿到，会话不该带着半个前提开工。
//
// 只有两条判据来源：执行层给出的逐步结果（未脱敏）与编译/执行期错误。回执里的
// `steps` 已过 cloudAgentSafeToolError（长错误会变成通用文案），不能作为唯一依据。

// CloudAgentPrewarmProgramFailure 把一次程序执行的结果翻成可回给创建方的错误。
// 返回 nil 表示通过。
func CloudAgentPrewarmProgramFailure(program string, outcomes []PrewarmOutcome, execErr error) error {
	if failure := CloudAgentPrewarmOutcomeFailure(program, outcomes); failure != nil {
		return failure
	}
	if execErr == nil {
		return nil
	}
	// 编译失败 / 执行层整体报错（没有逐步结果）：程序只有一条语句时能直接点出它，
	// 多条语句却拿不到步号时只报原因——编一个步号反而会指错。
	step, command := 0, ""
	if statements, err := CloudAgentPrewarmProgramStatements(program); err == nil && len(statements) == 1 {
		step, command = 1, strings.TrimSpace(statements[0].Step.Source)
	}
	return CloudAgentPrewarmFailureError(step, command, CloudAgentPrewarmRawReason(execErr))
}

// CloudAgentPrewarmOutcomeFailure 按 shell 语义判逐步结果：最后一条非 skipped 的
// step 必须成功。
func CloudAgentPrewarmOutcomeFailure(program string, outcomes []PrewarmOutcome) error {
	generic := make([]agentprewarm.Outcome, len(outcomes))
	for index, outcome := range outcomes {
		generic[index] = agentprewarm.Outcome{Skipped: outcome.Skipped, Err: outcome.Err}
	}
	last, failed := agentprewarm.LastFailure(generic)
	if !failed {
		return nil
	}
	command := strings.TrimSpace(outcomes[last].Source)
	if command == "" {
		command = CloudAgentPrewarmProgramStatementSource(program, last+1)
	}
	return CloudAgentPrewarmFailureError(last+1, command, CloudAgentPrewarmRawReason(outcomes[last].Err))
}

// CloudAgentPrewarmRawReason 取错误的原文（画布命令面的报错本身就是给模型看的）。
//
// 刻意不走 cloudAgentSafeToolError：那条通道会把超过 500 字的错误整条换成通用文案，
// 而「路径不存在」正是带节点目录清单的长错误——换掉就等于把父会话唯一能照抄的修正
// 依据抹掉。脱敏在最后一步做：组装好的回执必须过 cloudAgentSafeUserMessage。
func CloudAgentPrewarmRawReason(err error) string {
	var appErr *AppError
	if errors.As(err, &appErr) && appErr != nil && strings.TrimSpace(appErr.Message) != "" {
		return appErr.Message
	}
	if reason := cloudAgentSafeToolError(err); reason != "" {
		return reason
	}
	return "程序执行失败"
}

// CloudAgentPrewarmProgramStatementSource 按 1 基步号取程序里的命令原文。
func CloudAgentPrewarmProgramStatementSource(program string, step int) string {
	if step <= 0 {
		return ""
	}
	statements, err := CloudAgentPrewarmProgramStatements(program)
	if err != nil || step > len(statements) {
		return ""
	}
	return strings.TrimSpace(statements[step-1].Step.Source)
}

// CloudAgentPrewarmFailureError 是统一的程序失败文案。
//
// 恢复路径必须写出来：失败发生在 CreateTask 之前，同名重试不会命中幂等重放，
// 会按修正后的程序重新创建——父会话据此改写而不是换一个 name 再建。
func CloudAgentPrewarmFailureError(step int, command, reason string) error {
	// 回执会被 cloudAgentSafeToolError 复核：含换行就会整条脱敏成通用文案，父会话
	// 便拿不到「改哪一步」。命令原文与原因都压成单行并截断，总长留在 500 rune 内。
	command = truncateRunes(CloudAgentPrewarmSingleLine(command), 120)
	reason = truncateRunes(CloudAgentPrewarmSingleLine(reason), 200)
	var message strings.Builder
	message.WriteString("prewarm 执行不通过，会话未创建")
	if step > 0 {
		fmt.Fprintf(&message, "：第 %d 步", step)
	}
	if command != "" {
		message.WriteString(" `" + command + "`")
	}
	message.WriteString(" —— " + reason + "。")
	message.WriteString("修正 prewarm 后用同一 name 重试（失败不会创建会话）。")
	if cloudAgentSafeUserMessage(message.String()) {
		return CloudAgentFieldError("prewarm", "invalid_value", message.String())
	}
	// 原文里有脱敏标记（URL / 反斜杠路径 / 疑似凭据）时不回显细节，但仍点明第几步：
	// 父会话至少知道是哪条命令要改。
	fallback := "prewarm 执行不通过，会话未创建"
	if step > 0 {
		fallback += fmt.Sprintf("：第 %d 步", step)
	}
	fallback += "。修正 prewarm 后用同一 name 重试（失败不会创建会话）。"
	return CloudAgentFieldError("prewarm", "invalid_value", fallback)
}

// CloudAgentPrewarmSingleLine 把多行文本压成一行：命令原文可能带 heredoc 正文，
// 错误原因也可能带换行。
func CloudAgentPrewarmSingleLine(text string) string {
	return agentprewarm.SingleLine(text)
}

// CloudAgentPrewarmProgramBudgetFailure 是程序结果超出总字节预算时的失败回执。
func CloudAgentPrewarmProgramBudgetFailure(budget int) error {
	return CloudAgentFieldError("prewarm", "invalid_value",
		fmt.Sprintf("prewarm 执行结果超出总字节预算（%d 字节），会话未创建。请缩小 prewarm 的读取范围（少读几份正文、或改用 head / grep 取需要的片段）后用同一 name 重试（失败不会创建会话）。",
			budget))
}

// CloudAgentPrewarmProgramSerializationFailure 是程序结果无法序列化时的失败回执。
func CloudAgentPrewarmProgramSerializationFailure() error {
	return CloudAgentFieldError("prewarm", "invalid_value",
		"prewarm 执行结果无法序列化，会话未创建。请改写 prewarm 命令（例如换成 cat / grep 这类输出纯文本的读命令）后用同一 name 重试（失败不会创建会话）。")
}
