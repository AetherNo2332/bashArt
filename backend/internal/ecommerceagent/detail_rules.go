package ecommerceagent

import (
	"regexp"
	"strings"
	"unicode/utf8"

	catalog "yingce/backend/internal/ecommercecatalog"
	"yingce/backend/internal/model"
)

var internalCopyPattern = regexp.MustCompile(`(?i)(?:手持|正面|侧面|局部)?画面(?:呈现|展示|安排|采用|使用|保持)|(?:构图|镜头|机位|景别|排版|提示词|安全边距|字号|字重|文案位置|主体占比|相对关系|装饰仍清晰可见)|(?:主标题|副标题|说明文案|正文|标题)\s*[:：]|(?:放在|置于|位于).{0,12}(?:左侧|右侧|上方|下方|画幅)|(?:render|place|layout|composition|camera|prompt)\s*[:：]`)

func ConsumerCopyHasDirections(copy string) bool {
	return internalCopyPattern.MatchString(copy)
}

// PerformanceAnglePattern is the planning contract for a detail
// page's performanceAngle: one of five categories, then ｜ or a colon.
var PerformanceAnglePattern = regexp.MustCompile(`^(已证实性能|可见设计|实际操作|场景体验|选购决策)[｜:：]`)

var performanceCategories = []string{"已证实性能", "可见设计", "实际操作", "场景体验", "选购决策"}

// performanceAngleWords map the labels planners write instead of a
// category (整体识别, 使用情境, 操作位置, 信任 or 购买 questions …) to the
// closest one. web/src/pages/ecommerce/planner.ts keeps the same table.
var performanceAngleWords = []struct {
	category string
	words    []string
}{
	{"已证实性能", []string{"已证实", "已确认", "证实", "实证", "性能", "参数", "规格", "功能", "proven", "performance", "spec"}},
	{"实际操作", []string{"操作", "步骤", "用法", "使用方法", "上手", "演示", "operation", "how to", "step"}},
	{"场景体验", []string{"场景", "情境", "情景", "体验", "生活方式", "陪伴", "搭配", "陈列", "scene", "scenario", "experience", "lifestyle"}},
	{"选购决策", []string{"选购", "购买", "决策", "信任", "疑问", "答疑", "对比", "对照", "保障", "purchase", "buying", "decision", "trust"}},
	{"可见设计", []string{"可见", "设计", "结构", "外观", "细节", "特写", "识别", "造型", "轮廓", "材质", "做工", "工艺", "visible", "design", "detail", "appearance"}},
}

const (
	// angleOpeners may precede a label: 【可见设计】, “选购决策”…
	angleOpeners = "【[（(「『“\"' \t"
	// angleSeparators end a label.
	angleSeparators = "｜|:：】]）)」』”\"—–"
	// AngleLabelRunes is the longest text read as a label.
	AngleLabelRunes = 16
	// DefaultPerformanceAngle fills an empty angle of a detail page
	// inside a set (the text agent-feed shows for a missing angle).
	DefaultPerformanceAngle = "可见设计｜围绕可见结构与实际使用动作组织体验表达"
)

// AngleCategory returns the category whose word appears first in a
// label, or "" when none does.
func AngleCategory(label string) string {
	label = strings.ToLower(label)
	best, bestAt, bestLen := "", -1, 0
	for _, group := range performanceAngleWords {
		for _, word := range group.words {
			at := strings.Index(label, word)
			if at >= 0 && (bestAt < 0 || at < bestAt || (at == bestAt && len(word) > bestLen)) {
				best, bestAt, bestLen = group.category, at, len(word)
			}
		}
	}
	return best
}

