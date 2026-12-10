package assets

import (
	"fmt"
	"sort"
	"strings"

	"yingce/backend/internal/kernel"
)

// ReferenceLifecycleStore 是删除前引用仲裁的读取端口。实现由 repository 适配器提供，
// 并把查询结果映射成上面的 DTO；assets 因此不依赖 repository 或数据库类型。
type ReferenceLifecycleStore interface {
	// References 返回目标素材之外仍持有这些资源的引用快照。purge 为 true 时
	// 实现只需检查其它素材与短剧等长期持有者，普通删除还要扫描任务与画布文档。
	References(userID string, assetIDs []string, resourceIDs []string, purge bool) (ReferenceSnapshot, error)
	// ResourceStorageReferenceCount 返回每个资源仍被多少条资源记录共享同一物理对象。
	ResourceStorageReferenceCount(userID string, resourceIDs []string) (map[string]int64, error)
}

// ResourceUsage 是阻止删除的业务引用来源，用于向用户解释占用关系。
type ResourceUsage struct {
	Kind  string
	ID    string
	Title string
}

// OccupiedMessage 生成稳定的占用提示；相同引用去重，最多展示三处。
func OccupiedMessage(usages []ResourceUsage) string {
	seen := map[string]struct{}{}
	labels := make([]string, 0, len(usages))
	for _, usage := range usages {
		key := usage.Kind + "\x00" + usage.ID
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		title := strings.TrimSpace(usage.Title)
		if title == "" {
			title = usage.ID
		}
		title = kernel.TruncateRunes(title, 32)
		labels = append(labels, usage.Kind+"「"+title+"」")
	}
	if len(labels) == 0 {
		return ""
	}
	sort.Strings(labels)
	visible := labels
	if len(visible) > 3 {
		visible = append(append([]string{}, visible[:3]...), fmt.Sprintf("等 %d 处", len(labels)))
	}
	return "素材仍被" + strings.Join(visible, "、") + "引用，请先在对应画布、任务或业务记录中解除引用后再删除"
}

// NormalizeAssetDeletionIDs 校验批量删除入参：1–1000 个、非空、去重且保持原顺序。
func NormalizeAssetDeletionIDs(ids []string) ([]string, error) {
	if len(ids) == 0 || len(ids) > 1000 {
		return nil, kernel.BadAuthRequest("每次删除须提供 1–1000 个素材 ID 和有效用户")
	}
	assetIDs := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			return nil, kernel.BadAuthRequest("素材 ID 不能为空")
		}
		if _, exists := seen[id]; !exists {
			seen[id] = struct{}{}
			assetIDs = append(assetIDs, id)
		}
	}
	return assetIDs, nil
}

// AssetDeletionPolicy 决定本次删除是否跳过引用保护：
//   - purge=true 是用户确认后的彻底删除，旧引用随后失效；
//   - purge=false 只允许单个素材，且仅回收站素材跳过引用保护。
func AssetDeletionPolicy(purge bool, statuses []string, archivedStatus string) (bool, error) {
	if purge {
		return true, nil
	}
	if len(statuses) != 1 {
		return false, kernel.BadAuthRequest("普通删除仅支持单个素材")
	}
	return statuses[0] == archivedStatus, nil
}

// DirectReference 是其它业务表直接持有的资源引用。
type DirectReference struct {
	ResourceID string
	Kind       string
	ID         string
	Title      string
}

// DocumentReference 是需要扫描 JSON 文档的引用来源。
type DocumentReference struct {
	Kind          string
	ID            string
	Title         string
	TaskStatus    string
	PrimaryJSON   string
	SecondaryJSON string
}

// ReferenceSnapshot 汇总删除前的引用快照。
type ReferenceSnapshot struct {
	Direct    []DirectReference
	Documents []DocumentReference
}

// ArbitrationOptions 描述本次删除的语义；AssetKinds 由调用方按域提供。
type ArbitrationOptions struct {
	OwnedIDs                 []string
	AssetKinds               []string
	DeleteReferenced         bool
	FinishedTaskStatuses     []string
	IgnoredFinishedTaskKinds []string
	TaskKind                 string
}

// ArbitrationResult 给出可删除的资源与仍需保留的共享资源。
type ArbitrationResult struct {
	DeletableIDs      []string
	SharedResourceIDs []string
	Usages            []ResourceUsage
}

// ArbitrateReferenceSnapshot 是引用仲裁的唯一实现：
//   - 资源被其它素材/业务记录直接持有 → 从本次删除中剔除；
//   - 已结束任务的日志与结果只记录历史，不构成占用；
//   - 其余有效业务引用在非彻底删除时阻止删除并生成占用提示。
func ArbitrateReferenceSnapshot(snapshot ReferenceSnapshot, options ArbitrationOptions) ArbitrationResult {
	owned := makeStringSet(options.OwnedIDs)
	assetKinds := makeStringSet(options.AssetKinds)
	finishedStatuses := makeStringSet(options.FinishedTaskStatuses)
	ignoredFinishedKinds := makeStringSet(options.IgnoredFinishedTaskKinds)
	shared := map[string]struct{}{}
	usages := make([]ResourceUsage, 0)
	for _, reference := range snapshot.Direct {
		if _, exists := owned[reference.ResourceID]; !exists {
			continue
		}
		if _, isAsset := assetKinds[reference.Kind]; isAsset {
			shared[reference.ResourceID] = struct{}{}
			continue
		}
		if !options.DeleteReferenced {
			usages = append(usages, ResourceUsage{Kind: reference.Kind, ID: reference.ID, Title: reference.Title})
		}
	}
	for _, document := range snapshot.Documents {
		secondary := document.SecondaryJSON
		if _, isFinished := finishedStatuses[document.TaskStatus]; isFinished {
			if _, ignore := ignoredFinishedKinds[document.Kind]; ignore {
				continue
			}
			if document.Kind == options.TaskKind {
				secondary = ""
			}
		}
		referenced := DocumentReferencedIDs(document.PrimaryJSON, owned)
		for resourceID := range DocumentReferencedIDs(secondary, owned) {
			referenced[resourceID] = struct{}{}
		}
		if len(referenced) == 0 {
			continue
		}
		if _, isAsset := assetKinds[document.Kind]; isAsset {
			for resourceID := range referenced {
				shared[resourceID] = struct{}{}
			}
			continue
		}
		if !options.DeleteReferenced {
			usages = append(usages, ResourceUsage{Kind: document.Kind, ID: document.ID, Title: document.Title})
		}
	}
	result := ArbitrationResult{Usages: usages, SharedResourceIDs: SortedIDs(shared)}
	result.DeletableIDs = make([]string, 0, len(options.OwnedIDs))
	for _, resourceID := range options.OwnedIDs {
		if _, isShared := shared[resourceID]; !isShared {
			result.DeletableIDs = append(result.DeletableIDs, resourceID)
		}
	}
	return result
}

func makeStringSet(values []string) map[string]struct{} {
	set := make(map[string]struct{}, len(values))
	for _, value := range values {
		if value != "" {
			set[value] = struct{}{}
		}
	}
	return set
}
