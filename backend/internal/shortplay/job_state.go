package shortplay

import "yingce/backend/internal/model"

// 短剧 job 与资产媒体状态机：任务终态到 job 状态、资产媒体状态只有一张真值表。
// 调度器只负责领取与调用，状态映射在这里收口，避免 extract / image / audio 各写一份。

// JobRun 是一轮 job 执行结果；Status 为空表示仍在途（下一 tick 继续读任务）。
type JobRun struct {
	Status    string
	LastError string
	Payload   string
}

// TaskOutcome 把任务行状态映射成 job 终态。terminal=false 表示任务仍在途，
// 调用方不应收口 job，也不应写资产媒体状态。
func TaskOutcome(status model.TaskStatus) (JobRun, bool) {
	switch status {
	case model.TaskStatusSucceeded:
		return JobRun{Status: JobSucceeded}, true
	case model.TaskStatusFailed, model.TaskStatusCancelled:
		return JobRun{Status: JobFailed}, true
	case model.TaskStatusSubmissionUncertain:
		return JobRun{Status: JobFailed, LastError: "上游提交结果待核对，未自动重发"}, true
	default:
		return JobRun{}, false
	}
}

// AssetMediaStatusForOutcome 返回任务终态对应的资产媒体状态。
// 成功由写产物路径推进为 ready；失败/取消/待核对统一落到 failed。
func AssetMediaStatusForOutcome(status model.TaskStatus) string {
	switch status {
	case model.TaskStatusSucceeded:
		return ImageReady
	case model.TaskStatusFailed, model.TaskStatusCancelled, model.TaskStatusSubmissionUncertain:
		return ImageFailed
	default:
		return ""
	}
}

// JobTaskType 返回某类 job 提交出来的任务类型，用于校验任务行与 job 的可信关联。
func JobTaskType(kind string) string {
	switch kind {
	case JobExtract:
		return "canvas_text"
	case JobAssetImage:
		return "canvas_image"
	case JobAssetAudio:
		return "canvas_audio"
	default:
		return ""
	}
}

// TerminalJobStatus 报告 job 状态是否已收口；重复投递按幂等处理。
func TerminalJobStatus(status string) bool {
	switch status {
	case JobSucceeded, JobFailed, JobCanceled:
		return true
	default:
		return false
	}
}
