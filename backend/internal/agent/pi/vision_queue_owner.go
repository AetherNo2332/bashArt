package pi

import (
	"encoding/json"
	"fmt"
)

// Only operation facts cross the owner boundary; persisted canvas state stays in the host.
type VisionGroupFacts struct {
	Images []VisionImageFacts
	Issue  string
}
type VisionQueuePlan struct {
	Indices []int
	Issue   string
}
type VisionDelivery struct {
	NodeID    string `json:"nodeId"`
	SHA256    string `json:"sha256"`
	Signature string `json:"signature"`
}
type VisionImageFacts struct {
	NodeID, SHA256, Purpose, URL string
	Cost                         int
}
type VisionBudget struct{ MaxImages, MaxCost int }

func VisionComparisonTargets(calls []ToolCall) map[string]bool {
	targets := map[string]bool{}
	for _, call := range calls {
		if call.Function.Name != "canvas_inspect_image" {
			continue
		}
		var args struct {
			NodeID  string `json:"nodeId"`
			Purpose string `json:"purpose"`
		}
		if json.Unmarshal([]byte(call.Function.Arguments), &args) == nil && args.Purpose == "compare" {
			targets[args.NodeID] = true
		}
	}
	return targets
}

func QueueVision(inspections []VisionImageFacts, targets map[string]bool) ([]VisionQueuePlan, bool) {
	var comparison VisionQueuePlan
	var ordinary []VisionQueuePlan
	compared, seen := map[string]bool{}, map[string]bool{}
	for index, item := range inspections {
		if item.Purpose != "compare" {
			key := item.NodeID + "\x00" + item.SHA256
			if !seen[key] {
				ordinary = append(ordinary, VisionQueuePlan{Indices: []int{index}})
				seen[key] = true
			}
			continue
		}
		if !compared[item.NodeID] {
			comparison.Indices = append(comparison.Indices, index)
			compared[item.NodeID] = true
		}
	}
	var queue []VisionQueuePlan
	if len(targets) > 0 {
		if len(compared) < 2 || len(compared) != len(targets) {
			comparison.Indices = nil
			comparison.Issue = "对比未附图：请在同一工具批次为所有待对比节点请求 purpose=compare，且所有图片都须可读取。"
		}
		queue = append(queue, comparison)
	}
	for _, group := range ordinary {
		if comparison.Issue != "" || !compared[inspections[group.Indices[0]].NodeID] {
			queue = append(queue, group)
		}
	}
	return queue, len(ordinary) > 0 || len(comparison.Indices) > 0 || comparison.Issue != ""
}

type VisionImagePosition struct{ Group, Image int }

func SelectVisionTail(groups []VisionGroupFacts, budget VisionBudget, usedImages, usedCost int, validate func(int) string) (batch []VisionImagePosition, notes []string, consumed int) {
	if validate == nil {
		return nil, []string{ErrOwnerUnavailable.Error()}, 0
	}
	for groupIndex, group := range groups {
		groupCost := 0
		for _, item := range group.Images {
			groupCost += item.Cost
		}
		issue := validate(groupIndex)
		switch {
		case issue != "":
			notes = append(notes, issue)
		case len(group.Images) > budget.MaxImages || groupCost > budget.MaxCost:
			notes = append(notes, fmt.Sprintf("本组未附图：需同批发送 %d 张、成本 %d，当前单次最多 %d 张、成本 %d。请说明限制或改用支持该批次的渠道。", len(group.Images), groupCost, budget.MaxImages, budget.MaxCost))
		case usedImages+len(group.Images) > budget.MaxImages || usedCost+groupCost > budget.MaxCost:
			if len(batch) > 0 {
				return batch, append(notes, "还有图片待后续批次附送，本次仅依据实际随请求提供的图片观察。"), consumed
			}
			notes = append(notes, "本组未附图：请求中的其他图片占用了预算，无法同时发送本组全部图片。")
		default:
			for index := range group.Images {
				batch = append(batch, VisionImagePosition{Group: groupIndex, Image: index})
			}
			usedImages += len(group.Images)
			usedCost += groupCost
		}
		consumed++
	}
	return batch, notes, consumed
}

func SettleVisionProjection(queueLength, projected int, images []VisionDelivery, accepted bool, deliver func(VisionDelivery)) int {
	if !accepted || deliver == nil {
		return 0
	}
	for _, image := range images {
		deliver(image)
	}
	return max(0, min(projected, queueLength))
}

type VisionBinding struct {
	StorageKey string
	Bytes      int64
}
type VisionVerificationPorts struct {
	Count        func(string) int
	Read         func(string) (VisionBinding, error)
	ValidateSize func(int64, int64) error
}

func VerifyVisionGroup(group VisionGroupFacts, maxBytes int64, maxInspections int, p VisionVerificationPorts) string {
	if p.Count == nil || p.Read == nil || p.ValidateSize == nil {
		return ErrOwnerUnavailable.Error()
	}
	for _, item := range group.Images {
		id := item.NodeID
		if p.Count(id) >= maxInspections {
			return fmt.Sprintf("本组未附图：节点 %s 已达到本轮附图上限。", id)
		}
		ref, err := p.Read(id)
		if err != nil || ref.StorageKey != item.URL {
			return fmt.Sprintf("本组未附图：节点 %s 的图片已更换、解绑或不可用。需要观察时请重新读取目标节点。", id)
		}
		if p.ValidateSize(ref.Bytes, maxBytes) != nil {
			return fmt.Sprintf("本组未附图：节点 %s 超出当前渠道图片大小限制或大小不可用。", id)
		}
	}
	return group.Issue
}
