package transcode

import (
	"context"
	"strings"
)

// DimensionStore 是尺寸回填的窄写端口；只写仍未知尺寸的就绪资源。
type DimensionStore interface {
	UpdateUnknownDimensions(ctx context.Context, ref ResourceRef, dimensions Dimensions) (bool, error)
}

// DimensionTarget 是尺寸修复决策所需的资源事实。
type DimensionTarget struct {
	Ref      ResourceRef
	Ready    bool
	MimeType string
	Current  Dimensions
}

// DimensionProber 读取资源真实宽高；实现方负责本地/远端来源选择。
type DimensionProber func(ctx context.Context, ref ResourceRef) (ProbeResult, error)

// RepairResult 是尺寸修复结果。Dimensions 只在具备有效尺寸时非零。
type RepairResult struct {
	Dimensions Dimensions
	Probed     bool
	Stored     bool
}

func (r RepairResult) Valid() bool {
	return r.Dimensions.Valid()
}

// RepairDimensions 为尺寸未知的就绪图片/视频补探测宽高并写回资源行。
// 已有有效尺寸时直接返回；探测不可用或失败时保持未知，不伪造尺寸。
func RepairDimensions(ctx context.Context, target DimensionTarget, probe DimensionProber, store DimensionStore) (RepairResult, error) {
	if target.Current.Valid() {
		return RepairResult{Dimensions: target.Current}, nil
	}
	if !target.Ready || (!strings.HasPrefix(target.MimeType, "video/") && !strings.HasPrefix(target.MimeType, "image/")) {
		return RepairResult{}, nil
	}
	if probe == nil || store == nil {
		return RepairResult{}, nil
	}
	info, err := probe(ctx, target.Ref)
	if err != nil {
		return RepairResult{}, nil
	}
	dimensions := info.Dimensions()
	if !dimensions.Valid() || dimensions.Width > MaxDimension || dimensions.Height > MaxDimension {
		return RepairResult{}, nil
	}
	if _, err := store.UpdateUnknownDimensions(ctx, target.Ref, dimensions); err != nil {
		return RepairResult{}, err
	}
	return RepairResult{Dimensions: dimensions, Probed: true, Stored: true}, nil
}
