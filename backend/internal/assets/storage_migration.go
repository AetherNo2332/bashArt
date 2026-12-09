package assets

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/storage"
)

func (s *LegacyStorageMigrator) MigrateLegacyStorage() (storage.StorageMigrationSummary, error) {
	if s == nil || storage.NilPort(s.store) || storage.NilPort(s.media) {
		return storage.StorageMigrationSummary{}, storage.ErrUnavailable
	}
	if !storage.MigrationSupported(s.store.Dialect()) {
		return storage.StorageMigrationSummary{}, nil
	}
	plan := storage.BuildStorageMigrationPlan(s.dataDir, time.Now())
	if storage.MigrationCompleted(plan.MarkerPath) {
		return storage.StorageMigrationSummary{}, nil
	}
	if err := os.MkdirAll(plan.BackupDir, 0o750); err != nil {
		return storage.StorageMigrationSummary{}, err
	}
	if err := s.store.BackupSQLite(plan.BackupPath); err != nil {
		return storage.StorageMigrationSummary{}, fmt.Errorf("备份数据库失败：%w", err)
	}
	summary := storage.StorageMigrationSummary{Backup: plan.BackupPath}
	var err error
	if summary.Tasks, err = s.migrateLegacyTasks(); err != nil {
		return summary, err
	}
	if summary.Assets, err = s.migrateLegacyAssets(); err != nil {
		return summary, err
	}
	if summary.Projects, err = s.migrateLegacyCanvases(); err != nil {
		return summary, err
	}
	if err := s.store.CleanupDuplicateTaskPayloads(); err != nil {
		return summary, err
	}
	if err := s.store.Vacuum(); err != nil {
		return summary, err
	}
	if err := os.WriteFile(plan.MarkerPath, []byte(time.Now().UTC().Format(time.RFC3339)), 0o640); err != nil {
		return summary, err
	}
	return summary, nil
}

// Count only completed writes. On failure the caller retains the same partial
// summary and leaves the marker absent so the next startup can resume scanning.
func (s *LegacyStorageMigrator) migrateLegacyTasks() (int, error) {
	tasks, err := s.store.AllTasks()
	if err != nil {
		return 0, err
	}
	count := 0
	for index := range tasks {
		changed, err := s.migrateLegacyTask(&tasks[index])
		if err != nil {
			return count, err
		}
		if changed {
			count++
		}
	}
	return count, nil
}

func (s *LegacyStorageMigrator) migrateLegacyTask(task *model.Task) (bool, error) {
	input, inputChanged, err := s.migrateLegacyTaskMedia(task, task.InputJSON, "输入")
	if err != nil {
		return false, err
	}
	task.InputJSON = input
	result, resultChanged, err := s.migrateLegacyTaskMedia(task, task.ResultJSON, "结果")
	if err != nil {
		return false, err
	}
	task.ResultJSON = result
	protected, err := s.protectLegacyTaskInput(task)
	if err != nil {
		return false, err
	}
	changed := inputChanged || resultChanged || protected != task.InputJSON
	task.InputJSON = protected
	if task.Status == "succeeded" {
		compacted := s.media.PublicTaskInputJSON(task.InputJSON)
		if compacted != task.InputJSON {
			task.InputJSON = compacted
			changed = true
		}
	}
	if !changed {
		return false, nil
	}
	if err := s.store.SaveLegacyTask(task); err != nil {
		return false, err
	}
	return true, nil
}

// Input and result share the legacy media conversion rule; the field label is
// retained in every error so callers receive the original diagnostic text.
func (s *LegacyStorageMigrator) migrateLegacyTaskMedia(task *model.Task, raw, field string) (string, bool, error) {
	if !strings.Contains(raw, "data:") {
		return raw, false, nil
	}
	var value map[string]any
	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		return "", false, fmt.Errorf("解析任务 %s 的旧%s失败：%w", task.ID, field, err)
	}
	stored, err := s.persistLegacy(task.UserID, value)
	if err != nil {
		return "", false, fmt.Errorf("迁移任务 %s 的旧%s媒体失败：%w", task.ID, field, err)
	}
	encoded, err := json.Marshal(stored)
	if err != nil {
		return "", false, fmt.Errorf("序列化任务 %s 的迁移%s失败：%w", task.ID, field, err)
	}
	return string(encoded), true, nil
}

