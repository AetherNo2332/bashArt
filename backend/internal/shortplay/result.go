package shortplay

import (
	"errors"
	"strings"

	"yingce/backend/internal/model"
)

// 结果回写身份的领域规则：控制面只把 ExecutionLease 交给写入器，job 与任务号的对应
// 关系不能靠调用方各写一份扫描逻辑。这里集中「按 taskId 找 job + 终态幂等」，
// 持久化仍由窄 Store 完成。
//
// 任务终态到 job 状态的真值表在 job_state.go；本文件只回答「这条结果该写给哪条 job、
// 是否已经收口」。

// ErrResultTaskRequired 表示写入器拿到了空任务号，无法定位结果归属。
var ErrResultTaskRequired = errors.New("shortplay: result task id is required")

// ErrResultJobNotFound 表示作品最近 job 窗口里没有绑定该任务的 job。调用方不得猜测，
// 按明确失败处理。
var ErrResultJobNotFound = errors.New("shortplay: job for task is not found")

// ResolveResultJob 在作品最近 job 列表中按任务号找回 job。done=true 表示该 job 已收口，
// 重复投递按幂等忽略；找到未收口 job 时返回 done=false 与 job 指针。
func ResolveResultJob(jobs []model.ShortplayJob, taskID string) (*model.ShortplayJob, bool, error) {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return nil, false, ErrResultTaskRequired
	}
	for index := range jobs {
		job := jobs[index]
		if strings.TrimSpace(job.TaskID) != taskID {
			continue
		}
		return &job, TerminalJobStatus(job.Status), nil
	}
	return nil, false, ErrResultJobNotFound
}
