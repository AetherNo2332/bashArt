package vision

import (
	"encoding/json"
	"fmt"
	"strings"
	"yingce/backend/internal/provider"
)

// Message contains only projection facts; original transcript values stay in the host.
type Message struct {
	Role    string
	Content string
	Parts   []Part
}
type Part struct {
	Index   int
	Kind    string
	URL     string
	Caption string
	Receipt json.RawMessage
	Stats   provider.VisionImageStats
}
type Replacement struct {
	MessageIndex int
	PartIndex    int
	Content      json.RawMessage
}
type Projection struct {
	Replacements  []Replacement
	AppendMessage json.RawMessage
}
type Budget struct {
	MaxImages int
	MaxCost   int
}
type inspection struct {
	Receipt     map[string]any
	ResourceSHA string
	ImageURL    string
	Summary     map[string]any
	CacheKey    string `json:"-"`
}
type pending struct {
	Inspection inspection
	Stats      provider.VisionImageStats
}

// PendingReceipt retains the original strict caption decoder, including partial
// results on a decode error. The host projects stats using its existing adapter.
func PendingReceipt(text string) json.RawMessage {
	receipt := map[string]any{}
	if start := strings.Index(text, "{"); start >= 0 {
		_ = json.Unmarshal([]byte(text[start:]), &receipt)
	}
	raw, _ := json.Marshal(receipt)
	return raw
}

// Project returns indexed changes, never a re-encoded canonical request.
func Project(messages []Message, budget Budget, delivered ...map[string]string) (Projection, json.RawMessage, error) {
	summaries := map[string]any{}
	for _, message := range messages {
		if message.Role != "tool" {
			continue
		}
		var receipt map[string]any
		if json.Unmarshal([]byte(message.Content), &receipt) == nil && receipt["visionCache"] != nil && receipt["imageAttached"] == false {
			summaries[stringValue(receipt["nodeId"])+":"+stringValue(receipt["sha256"])] = receipt["visionCache"]
		}
	}
	items := pendingItems(messages, summaries, delivered)
	batch := firstBatch(items, budget)
	admitted := map[string]string{}
	for _, item := range batch {
		admitted[item.ImageURL] = stringValue(item.Receipt["comparisonId"])
	}
	projection := Projection{}
	sent := map[string]bool{}
	for i, message := range messages {
		for _, part := range message.Parts {
			if part.Kind != "image_url" {
				continue
			}
			comparisonID := stringValue(cloudAgentImageReceipt(part.Caption)["comparisonId"])
			selected, exists := admitted[part.URL]
			if exists && selected == comparisonID && !sent[part.URL] {
				sent[part.URL] = true
				continue
			}
			projection.Replacements = append(projection.Replacements, Replacement{MessageIndex: i, PartIndex: part.Index, Content: json.RawMessage(`{"type":"text","text":"这张原图本次未附送；使用已保存的 SHA 摘要，尚无摘要的图片留待后续批次。"}`)})
		}
	}
	if len(items) > len(batch) {
		projection.AppendMessage = json.RawMessage(`{"role":"user","content":"本次仅附送当前识图批次。请先为每张已附送图片提交绑定 SHA 的结构化摘要，再继续处理剩余图片，不要提前结束任务。"}`)
	}
	raw, err := json.Marshal(batch)
	return projection, raw, err
}

func pendingItems(messages []Message, summaries map[string]any, delivered []map[string]string) []pending {
	var items []pending
	indexes := map[string]int{}
	for _, message := range messages {
		for _, part := range message.Parts {
			if part.Kind != "image_url" {
				continue
			}
			var receipt map[string]any
			_ = json.Unmarshal(part.Receipt, &receipt)
			if !cloudAgentVisionNeedsDelivery(receipt, summaries, delivered) {
				continue
			}
			item := pending{Inspection: inspection{Receipt: receipt, ResourceSHA: stringValue(receipt["sha256"]), ImageURL: part.URL}, Stats: part.Stats}
			if previous, exists := indexes[part.URL]; exists {
				items[previous] = item
			} else {
				indexes[part.URL] = len(items)
				items = append(items, item)
			}
		}
	}
	return items
}

func firstBatch(items []pending, budget Budget) []inspection {
	facts := make([]provider.VisionBatchItem, 0, len(items))
	first := map[string]inspection{}
	for _, item := range items {
		inspection := item.Inspection
		key := stringValue(inspection.Receipt["nodeId"]) + "\x00" + inspection.ResourceSHA
		if _, exists := first[key]; !exists {
			first[key] = inspection
		}
		facts = append(facts, provider.VisionBatchItem{NodeID: stringValue(inspection.Receipt["nodeId"]), SHA256: inspection.ResourceSHA, Stats: item.Stats})
	}
	batches := provider.PlanVisionBatches(facts, provider.VisionBatchBudget{MaxImages: budget.MaxImages, MaxCost: budget.MaxCost})
	if len(batches) == 0 {
		return nil
	}
	batch := make([]inspection, 0, len(batches[0]))
	for _, item := range batches[0] {
		batch = append(batch, first[item.NodeID+"\x00"+item.SHA256])
	}
	return batch
}

func cloudAgentVisionNeedsDelivery(receipt, summaries map[string]any, delivered []map[string]string) bool {
	key := stringValue(receipt["nodeId"]) + ":" + stringValue(receipt["sha256"])
	comparisonID := stringValue(receipt["comparisonId"])
	force := receipt["forceImage"] == true && (receipt["purpose"] == "compare" || receipt["purpose"] == "inspect") && comparisonID != "" && cloudAgentSHA256(stringValue(receipt["sha256"]))
	if force && len(delivered) > 1 && delivered[1][comparisonID] == stringValue(receipt["sha256"]) {
		force = false
	}
	if summaries[key] != nil && !force {
		return false
	}
	// An explicit comparison or refresh bypasses old summaries and SHA
	// delivery only until that exact tool call's image has been sent.
	if !force && len(delivered) > 0 && delivered[0] != nil {
		if sha := delivered[0][stringValue(receipt["nodeId"])]; sha != "" && sha == stringValue(receipt["sha256"]) {
			return false
		}
	}
	return true
}

func stringValue(value any) string {
	text := strings.TrimSpace(fmt.Sprint(value))
	if text == "<nil>" {
		return ""
	}
	return text
}
func cloudAgentSHA256(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, r := range value {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')) {
			return false
		}
	}
	return true
}
func cloudAgentImageReceipt(text string) map[string]any {
	start := strings.Index(text, "{")
	if start < 0 {
		return nil
	}
	var receipt map[string]any
	if json.NewDecoder(strings.NewReader(text[start:])).Decode(&receipt) != nil {
		return nil
	}
	return receipt
}
