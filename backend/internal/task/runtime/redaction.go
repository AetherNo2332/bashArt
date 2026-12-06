// Package taskruntime 是任务链路的计费与终态归属：计费状态迁移与核对策略、
// 终态业务策略、任务执行诊断与退款原因脱敏。执行编排（worker/lifecycle）仍由
// app 组合；本包不 import app，也不感知 CloudAgent runtime。
//
// 兑换码、充值和管理员人工核对仍属于 finance service；这里收敛的是任务
// 从排队、上游调用到终态这一条链路，避免 worker、provider 和终态协调器
// 各自决定如何退款或进入待核对。
package taskruntime

import (
	"strings"

	"yingce/backend/internal/redact"
)

// 用户可见文本（任务错误、退款原因、积分流水备注）会随 API 回传到浏览器，
// 不能出现上游地址。原始内容仍写入请求日志和任务诊断，管理员按需排查。
const (
	// LinkPlaceholder 是错误文本中隐藏链接的占位符，app 侧错误文案复用同一措辞。
	LinkPlaceholder = redact.UserLinkPlaceholder
	// HostPlaceholder 是错误文本中隐藏主机地址的占位符。
	HostPlaceholder = redact.UserHostPlaceholder
)

// RedactUpstreamAddress 隐藏文本里的上游 URL、IP 和网络操作地址。
// URL 复用请求明细的 [链接已隐藏] 约定，保持用户可见文案与后台日志同一套措辞。
func RedactUpstreamAddress(text string) string {
	if strings.TrimSpace(text) == "" {
		return text
	}
	return redact.UserText(text)
}
