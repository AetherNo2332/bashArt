package ecommercecatalog

import (
	"errors"
	"fmt"
	"math"
	"strings"

	"yingce/backend/internal/model"
)

// ValidateReferenceGroups checks that product and layout references are kept in
// their separate lists. A nil LayoutReferences is an older request: style and
// competitor roles may then still appear among the product references.
func ValidateReferenceGroups(draft Draft) (ReferenceGroupReport, error) {
	var result ReferenceGroupReport
	for _, reference := range draft.References {
		if reference.Width < 0 || reference.Height < 0 {
			return result, errors.New("参考图片尺寸无效")
		}
		if draft.LayoutReferences != nil && IsLayoutRole(reference.Role) {
			return result, errors.New("风格与竞品图片须放入独立借鉴图片列表")
		}
		result.HasPrimary = result.HasPrimary || reference.Role == "primary"
		if reference.ResourceID == draft.LayoutReferenceID {
			result.Found = true
			result.SourceRole = reference.Role
		}
	}
	seen := make(map[string]bool, len(draft.LayoutReferences))
	for _, reference := range draft.LayoutReferences {
		if !IsLayoutRole(reference.Role) {
			return result, errors.New("借鉴图片只能使用风格或竞品用途，不能作为商品素材")
		}
		if reference.Width < 0 || reference.Height < 0 || reference.ResourceID == "" || seen[reference.ResourceID] {
			return result, errors.New("借鉴图片ID、尺寸无效或图片重复")
		}
		seen[reference.ResourceID] = true
		if reference.ResourceID == draft.LayoutReferenceID {
			result.Found = true
			result.SourceRole = reference.Role
		}
	}
	return result, nil
}

// ReferenceGroupReport is the checked state the caller needs after grouping.
type ReferenceGroupReport struct {
	Found      bool
	HasPrimary bool
	SourceRole string
}

// ValidateReferenceScreen checks one detail-reference screen's index, coverage
// range and analysis text length.
func ValidateReferenceScreen(screen *model.EcommerceReferenceScreen, index int, detail bool) error {
	if screen.ScreenIndex < 1 || screen.ScreenIndex > 30 || (detail && screen.ScreenIndex != index+1) {
		return errors.New("详情参考屏次必须从1开始按顺序排列")
	}
	if math.IsNaN(screen.Top) || math.IsNaN(screen.Bottom) || math.IsInf(screen.Top, 0) || math.IsInf(screen.Bottom, 0) || screen.Top < 0 || screen.Bottom > 1 || screen.Top >= screen.Bottom {
		return fmt.Errorf("第%d屏的参考范围无效，应满足0≤top<bottom≤1", index+1)
	}
	if strings.TrimSpace(screen.Content) == "" || strings.TrimSpace(screen.Layout) == "" || strings.TrimSpace(screen.Visual) == "" {
		return fmt.Errorf("第%d屏缺少内容、排版或画面分析", index+1)
	}
	if len(screen.Content)+len(screen.Layout)+len(screen.Visual)+len(screen.SourceCopy) > 32000 {
		return fmt.Errorf("第%d屏的参考分析过长", index+1)
	}
	return nil
}

// ReferenceCoverage validates the top-to-bottom coverage of detail screens,
// grouping them by layout reference in source order.
type ReferenceCoverage struct {
	PreviousBottom float64
	GroupIndex     int
}

// NewReferenceCoverage starts before the first layout reference group.
func NewReferenceCoverage() ReferenceCoverage {
	return ReferenceCoverage{GroupIndex: -1}
}

// Include records one screen at the given layout-reference position. Small
// model rounding differences are acceptable; omitted or reordered sections are
// not.
func (coverage *ReferenceCoverage) Include(position int, screen *model.EcommerceReferenceScreen) error {
	if position != coverage.GroupIndex {
		if position != coverage.GroupIndex+1 || (coverage.GroupIndex >= 0 && math.Abs(coverage.PreviousBottom-1) > 0.010000001) {
			return errors.New("详情屏须按借鉴图片顺序完整分组，不能遗漏、交错或倒序")
		}
		coverage.GroupIndex = position
		coverage.PreviousBottom = 0
	}
	if math.Abs(screen.Top-coverage.PreviousBottom) > 0.010000001 || screen.Bottom <= coverage.PreviousBottom {
		return errors.New("详情参考范围须按原图从上到下连续覆盖，不能缺屏、重叠或倒序")
	}
	coverage.PreviousBottom = screen.Bottom
	return nil
}

// CoverageComplete reports whether every layout reference and its bottom edge
// were covered.
func (coverage ReferenceCoverage) CoverageComplete(groupCount int) bool {
	return coverage.GroupIndex == groupCount-1 && coverage.GroupIndex >= 0 && math.Abs(coverage.PreviousBottom-1) <= 0.010000001
}
