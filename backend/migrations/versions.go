package migrations

import (
	"context"
	"sort"
)

// Versions 是迁移账本的只读快照：Applied 为本库账本记录的版本，Expected 为本二进制声明的
// 全部版本。是否就绪由消费方比较两个集合得出，本包不做判定。
type Versions struct {
	Applied  []string
	Expected []string
}

// ReadVersions 复用 appliedVersions，保证账本 SQL 只有一份。
// 读账本失败必须返回错误：空 Applied 的语义是「没有任何已记录版本」，失败时若也给空快照，
// 消费方会把读故障误当成全新库。
func ReadVersions(ctx context.Context, q queryer) (Versions, error) {
	applied, err := appliedVersions(ctx, q)
	if err != nil {
		return Versions{}, err
	}
	all, err := All()
	if err != nil {
		return Versions{}, err
	}
	appliedList := make([]string, 0, len(applied))
	for version := range applied {
		appliedList = append(appliedList, version)
	}
	expectedList := make([]string, 0, len(all))
	for _, migration := range all {
		expectedList = append(expectedList, migration.Version)
	}
	// 空集合返回空切片而非 nil：投影到 wire 时是 [] 而不是 null。
	return Versions{
		Applied:  sortedUnique(appliedList),
		Expected: sortedUnique(expectedList),
	}, nil
}

// sortedUnique 升序排列并去掉相邻重复。两个来源目前都天然唯一（map 键、All 拒绝重复版本），
// 去重让快照契约不依赖这个前提。
func sortedUnique(versions []string) []string {
	sort.Strings(versions)
	out := make([]string, 0, len(versions))
	for i, version := range versions {
		if i > 0 && version == versions[i-1] {
			continue
		}
		out = append(out, version)
	}
	return out
}
