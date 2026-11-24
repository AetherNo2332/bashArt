package database

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	canvasdoc "yingce/backend/internal/canvas/document"
	"yingce/backend/internal/model"

	"gorm.io/gorm"
)

// 上游缺口最后一项：官方 v96 canvas_unified_text_nodes -> 本仓库 v129。
//
// 它不是建表，而是按画布作用域重写节点 JSON，所以单独成文件、单独一轮处理。
// 只处理「文档列」：画布本体、历史快照、Agent 变更前快照与创作批准基线。
// 事件日志与被计费的请求标识属于审计记录，绝不当作任意 JSON 递归改写。

const canvasNodeModelChecksum = "sha256:canvas-unified-text-nodes-v96"

// canvasMigrationBatch 是作用域游标与快照扫描的批大小。
const canvasMigrationBatch = 100

// canvasRevisionLimit 是能安全 +1 的版本号上限（JS 安全整数范围）。
const canvasRevisionLimit = 9007199254740990

const canvasUnifiedTextNodesVersion int64 = 129

func init() {
	schemaMigrations = append(schemaMigrations, migration{
		version:  canvasUnifiedTextNodesVersion,
		name:     "canvas_unified_text_nodes",
		checksum: canvasNodeModelChecksum,
		apply:    migrateCanvasNodeModel,
	})
}

func migrateCanvasNodeModel(tx *gorm.DB) error {
	tables := []string{}
	if tx.Migrator().HasTable(&model.CanvasProject{}) {
		tables = append(tables, "SELECT user_id, id AS canvas_id FROM canvas_projects")
	}
	if tx.Migrator().HasTable(&model.CanvasSnapshot{}) {
		tables = append(tables, "SELECT user_id, canvas_id FROM canvas_snapshots")
	}
	if tx.Migrator().HasTable(&model.CloudAgentCanvasMutation{}) {
		tables = append(tables, "SELECT user_id, canvas_id FROM cloud_agent_canvas_mutations")
	}
	if len(tables) > 0 {
		lastUser, lastCanvas := "", ""
		first := true
		for {
			var scopes []struct{ UserID, CanvasID string }
			query := tx.Table("(" + strings.Join(tables, " UNION ") + ") AS canvas_scopes").
				Order("user_id, canvas_id").Limit(canvasMigrationBatch)
			if !first {
				query = query.Where("user_id > ? OR (user_id = ? AND canvas_id > ?)", lastUser, lastUser, lastCanvas)
			}
			if err := query.Find(&scopes).Error; err != nil {
				return err
			}
			if len(scopes) == 0 {
				break
			}
			for _, scope := range scopes {
				if err := migrateCanvasNodeScope(tx, scope.UserID, scope.CanvasID); err != nil {
					return fmt.Errorf("画布 %q 统一节点迁移失败：%w", scope.CanvasID, err)
				}
			}
			last := scopes[len(scopes)-1]
			lastUser, lastCanvas, first = last.UserID, last.CanvasID, false
		}
	}
	return migrateCreationCanvasBaselines(tx)
}

// migrateCanvasNodeScope 迁移单个 (用户, 画布) 作用域。
//
// 哈希映射按作用域独立：撤销授权不能借用其它用户或其它文档的证明。
// 映射里只存哈希，不存整份文档。
func migrateCanvasNodeScope(tx *gorm.DB, userID, canvasID string) error {
	hashes := map[string]string{}
	changedBefore := map[string]bool{}
	changedScope := false
	normalize := func(raw string) (string, bool, error) {
		next, changed, err := canvasdoc.Canonicalize([]byte(raw))
		if err != nil {
			return "", false, err
		}
		if strings.TrimSpace(raw) != "" {
			var before, after map[string]any
			if err := json.Unmarshal([]byte(raw), &before); err != nil {
				return "", false, err
			}
			if err := json.Unmarshal(next, &after); err != nil {
				return "", false, err
			}
			nextHash := canvasdoc.SnapshotHash(after)
			for _, oldHash := range canvasMigrationSnapshotHashes(before) {
				// 同一原始哈希映射到不同结果说明推断不可靠，宁可拒绝也不猜。
				if existing, ok := hashes[oldHash]; ok && existing != nextHash {
					return "", false, fmt.Errorf("同一原始快照哈希对应不同迁移结果，拒绝推断撤销授权")
				}
				hashes[oldHash] = nextHash
			}
		}
		changedScope = changedScope || changed
		return string(next), changed, nil
	}
	if tx.Migrator().HasTable(&model.CanvasProject{}) {
		if err := migrateCanvasProjectRows(tx, userID, canvasID, normalize); err != nil {
			return err
		}
	}
	if err := migrateCanvasSnapshotRows(tx, userID, canvasID, normalize); err != nil {
		return err
	}
	if tx.Migrator().HasTable(&model.CloudAgentCanvasMutation{}) {
		if err := migrateCanvasMutationRows(tx, userID, canvasID, normalize, hashes, changedBefore, &changedScope); err != nil {
			return err
		}
	}
	return nil
}