// Parsing, protection and encoding fail closed before a migration marker can
// be written. Empty inputs retain their exact original whitespace.
func (s *LegacyStorageMigrator) protectLegacyTaskInput(task *model.Task) (string, error) {
	if strings.TrimSpace(task.InputJSON) == "" {
		return task.InputJSON, nil
	}
	var protected any
	if err := json.Unmarshal([]byte(task.InputJSON), &protected); err != nil {
		return "", fmt.Errorf("解析任务 %s 的输入以执行密钥保护失败：%w", task.ID, err)
	}
	if err := s.protectSecrets(&protected); err != nil {
		return "", fmt.Errorf("保护任务 %s 的输入密钥失败：%w", task.ID, err)
	}
	encoded, err := json.Marshal(protected)
	if err != nil {
		return "", fmt.Errorf("序列化任务 %s 的脱敏输入失败：%w", task.ID, err)
	}
	return string(encoded), nil
}

func (s *LegacyStorageMigrator) migrateLegacyAssets() (int, error) {
	rows, err := s.store.AllAssets()
	if err != nil {
		return 0, err
	}
	count := 0
	for index := range rows {
		changed, err := s.migrateLegacyAsset(&rows[index])
		if err != nil {
			return count, err
		}
		if changed {
			count++
		}
	}
	return count, nil
}

func (s *LegacyStorageMigrator) migrateLegacyAsset(asset *model.Asset) (bool, error) {
	if !strings.Contains(asset.PayloadJSON, "data:") {
		return false, nil
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(asset.PayloadJSON), &payload); err != nil {
		return false, fmt.Errorf("解析素材 %s 的旧载荷失败：%w", asset.ID, err)
	}
	stored, err := s.persistLegacy(asset.UserID, payload)
	if err != nil {
		return false, fmt.Errorf("迁移素材 %s 的旧媒体失败：%w", asset.ID, err)
	}
	encoded, err := json.Marshal(stored)
	if err != nil {
		return false, fmt.Errorf("序列化素材 %s 的迁移载荷失败：%w", asset.ID, err)
	}
	asset.PayloadJSON = string(encoded)
	if err := s.store.SaveLegacyAsset(asset); err != nil {
		return false, err
	}
	return true, nil
}

func (s *LegacyStorageMigrator) migrateLegacyCanvases() (int, error) {
	rows, err := s.store.LegacyCanvases()
	if err != nil {
		return 0, err
	}
	count := 0
	for _, canvas := range rows {
		changed, err := s.migrateLegacyCanvas(canvas)
		if err != nil {
			return count, err
		}
		if changed {
			count++
		}
	}
	return count, nil
}

func (s *LegacyStorageMigrator) migrateLegacyCanvas(canvas LegacyCanvas) (bool, error) {
	raw, err := s.store.LegacyCanvasDocument(canvas)
	// Preserve the existing migration's skip behavior for unreadable documents.
	if err != nil || !strings.Contains(string(raw), "data:") {
		return false, nil
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return false, fmt.Errorf("解析画布项目 %s 的旧载荷失败：%w", canvas.ID, err)
	}
	stored, err := s.persistLegacy(canvas.UserID, payload)
	if err != nil {
		return false, fmt.Errorf("迁移画布项目 %s 的旧媒体失败：%w", canvas.ID, err)
	}
	if err := s.saveCanvas(canvas, payload, stored); err != nil {
		return false, err
	}
	return true, nil
}

func (s *LegacyStorageMigrator) persistLegacy(userID string, value map[string]any) (map[string]any, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	raw, err = s.media.PersistLegacyGeneratedMediaRaw(userID, raw)
	if err != nil {
		return nil, err
	}
	var result map[string]any
	if err = json.Unmarshal(raw, &result); err != nil {
		return nil, err
	}
	return result, nil
}
func (s *LegacyStorageMigrator) protectSecrets(value *any) error {
	raw, err := json.Marshal(*value)
	if err != nil {
		return err
	}
	raw, err = s.media.ProtectTaskSecretsRaw(raw)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, value)
}
func (s *LegacyStorageMigrator) saveCanvas(canvas LegacyCanvas, before, after map[string]any) error {
	beforeRaw, err := json.Marshal(before)
	if err != nil {
		return err
	}
	afterRaw, err := json.Marshal(after)
	if err != nil {
		return err
	}
	return s.media.SaveLegacyCanvasDocument(canvas.UserID, canvas.ID, beforeRaw, afterRaw)
}
