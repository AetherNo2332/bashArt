package ecommerceknowledge

import (
	"encoding/json"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"reflect"
	"sort"
	"time"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

var ErrNotFound = errors.New("ecommerce knowledge record not found")

type BootstrapStoreTxPort interface {
	EcommerceKnowledgeSource(string) (*model.EcommerceKnowledgeSource, error)
	CreateEcommerceKnowledgeSource(*model.EcommerceKnowledgeSource) error
	UpdateBuiltinEcommerceKnowledgeSource(*model.EcommerceKnowledgeSource) error
	EcommerceKnowledgeEntryByID(string) (*model.EcommerceKnowledgeEntry, error)
	CreateEcommerceKnowledgeEntry(*model.EcommerceKnowledgeEntry) error
	UpdateBuiltinEcommerceKnowledgeEntry(string, string, *model.EcommerceKnowledgeEntry) (bool, error)
	BuiltinKnowledgeDomainStatusCounts(string) (json.RawMessage, error)
}
type BootstrapTxRunner func(func(BootstrapStoreTxPort) error) error
type BootstrapReport struct {
	Shipped        int                         `json:"shipped"`
	Inserted       []string                    `json:"inserted"`
	Updated        []string                    `json:"updated"`
	Unchanged      int                         `json:"unchanged"`
	PreservedLocal []string                    `json:"preservedLocal"`
	SourcesCreated []string                    `json:"sourcesCreated"`
	ByDomain       map[string]map[string]int64 `json:"byDomain"`
}

// EnsureBuiltinEcommerceKnowledge copies shipped KB01-KB10 entries into the
// database in one transaction:
//   - a missing ID is inserted;
//   - a stored row whose hash still equals its content and whose version is
//     older is upgraded in place (review status kept);
//   - a stored row edited outside the bootstrap (hash mismatch) is preserved
//     and reported, never overwritten;
//   - any error rolls back the whole run.
func EnsureBuiltin(entries []model.EcommerceKnowledgeEntry, txRunner BootstrapTxRunner) (*BootstrapReport, error) {
	if txRunner == nil {
		return nil, kernel.NewAppError(503, "电商知识服务不可用")
	}
	report := &BootstrapReport{Shipped: len(entries), Inserted: []string{}, Updated: []string{}, PreservedLocal: []string{}, SourcesCreated: []string{}}
	seen := map[string]bool{}
	for _, entry := range entries {
		if seen[entry.ID] {
			return nil, fmt.Errorf("内置知识 ID 重复：%s", entry.ID)
		}
		seen[entry.ID] = true
	}
	now := time.Now().UTC()
	err := txRunner(func(tx BootstrapStoreTxPort) error {
		if bootstrapStoreMissing(tx) {
			return kernel.NewAppError(503, "电商知识服务不可用")
		}
		versions := map[string]string{}
		for _, entry := range entries {
			if entry.Version > versions[entry.SourceID] {
				versions[entry.SourceID] = entry.Version
			}
		}
		if err := ensureBuiltinSources(tx, versions, now, report); err != nil {
			return err
		}
		for _, entry := range entries {
			if err := ensureBuiltinEntry(tx, entry, now, report); err != nil {
				return err
			}
		}
		counts, err := tx.BuiltinKnowledgeDomainStatusCounts(BuiltinSourcePrefix)
		if err != nil {
			return err
		}
		return json.Unmarshal(counts, &report.ByDomain)
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(report.PreservedLocal)
	return report, nil
}

func bootstrapStoreMissing(tx BootstrapStoreTxPort) bool {
	if tx == nil {
		return true
	}
	value := reflect.ValueOf(tx)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return value.IsNil()
	default:
		return false
	}
}
func ensureBuiltinSources(tx BootstrapStoreTxPort, versions map[string]string, now time.Time, report *BootstrapReport) error {
	for _, spec := range BuiltinSourceSpecs {
		id := BuiltinSourceID(spec.Domain)
		source := &model.EcommerceKnowledgeSource{ID: id, Name: spec.Name, URL: spec.URL, License: "MeiYeAI " + spec.Domain + " Original", Version: versions[id], Status: "ready", LastSyncedAt: &now}
		if spec.Domain == "KB15" || spec.Domain == "KB16" || spec.Domain == "KB17" {
			source.License = "MIT / MeiYeAI Original"
		}
		source, sourceErr := tx.EcommerceKnowledgeSource(id)
		if errors.Is(sourceErr, gorm.ErrRecordNotFound) {
			if err := tx.CreateEcommerceKnowledgeSource(source); err != nil {
				return fmt.Errorf("创建知识源 %s：%w", id, err)
			}
			report.SourcesCreated = append(report.SourcesCreated, id)
		} else if sourceErr != nil {
			return sourceErr
		} else if source == nil {
			return fmt.Errorf("读取知识源 %s 返回空记录", id)
		} else if err := tx.UpdateBuiltinEcommerceKnowledgeSource(source); err != nil {
			return fmt.Errorf("更新知识源 %s：%w", id, err)
		}
	}
	return nil
}
func ensureBuiltinEntry(tx BootstrapStoreTxPort, entry model.EcommerceKnowledgeEntry, now time.Time, report *BootstrapReport) error {

	stored, err := tx.EcommerceKnowledgeEntryByID(entry.ID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		entry.CreatedAt, entry.UpdatedAt = now, now
		if err := tx.CreateEcommerceKnowledgeEntry(&entry); err != nil {
			return fmt.Errorf("写入知识 %s：%w", entry.ID, err)
		}
		report.Inserted = append(report.Inserted, entry.ID)
		return nil
	}
	if err != nil {
		return err
	}
	if stored == nil {
		return fmt.Errorf("读取知识 %s 返回空记录", entry.ID)
	}
	if stored.DedupHash == entry.DedupHash || !VersionNewer(entry.Version, stored.Version) {
		report.Unchanged++
		return nil
	}
	if ContentHash(*stored) != stored.DedupHash {
		report.PreservedLocal = append(report.PreservedLocal, entry.ID)
		return nil
	}
	ok, err := tx.UpdateBuiltinEcommerceKnowledgeEntry(entry.ID, stored.DedupHash, &entry)
	if err != nil {
		return fmt.Errorf("升级知识 %s：%w", entry.ID, err)
	}
	if !ok {
		return fmt.Errorf("升级知识 %s 时记录已被并发修改", entry.ID)
	}
	report.Updated = append(report.Updated, entry.ID)
	return nil
}
