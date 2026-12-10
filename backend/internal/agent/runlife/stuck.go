package runlife

import (
	"fmt"
	"time"
)

const StuckAfter = 5 * time.Minute
const ConflictLogThreshold = 15

type Progress struct {
	CleanupPending bool
	Status         string
	LastEvent      time.Time
	BatchActive    bool
	TaskIDs        []string
}
type StuckPort struct {
	TaskActive func(string) (bool, error)
	Terminate  func(string) error
	Conflict   func(error) bool
	Log        func(string, ...any)
}

func HasLiveWork(progress Progress, active func(string) (bool, error)) bool {
	if progress.BatchActive {
		return true
	}
	if active == nil {
		return true
	}
	for _, id := range progress.TaskIDs {
		if id == "" {
			continue
		}
		running, err := active(id)
		if err != nil || running {
			return true
		}
	}
	return false
}
func TerminateStuck(runID string, progress Progress, now time.Time, port StuckPort) bool {
	if port.Terminate == nil || port.Conflict == nil || port.Log == nil {
		return false
	}
	if progress.CleanupPending || (progress.Status != "running" && progress.Status != "queued") {
		return false
	}
	if HasLiveWork(progress, port.TaskActive) {
		return false
	}
	idle := now.Sub(progress.LastEvent)
	if progress.LastEvent.IsZero() || idle < StuckAfter {
		return false
	}
	message := fmt.Sprintf("运行已 %.0f 分钟没有任何进展（既没有新事件、也没有在跑的任务），已判定为卡住并停止；可以重新发起", idle.Minutes())
	if err := port.Terminate(message); err != nil {
		if !port.Conflict(err) {
			port.Log("agent stuck cleanup %s: %v", runID, err)
		}
		return false
	}
	port.Log("agent scheduler: run=%s 判定卡死并收尾（最后一条事件在 %.0f 分钟前）", runID, idle.Minutes())
	return true
}
func NoteConflict(streak map[string]int, runID string, log func(string, ...any)) map[string]int {
	if streak == nil {
		streak = map[string]int{}
	}
	streak[runID]++
	if streak[runID] == ConflictLogThreshold && log != nil {
		log("agent scheduler: run=%s 连续 %d 次 CAS 冲突（另有写者持续占用该行），这一轮很可能卡住了", runID, streak[runID])
	}
	return streak
}
