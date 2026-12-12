package mediaflow

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/billing"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/logicalmodel"
)

type pinnedLogicalRoute = logicalmodel.PinnedRoute
type batch = cloudAgentMediaBatch

// Batch and BatchItem expose the existing checkpoint state without a second owner.
type Batch = cloudAgentMediaBatch
type BatchItem = cloudAgentMediaBatchItem
type cloudAgentMediaBatchArgs = canvasruntime.RunBatchArgs

const (
	cloudAgentMediaBatchMaxItems      = 40
	cloudAgentMediaBatchMaxRetries    = 2
	cloudAgentMediaBatchStateLimit    = 200 << 10
	cloudAgentMediaBatchLeaseLifetime = 24 * time.Hour
	cloudAgentMediaBatchTaskLease     = 30 * time.Minute
	cloudAgentMediaBatchPollInterval  = time.Second
	cloudAgentMediaBatchDefaultSlots  = 3
)

const (
	cloudAgentMediaBatchPhaseApproval   = "approval"
	cloudAgentMediaBatchPhaseCanary     = "canary"
	cloudAgentMediaBatchPhaseCanaryDone = "canary_done"
	cloudAgentMediaBatchPhaseRunning    = "running"
	cloudAgentMediaBatchPhaseDone       = "done"
)

const (
	cloudAgentMediaBatchItemPending   = "pending"
	cloudAgentMediaBatchItemSubmitted = "submitted"
	cloudAgentMediaBatchItemSucceeded = "succeeded"
	cloudAgentMediaBatchItemFailed    = "failed"
	cloudAgentMediaBatchItemCancelled = "cancelled"
)

// cloudAgentPiMediaBatchPauseText 是批次在后台执行时交给运行时的占位结果；
// 批次结束后由真实回执替换（见 cloudAgentToolResultIsPlaceholder）。
const cloudAgentPiMediaBatchPauseText = "批次正在后台执行，完成后会把结果发给你。"

var errCloudAgentMediaBatchWait = ErrWait

type cloudAgentMediaBatch struct {
	ID              string                     `json:"id"`
	CallID          string                     `json:"callId"`
	Mode            string                     `json:"mode"`
	ModelName       string                     `json:"modelName,omitempty"`
	Phase           string                     `json:"phase"`
	Concurrency     int                        `json:"concurrency"`
	Canary          bool                       `json:"canary,omitempty"`
	MaxRetries      int                        `json:"maxRetries"`
	CapMicrocredits int64                      `json:"capMicrocredits"`
	Items           []cloudAgentMediaBatchItem `json:"items"`
}

type cloudAgentMediaBatchItem struct {
	NodeID          string              `json:"nodeId"`
	Title           string              `json:"title,omitempty"`
	Arguments       string              `json:"arguments"`
	ResolvedHash    string              `json:"resolvedHash"`
	SpecHash        string              `json:"specHash"`
	Amount          int64               `json:"amountMicrocredits"`
	Duration        int                 `json:"durationSeconds,omitempty"`
	PinnedRoute     *pinnedLogicalRoute `json:"pinnedRoute,omitempty"`
	ResourceIDs     []string            `json:"resourceIds,omitempty"`
	Status          string              `json:"status"`
	TaskIDs         []string            `json:"taskIds,omitempty"`
	Attempts        int                 `json:"attempts,omitempty"`
	PromptChanged   bool                `json:"promptChanged,omitempty"`
	PreviousNodeIDs []string            `json:"previousNodeIds,omitempty"`
	Error           string              `json:"error,omitempty"`
}

func (b *cloudAgentMediaBatch) active() bool {
	return b.Active()
}

func (b *cloudAgentMediaBatch) Active() bool {
	return b != nil && (b.Phase == cloudAgentMediaBatchPhaseCanary || b.Phase == cloudAgentMediaBatchPhaseRunning)
}

func (item cloudAgentMediaBatchItem) taskID() string {
	return item.TaskID()
}

func (item cloudAgentMediaBatchItem) TaskID() string {
	if len(item.TaskIDs) == 0 {
		return ""
	}
	return item.TaskIDs[len(item.TaskIDs)-1]
}