// migrateCanvasProjectRows 重写画布本体：先做节点归一，再去掉 payload 里的
// revision（行是权威来源，客户端必须重新读取），更新时间戳，最后带版本号
// 做条件更新——期间发生并发写入就整体失败，而不是覆盖别人的修改。
func migrateCanvasProjectRows(tx *gorm.DB, userID, canvasID string, normalize func(string) (string, bool, error)) error {
	var rows []model.CanvasProject
	if err := tx.Where("user_id = ? AND id = ?", userID, canvasID).Find(&rows).Error; err != nil {
		return err
	}
	for _, row := range rows {
		next, changed, err := normalize(row.PayloadJSON)
		if err != nil {
			return fmt.Errorf("canvas_projects.payload_json: %w", err)
		}
		if !changed {
			continue
		}
		if row.Revision >= canvasRevisionLimit || row.Revision < 0 {
			return fmt.Errorf("画布版本超出安全递增范围")
		}
		var payload map[string]json.RawMessage
		if err := json.Unmarshal([]byte(next), &payload); err != nil {
			return err
		}
		delete(payload, "revision")
		now := time.Now().UTC()
		payload["updatedAt"], _ = json.Marshal(now)
		encoded, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		result := tx.Model(&model.CanvasProject{}).
			Where("id = ? AND user_id = ? AND revision = ?", row.ID, userID, row.Revision).
			Updates(map[string]any{"payload_json": string(encoded), "revision": row.Revision + 1, "updated_at": now})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return fmt.Errorf("画布迁移期间发生并发写入")
		}
	}
	return nil
}

// migrateCanvasSnapshotRows 重写历史快照：只改表示与字节数，
// 历史修订号、创建时间与资源保护行都保留身份。
func migrateCanvasSnapshotRows(tx *gorm.DB, userID, canvasID string, normalize func(string) (string, bool, error)) error {
	if !tx.Migrator().HasTable(&model.CanvasSnapshot{}) {
		return nil
	}
	var rows []model.CanvasSnapshot
	return tx.Where("user_id = ? AND canvas_id = ?", userID, canvasID).
		FindInBatches(&rows, canvasMigrationBatch, func(batch *gorm.DB, _ int) error {
			for _, row := range rows {
				next, changed, err := normalize(row.PayloadJSON)
				if err != nil {
					return fmt.Errorf("canvas_snapshots %q: %w", row.ID, err)
				}
				if !changed {
					continue
				}
				if err := tx.Model(&model.CanvasSnapshot{}).Where("id = ?", row.ID).
					UpdateColumns(map[string]any{"payload_json": next, "payload_bytes": len([]byte(next))}).Error; err != nil {
					return err
				}
			}
			return nil
		}).Error
}

