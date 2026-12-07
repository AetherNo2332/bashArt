package ecommerceknowledge

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strconv"
	"strings"

	"yingce/backend/internal/model"
)

// BuiltinSourceSpec describes one shipped knowledge domain. The bootstrap
// creates a source row per domain so an administrator can disable it.
type BuiltinSourceSpec struct {
	Domain, Name, URL string
}

// BuiltinSourceSpecs lists every shipped knowledge domain, including the
// app-owned KB11-KB19 groups that share the same bootstrap.
var BuiltinSourceSpecs = []BuiltinSourceSpec{
	{"KB01", "电商 KB01 商品行业知识库", "builtin://meiyeai/kb01-product-industry"},
	{"KB02", "电商 KB02 营销卖点知识库", "builtin://meiyeai/kb02-marketing-strategy"},
	{"KB03", "电商 KB03 高级视觉设计知识库", "builtin://meiyeai/kb03-visual-design"},
	{"KB04", "电商 KB04 主图与详情页排版知识库", "builtin://meiyeai/kb04-layout-composition"},
	{"KB05", "电商 KB05 商业文案知识库", "builtin://meiyeai/kb05-copywriting"},
	{"KB06", "电商 KB06 商业产品摄影知识库", "builtin://meiyeai/kb06-product-photography"},
	{"KB07", "电商 KB07 模特与场景知识库", "builtin://meiyeai/kb07-model-scene"},
	{"KB08", "电商 KB08 电商平台知识库", "builtin://meiyeai/kb08-platform-rules"},
	{"KB09", "电商 KB09 设计趋势知识库", "builtin://meiyeai/kb09-design-trends"},
	{"KB10", "电商 KB10 一致性与质量控制知识库", "builtin://meiyeai/kb10-quality-control"},
	{"KB11", "品类专属叙事", "builtin://meiyeai/kb11-product-design"},
	{"KB12", "字体与信息组件", "builtin://meiyeai/kb12-product-design"},
	{"KB13", "人物摄影真实性", "builtin://meiyeai/kb13-product-design"},
	{"KB14", "功能与规格表达", "builtin://meiyeai/kb14-product-design"},
	{"KB15", "可调用技能方法", "builtin://meiyeai/kb15-managed-skills"},
	{"KB16", "图像执行策略", "builtin://meiyeai/kb16-managed-skills"},
	{"KB17", "生成结果验收", "builtin://meiyeai/kb17-managed-skills"},
	{"KB19", "行业与子品类创作路由", "builtin://meiyeai/kb19-industry-methods"},
}

// BuiltinSourceID maps a domain such as "KB01" to its source id.
func BuiltinSourceID(domain string) string {
	return BuiltinSourcePrefix + strings.TrimPrefix(strings.ToLower(domain), "kb")
}

// NormalizeEntries fills the JSON list columns the bootstrap owns, marks every
// shipped entry approved first-party, and stamps its content hash.
func NormalizeEntries(groups ...[]model.EcommerceKnowledgeEntry) []model.EcommerceKnowledgeEntry {
	entries := make([]model.EcommerceKnowledgeEntry, 0, 128)
	for _, group := range groups {
		for _, entry := range group {
			for _, field := range []*string{&entry.PlatformsJSON, &entry.LanguagesJSON, &entry.RegionsJSON, &entry.TagsJSON} {
				if *field == "" {
					*field = "[]"
				}
			}
			entry.ReviewStatus, entry.TrustLevel = "approved", "first_party"
			entry.DedupHash = ContentHash(entry)
			entries = append(entries, entry)
		}
	}
	return entries
}

// BuiltinDomainEntries returns the normalized KB01-KB10 entries. Timestamps
// are left zero; the bootstrap assigns them at write time.
func BuiltinDomainEntries() []model.EcommerceKnowledgeEntry {
	return NormalizeEntries(
		kb01ProductIndustryKnowledge(), kb02MarketingStrategyKnowledge(), kb03AdvancedVisualDesignKnowledge(),
		kb04LayoutCompositionKnowledge(), kb05CommercialCopywritingKnowledge(), kb06ProductPhotographyKnowledge(),
		kb07ModelSceneKnowledge(), kb08PlatformRulesKnowledge(), kb09DesignTrendsKnowledge(), kb10QualityControlKnowledge(),
	)
}

// ContentHash covers every field the bootstrap owns. The ID is included so two
// domains can never collide on the unique hash index.
func ContentHash(entry model.EcommerceKnowledgeEntry) string {
	sum := sha256.Sum256([]byte(strings.Join([]string{entry.ID, entry.SourceID, entry.KnowledgeDomain, entry.KnowledgeType, entry.Category, entry.Title, entry.ContentJSON, entry.PlatformsJSON, entry.LanguagesJSON, entry.RegionsJSON, entry.TagsJSON}, "\x1f")))
	return hex.EncodeToString(sum[:])
}

// DomainFor maps a knowledge type to its KB domain. Unknown types fall back to
// the product knowledge domain so they never lose their KB01 boundary.
func DomainFor(kind, category string) string {
	switch kind {
	case "copywriting_pattern":
		return "KB05"
	case "visual_style", "prompt_pattern", "reference_method", "custom_style_method":
		return "KB03"
	case "layout_pattern", "detail_page_pattern", "creation_type_rule":
		return "KB04"
	case "photography":
		return "KB06"
	case "scene_pattern", "model_casting_pattern":
		return "KB07"
	case "platform_rule":
		return "KB08"
	case "quality_rule":
		return "KB10"
	case "trend":
		return "KB09"
	case "marketing_strategy":
		return "KB02"
	case "product_knowledge", "knowledge_index":
		return "KB01"
	default:
		if category == "taxonomy" {
			return "KB01"
		}
		return "KB01"
	}
}

var knowledgeRevision = regexp.MustCompile(`-v(\d+)-(\d{8})$`)

// VersionNewer reports whether shipped is a later revision than stored.
// Unknown formats only upgrade when the strings differ and the stored value is
// not parseable, so a newer database is never downgraded by an older binary.
func VersionNewer(shipped, stored string) bool {
	if shipped == stored {
		return false
	}
	a, b := knowledgeRevision.FindStringSubmatch(shipped), knowledgeRevision.FindStringSubmatch(stored)
	if a == nil {
		return false
	}
	if b == nil {
		return true
	}
	ar, _ := strconv.Atoi(a[1])
	br, _ := strconv.Atoi(b[1])
	if ar != br {
		return ar > br
	}
	return a[2] > b[2]
}
