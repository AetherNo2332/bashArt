package mediaflow

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"strings"
	"time"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/kernel"
)

// PersistVisionCache joins the caller transaction. Content identity must still
// match the bytes observed; queued/delivered evidence is validated by the caller.
func (r *Runtime) PersistVisionCache(userID, canvasID string, inspection Inspection) error {
	if r == nil || missing(r.deps.BoundTransaction) || missing(r.deps.Resources) {
		return ErrUnavailable
	}
	tx := r.deps.BoundTransaction
	document, err := tx.Documents().ReadDocument(userID, canvasID)
	if err != nil {
		return err
	}
	doc, err := object(document.Raw)
	if err != nil {
		return err
	}
	receipt, err := object(inspection.Receipt)
	if err != nil {
		return err
	}
	nodes, err := creationObjects(doc["nodes"])
	if err != nil {
		return err
	}
	target := nodes[text(receipt["nodeId"])]
	if target == nil {
		return kernel.BadAuthRequest("图片节点已不存在，无法保存识图摘要")
	}
	raw, err := json.Marshal(target)
	if err != nil {
		return err
	}
	reference, _, err := tx.References().Reference(userID, document.ProjectID, raw)
	if err != nil {
		return err
	}
	ref, err := object(reference)
	if err != nil {
		return err
	}
	currentSHA, err := r.resourceSHA(userID, text(ref["storageKey"]))
	if err != nil {
		return err
	}
	if currentSHA != inspection.ResourceSHA {
		return kernel.BadAuthRequest("图片在识别期间发生变化，旧识图摘要未写入")
	}
	summary, err := normalizeVisionSummary(inspection.Summary)
	if err != nil {
		return err
	}
	metadata, _ := target["metadata"].(map[string]any)
	if metadata == nil {
		metadata = map[string]any{}
		target["metadata"] = metadata
	}
	metadata["visionCache"] = map[string]any{"version": 1, "sha256": currentSHA, "stale": false, "summary": summary, "updatedAt": time.Now().UTC().Format(time.RFC3339Nano)}
	desired, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	return tx.SaveDocument(document, desired)
}
func (r *Runtime) resourceSHA(userID, storageKey string) (string, error) {
	id := strings.TrimPrefix(storageKey, "resource:")
	if id == "" || id == storageKey {
		return "", kernel.BadAuthRequest("图片资源引用无效")
	}
	reader, err := r.deps.Resources.Open(userID, id)
	if err != nil {
		return "", err
	}
	if missing(reader) {
		return "", ErrUnavailable
	}
	defer reader.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, io.LimitReader(reader, 64*1024*1024)); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}
func normalizeVisionSummary(raw json.RawMessage) (map[string]any, error) {
	if len(raw) > 16*1024 {
		return nil, kernel.BadAuthRequest("识图摘要过长或格式无效")
	}
	if err := canvasruntime.ValidateCloudAgentToolArguments(canvasruntime.CloudAgentVisionSummarySchema(), string(raw)); err != nil {
		return nil, err
	}
	summary, err := object(raw)
	if err != nil {
		return nil, err
	}
	short := kernel.TruncateRunes(strings.TrimSpace(text(summary["short"])), 1200)
	detailed, ok := summary["detailed"].(map[string]any)
	if short == "" || !ok {
		return nil, kernel.BadAuthRequest("识图摘要必须包含 short 和 detailed")
	}
	kept := map[string]any{}
	for _, key := range []string{"subjects", "composition", "lighting", "color", "style", "text", "uncertainties"} {
		if value, exists := detailed[key]; exists {
			kept[key] = value
		}
	}
	return map[string]any{"short": short, "detailed": kept}, nil
}

func DecodeVisionCache(raw json.RawMessage) (json.RawMessage, bool) {
	node, err := object(raw)
	if err != nil {
		return nil, false
	}
	cache, ok := inspectionCache(node)
	if !ok {
		return nil, false
	}
	metadata, _ := node["metadata"].(map[string]any)
	encoded, err := json.Marshal(metadata["visionCache"])
	_ = cache
	return encoded, err == nil
}