// migrateCanvasMutationRows 迁移 Agent 变更记录的前快照哈希。
//
// 关键安全约束：拿不到可验证的原始哈希就不迁移任何内容；没有 after 文档能证明新哈希时，
// 保留快照供审计但把状态改成 not_undoable——绝不凭空发明撤销授权。
func migrateCanvasMutationRows(
	tx *gorm.DB, userID, canvasID string,
	normalize func(string) (string, bool, error),
	hashes map[string]string, changedBefore map[string]bool, changedScope *bool,
) error {
	var rows []model.CloudAgentCanvasMutation
	if err := tx.Where("user_id = ? AND canvas_id = ?", userID, canvasID).
		FindInBatches(&rows, canvasMigrationBatch, func(batch *gorm.DB, _ int) error {
			for _, row := range rows {
				if strings.TrimSpace(row.BeforeJSON) == "" {
					continue
				}
				next, changed, err := normalize(row.BeforeJSON)
				if err != nil {
					return fmt.Errorf("cloud_agent_canvas_mutations %q: %w", row.ID, err)
				}
				var before map[string]any
				if err := json.Unmarshal([]byte(row.BeforeJSON), &before); err != nil {
					return err
				}
				if !changed && row.BeforeSnapshotHash == canvasdoc.SnapshotHash(before) {
					continue
				}
				verified := false
				for _, oldHash := range canvasMigrationSnapshotHashes(before) {
					verified = verified || row.BeforeSnapshotHash == oldHash
				}
				if !verified {
					return fmt.Errorf("Agent 撤销快照 %q 的原始哈希不匹配，未迁移任何内容", row.ID)
				}
				changedBefore[row.ID], *changedScope = true, true
				updates := map[string]any{"before_snapshot_hash": hashes[row.BeforeSnapshotHash]}
				if changed {
					updates["before_json"] = next
				}
				if err := tx.Model(&model.CloudAgentCanvasMutation{}).Where("id = ?", row.ID).
					UpdateColumns(updates).Error; err != nil {
					return err
				}
			}
			return nil
		}).Error; err != nil {
		return err
	}
	if !*changedScope {
		return nil
	}
	rows = nil
	return tx.Where("user_id = ? AND canvas_id = ?", userID, canvasID).
		FindInBatches(&rows, canvasMigrationBatch, func(batch *gorm.DB, _ int) error {
			for _, row := range rows {
				if mapped, exists := hashes[row.AfterSnapshotHash]; exists {
					if mapped == row.AfterSnapshotHash {
						continue
					}
					if err := tx.Model(&model.CloudAgentCanvasMutation{}).Where("id = ?", row.ID).
						UpdateColumn("after_snapshot_hash", mapped).Error; err != nil {
						return err
					}
					continue
				}
				if row.Status == "applied" && changedBefore[row.ID] {
					if err := tx.Model(&model.CloudAgentCanvasMutation{}).Where("id = ?", row.ID).
						UpdateColumn("status", "not_undoable").Error; err != nil {
						return err
					}
				}
			}
			return nil
		}).Error
}

// canvasMigrationSnapshotHashes 复现两个历史哈希契约的别名：
// 5f359f2b 归一了顶层展示字段，8e8d78a5 之前还包含节点时间戳。
// 每个被接受的哈希仍然证明它自己的原文，别名必须限定在本作用域内使用。
func canvasMigrationSnapshotHashes(doc map[string]any) []string {
	withNodeTimestamps := make(map[string]any, len(doc))
	original := make(map[string]any, len(doc))
	for key, value := range doc {
		if key != "viewport" && key != "updatedAt" {
			original[key] = value
		}
		switch key {
		case "id", "viewport", "updatedAt", "revision", "createdAt":
			continue
		case "title", "projectId":
			if text, ok := value.(string); ok && strings.TrimSpace(text) == "" {
				continue
			}
		}
		withNodeTimestamps[key] = value
	}
	for _, key := range []string{"nodes", "connections"} {
		if value, exists := withNodeTimestamps[key]; !exists || value == nil {
			withNodeTimestamps[key] = []any{}
		}
	}
	hashes := []string{canvasdoc.SnapshotHash(doc)}
	for _, content := range []map[string]any{withNodeTimestamps, original} {
		// 这些 map 的值都来自合法 JSON 解码，与历史 creationHash 编码一致（含数值契约）。
		encoded, _ := json.Marshal(content)
		digest := sha256.Sum256(encoded)
		hashes = append(hashes, hex.EncodeToString(digest[:]))
	}
	return hashes
}

// migrateCreationCanvasBaselines 迁移创作记录的画布批准基线。
// 提案/请求摘要属于不可变权威，不是画布哈希，绝不改写。
func migrateCreationCanvasBaselines(tx *gorm.DB) error {
	if !tx.Migrator().HasTable(&model.CreationRun{}) {
		return nil
	}
	var rows []model.CreationRun
	return tx.Where("approved_canvas_json IS NOT NULL AND approved_canvas_json <> ?", "").
		FindInBatches(&rows, canvasMigrationBatch, func(batch *gorm.DB, _ int) error {
			for _, row := range rows {
				next, changed, err := canvasdoc.Canonicalize([]byte(row.ApprovedCanvasJSON))
				if err != nil {
					return fmt.Errorf("creation_runs %q 的画布批准基线无效：%w", row.ID, err)
				}
				if !changed {
					continue
				}
				if row.Revision >= canvasRevisionLimit || row.Revision < 0 {
					return fmt.Errorf("创作记录 %q 的版本超出安全递增范围", row.ID)
				}
				if err := tx.Model(&model.CreationRun{}).Where("id = ?", row.ID).
					UpdateColumns(map[string]any{"approved_canvas_json": string(next), "revision": row.Revision + 1}).Error; err != nil {
					return err
				}
			}
			return nil
		}).Error
}