// AngleLabel splits "选购决策角度：…" into the label before the first
// separator and the text after it, when the label is short enough to be one.
func AngleLabel(angle string) (label, rest string, ok bool) {
	body := strings.TrimLeft(angle, angleOpeners)
	runes := 0
	for at, r := range body {
		if runes > AngleLabelRunes {
			break
		}
		if strings.ContainsRune(angleSeparators, r) {
			label = strings.TrimSpace(body[:at])
			return label, strings.TrimLeft(body[at+utf8.RuneLen(r):], angleSeparators+" \t"), label != ""
		}
		runes++
	}
	return "", body, false
}

// BareAngleLabel drops a generic suffix, so "选购决策角度" reads as
// the category itself.
func BareAngleLabel(label string) string {
	for _, suffix := range []string{"切入点", "角度", "分类", "类别", "类型", "维度", "方向", "切入", "类"} {
		label = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(label), suffix))
	}
	return label
}

// RepairPerformanceAngle files a near-miss label (选购决策角度：…,
// 已证实性能/可见设计角度：…, 使用情境：…) under the closest of the five
// categories. With fallback, an angle without a recognisable label is filed
// under 可见设计 and an empty one gets a neutral angle; without it such an
// angle is returned unchanged for the caller to reject.
func RepairPerformanceAngle(angle string, fallback bool) string {
	angle = strings.TrimSpace(angle)
	if PerformanceAnglePattern.MatchString(angle) {
		return angle
	}
	if label, rest, ok := AngleLabel(angle); ok {
		if category := AngleCategory(label); category != "" {
			if BareAngleLabel(label) == category {
				return category + "｜" + rest
			}
			return category + "｜" + angle
		}
	}
	body := strings.TrimLeft(angle, angleOpeners)
	for _, category := range performanceCategories {
		if rest, ok := strings.CutPrefix(body, category); ok {
			return category + "｜" + strings.TrimLeft(rest, angleSeparators+" \t")
		}
	}
	switch {
	case !fallback:
		return angle
	case angle == "":
		return DefaultPerformanceAngle
	}
	return "可见设计｜" + angle
}

// PerformanceAngleCategory is the category of a (repaired) angle, or
// "" when it has none.
func PerformanceAngleCategory(angle string) string {
	if match := PerformanceAnglePattern.FindStringSubmatch(RepairPerformanceAngle(angle, false)); len(match) == 2 {
		return match[1]
	}
	return ""
}

func ValidateDetailRhythm(draft catalog.Draft, plan model.EcommercePlan) error {
	if draft.ImageType != "detail" || draft.ReferenceMode == "detail" || len(plan.Images) != 9 {
		return nil
	}
	angles := map[string]struct{}{}
	goals := map[string]struct{}{}
	compositions := map[string]struct{}{}
	closeups := 0
	closeupPattern := regexp.MustCompile(`(?i)微距|近景|特写|局部|细节放大|macro|close[- ]?up|detail shot|detail view`)
	for _, image := range plan.Images {
		if category := PerformanceAngleCategory(image.PerformanceAngle); category != "" {
			angles[category] = struct{}{}
		}
		if goal := strings.TrimSpace(image.Goal); goal != "" {
			goals[strings.Join(strings.Fields(goal), " ")] = struct{}{}
		}
		if composition := strings.TrimSpace(image.Composition); composition != "" {
			compositions[strings.Join(strings.Fields(composition), " ")] = struct{}{}
		}
		if closeupPattern.MatchString(strings.Join([]string{image.Goal, image.Theme, image.Composition, image.MainVisual, image.Prompt}, " ")) {
			closeups++
		}
	}
	if len(angles) < 2 {
		return &ValidationError{Message: "九张详情图至少需要两种不同的性能/体验说服角度"}
	}
	if closeups < 2 {
		return &ValidationError{Message: "九张详情图至少需要两张局部近景或细节特写"}
	}
	if len(goals) < 3 {
		return &ValidationError{Message: "九张详情图至少需要三种不同的购买目标或使用场景"}
	}
	if len(compositions) < 3 {
		return &ValidationError{Message: "九张详情图至少需要三种不同的机位与构图"}
	}
	return nil
}