func (b *cloudAgentMediaBatch) counts() map[string]int {
	counts := map[string]int{"total": len(b.Items)}
	for _, item := range b.Items {
		counts[item.Status]++
	}
	return counts
}

func (b *cloudAgentMediaBatch) inFlight() int {
	return b.InFlight()
}

func (b *cloudAgentMediaBatch) InFlight() int {
	if b == nil {
		return 0
	}
	count := 0
	for _, item := range b.Items {
		if item.Status == cloudAgentMediaBatchItemSubmitted {
			count++
		}
	}
	return count
}

func (b *cloudAgentMediaBatch) nextPending() int {
	for index, item := range b.Items {
		if item.Status == cloudAgentMediaBatchItemPending {
			if b.Phase == cloudAgentMediaBatchPhaseCanary && index != 0 {
				return -1
			}
			return index
		}
	}
	return -1
}

func decodeCloudAgentMediaBatchArgs(raw string) (cloudAgentMediaBatchArgs, error) {
	var args cloudAgentMediaBatchArgs
	if err := agenttool.DecodeJSONObject(raw, &args); err != nil {
		return args, cloudAgentJSONArgumentError(err)
	}
	args.Mode = strings.ToLower(strings.TrimSpace(args.Mode))
	if args.Mode != "image" && args.Mode != "video" && args.Mode != "audio" {
		return args, cloudAgentFieldError("mode", "invalid_value", "批量生成只支持 image、video 或 audio；同一批只能是一种模式")
	}
	if len(args.Items) == 0 {
		return args, cloudAgentFieldError("items", "required", "批量生成至少需要一个条目")
	}
	if len(args.Items) > cloudAgentMediaBatchMaxItems {
		return args, cloudAgentFieldError("items", "item_count", fmt.Sprintf("一批最多 %d 条，请拆成多批", cloudAgentMediaBatchMaxItems))
	}
	seen := map[string]bool{}
	for index, item := range args.Items {
		if err := validateCloudAgentID(item.NodeID, "占位节点 ID", 80); err != nil {
			return args, cloudAgentFieldError(fmt.Sprintf("items[%d].nodeId", index), "invalid_value", cloudAgentSafeToolError(err))
		}
		if seen[item.NodeID] {
			return args, cloudAgentFieldError(fmt.Sprintf("items[%d].nodeId", index), "duplicate", "同一批里每个占位节点只能出现一次")
		}
		seen[item.NodeID] = true
		if item.Duration < 0 || (item.Duration > 0 && args.Mode != "video") {
			return args, cloudAgentFieldError(fmt.Sprintf("items[%d].durationSeconds", index), "invalid_value", "只有视频条目可以单独设置时长")
		}
	}
	if args.Concurrency < 0 || args.Concurrency > 10 {
		return args, cloudAgentFieldError("concurrency", "invalid_value", "并发数必须在 1 到 10 之间")
	}
	if args.MaxRetries != nil && (*args.MaxRetries < 0 || *args.MaxRetries > cloudAgentMediaBatchMaxRetries) {
		return args, cloudAgentFieldError("maxRetriesPerItem", "invalid_value", fmt.Sprintf("每条最多重试 %d 次", cloudAgentMediaBatchMaxRetries))
	}
	return args, nil
}

func cloudAgentMediaBatchResourceIDs(input map[string]any) []string {
	ids := []string{}
	seen := map[string]bool{}
	for _, field := range []string{"referenceImages", "referenceVideos", "referenceAudios"} {
		for _, ref := range creationMaps(input[field]) {
			key := stringValue(ref["storageKey"])
			if !strings.HasPrefix(key, "resource:") {
				continue
			}
			id := strings.TrimPrefix(key, "resource:")
			if id != "" && !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
	}
	return ids
}

func cloudAgentCreditsLabel(micro int64) string {
	value := float64(micro) / float64(billing.CreditScale)
	text := strconv.FormatFloat(math.Round(value*100)/100, 'f', -1, 64)
	return text + " 积分"
}
