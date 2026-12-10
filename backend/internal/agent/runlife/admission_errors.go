package runlife

import (
	"errors"
	"fmt"
	"yingce/backend/internal/kernel"
)

type StoreFailure int

const (
	StoreOther StoreFailure = iota
	StoreQuestionPending
	StoreStaleParent
	StoreConflict
	StoreActiveLimit
	StoreCredits
	StoreModelUnavailable
)

type StoreFailurePorts[V any] struct {
	Lookup             func() (Existing[V], error)
	StaleRead          func() (V, error)
	Fingerprint        string
	Classify           func(error) StoreFailure
	ActiveTaskLimit    int
	StaleParentMessage string
}

func ResolveStoreFailure[V any](p StoreFailurePorts[V], cause error) (value V, err error) {
	if p.Lookup == nil || p.Classify == nil {
		return value, ErrUnavailable
	}
	kind := p.Classify(cause)
	switch kind {
	case StoreQuestionPending:
		return value, &kernel.AppError{Status: 409, Code: 409, Message: cause.Error(), Cause: cause}
	case StoreStaleParent:
		existing, readErr := p.Lookup()
		if readErr == nil {
			if existing.Fingerprint != p.Fingerprint {
				return value, kernel.NewAppError(409, "幂等键已用于不同请求")
			}
			if p.StaleRead != nil {
				return p.StaleRead()
			}
			return replayStored(existing, p.Fingerprint, false)
		}
		return value, &kernel.AppError{Status: 409, Code: 409, Reason: "agent_conversation_stale_parent", Message: p.StaleParentMessage, Cause: cause}
	case StoreConflict:
		return value, &kernel.AppError{Status: 409, Code: 409, Message: "同一 Agent 对话已有新的活动运行，请刷新对话后继续", Cause: cause}
	case StoreActiveLimit:
		return value, kernel.WrapAppError(400, fmt.Sprintf("同时排队或运行的任务最多 %d 个，请等待已有任务完成", p.ActiveTaskLimit), cause)
	case StoreCredits:
		return value, kernel.WrapAppError(400, "积分不足，请先使用兑换码充值", cause)
	case StoreModelUnavailable:
		return value, kernel.WrapAppError(400, "所选模型已停用、归档或配置已更新，请重新选择", cause)
	}
	existing, readErr := p.Lookup()
	if readErr == nil {
		return replayStored(existing, p.Fingerprint, true)
	}
	return value, fmt.Errorf("cloud agent store: %w", cause)
}
func replayStored[V any](existing Existing[V], fingerprint string, requireNonempty bool) (value V, err error) {
	if (requireNonempty && existing.Fingerprint == "") || existing.Fingerprint != fingerprint {
		return value, kernel.NewAppError(409, "幂等键已用于不同请求")
	}
	if existing.Read == nil {
		return value, ErrUnavailable
	}
	return existing.Read()
}

// StoreErrors maps infrastructure identities, without importing their repository.
// Priority belongs to admission so joined errors classify identically everywhere.
type StoreErrors struct {
	QuestionPending, StaleParent, Conflict, ActiveLimit, Credits, ModelUnavailable error
}

func ClassifyStoreFailure(cause error, sentinels StoreErrors) StoreFailure {
	switch {
	case sentinels.QuestionPending != nil && errors.Is(cause, sentinels.QuestionPending):
		return StoreQuestionPending
	case sentinels.StaleParent != nil && errors.Is(cause, sentinels.StaleParent):
		return StoreStaleParent
	case sentinels.Conflict != nil && errors.Is(cause, sentinels.Conflict):
		return StoreConflict
	case sentinels.ActiveLimit != nil && errors.Is(cause, sentinels.ActiveLimit):
		return StoreActiveLimit
	case sentinels.Credits != nil && errors.Is(cause, sentinels.Credits):
		return StoreCredits
	case sentinels.ModelUnavailable != nil && errors.Is(cause, sentinels.ModelUnavailable):
		return StoreModelUnavailable
	default:
		return StoreOther
	}
}
