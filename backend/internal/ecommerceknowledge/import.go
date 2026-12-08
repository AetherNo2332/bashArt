package ecommerceknowledge

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"yingce/backend/internal/model"
)

// The allowlist is pinned so a repository owner cannot change what a sync reads.
// Files are parsed as untrusted data; no downloaded code is ever executed.
type SourceSpec struct {
	ID, Name, Repository, Commit, License string
	Documents                             []DocumentSpec
}
type DocumentSpec struct {
	Path, KnowledgeType, Category, Platforms string
}

var SourceSpecs = []SourceSpec{
	{"shopify-taxonomy", "Shopify Product Taxonomy", "Shopify/product-taxonomy", "2e9aa2e9b882383952c63d212add13eb80f46cf9", "MIT", []DocumentSpec{{"categories.en.txt.gz", "product_knowledge", "taxonomy", "shopify"}}},
	{"kangise", "ecommerce-ai-skills", "kangise/ecommerce-ai-skills", "b1a727c3b2c2d27f2793e0d0fcd655ea446ba635", "CC0-1.0", []DocumentSpec{{"dist/knowledge/index.json", "knowledge_index", "general", ""}}},
	{"nexscope", "eCommerce-Skills", "nexscope-ai/eCommerce-Skills", "ee0fb29433d02ccc22e3e6cea9ab4586d49fd42e", "MIT", []DocumentSpec{
		{"shopify-product-photography-guide/SKILL.md", "photography", "general", "shopify"},
		{"ecommerce-landing-page/SKILL.md", "layout_pattern", "general", ""},
		{"conversion-rate-optimization/SKILL.md", "copywriting_pattern", "general", ""},
	}},
	{"dlazy", "ecommerce-skills", "dlazy-ai/ecommerce-skills", "87791a154beb9549aa32e57c9eeadc4ba0db0784", "MIT", []DocumentSpec{
		{"skills/creative-scene/skill.md", "scene_pattern", "general", ""},
		{"skills/item-detail/skill.md", "detail_page_pattern", "general", ""},
		{"skills/item-selling-point/skill.md", "copywriting_pattern", "general", ""},
		{"skills/fission-pattern/skill.md", "prompt_pattern", "general", ""},
		{"skills/flat-lay/skill.md", "photography", "apparel", ""},
		{"skills/platform-compliance/skill.md", "quality_rule", "general", ""},
	}},
	{"buluslan-image2-ecommerce", "gpt-image2-ecommerce", "buluslan/gpt-image2-ecommerce", "73abd50bf2b689b5a453f28ddd7b0016415deec6", "MIT", []DocumentSpec{
		{"SKILL.md", "prompt_pattern", "general", ""},
	}},
	{"motiful-product-shots", "product-shots", "motiful/product-shots", "063c508b0b7f4db5cda89f10bdf20df25026dfc5", "MIT", []DocumentSpec{
		{"skills/product-shots-ad-creative/SKILL.md", "photography", "general", ""},
		{"skills/product-shots-ad-creative/references/composition-patterns.md", "layout_pattern", "general", ""},
		{"skills/product-shots-ad-creative/references/platform-style-profiles.md", "platform_rule", "general", ""},
		{"skills/product-shots-ad-creative/references/workflow-and-self-check.md", "quality_rule", "general", ""},
	}},
	{"xianyu-image-skills", "ecommerce-image-skills", "xianyu110/ecommerce-image-skills", "f4566fdc812584425728862ad8e08c90883d81ee", "MIT", []DocumentSpec{
		{"skills/ecommerce-listing-suite/SKILL.md", "detail_page_pattern", "general", ""},
		{"skills/amazon-white-background/SKILL.md", "platform_rule", "tech", "amazon"},
		{"skills/selling-point-infographic/SKILL.md", "layout_pattern", "general", ""},
		{"skills/multi-angle-set/SKILL.md", "photography", "general", ""},
	}},
	{"creative-photo-prompts", "Open Product Photography Prompts", "JeremyGDM/awesome-ai-product-photography-prompts", "6815dab9c17ce20c5c554df4ecf28336fd0aef0a", "CC0-1.0", []DocumentSpec{
		{"prompts/product-photography.md", "photography", "general", ""},
		{"prompts/poster-design.md", "visual_style", "general", ""},
	}},
	{"visual-copywriting", "Ecommerce Visual Copywriting", "feichanggege/ecommerce-visual-copywriting-skill", "4a5a6396cd54709a203a82065801f64d5cb7286e", "MIT", []DocumentSpec{
		{"SKILL.md", "copywriting_pattern", "general", ""},
		{"references/platform-playbooks.md", "platform_rule", "general", ""},
	}},
	{"reference-image-analysis", "Image to Prompt", "gpt-img-2/image-to-prompt", "8f8d4b7ede9474a40941a3805165de68358e4c28", "MIT", []DocumentSpec{
		{"README.md", "reference_method", "general", ""},
	}},
	{"copywriting-methods", "Copywriting", "entpnomad/copywriting", "c3b84cbda5bbc971bbfa31462a99563c15799506", "MIT", []DocumentSpec{
		{"SKILL.md", "copywriting_pattern", "general", ""},
	}},
	{"image-style-craft", "Image Generation Style Craft", "guinacio/claude-image-gen", "9ae689d2f1163ccba1900fa58a75436ef4d8d75b", "MIT", []DocumentSpec{
		{"skills/image-generation/references/prompt-crafting.md", "visual_style", "general", ""},
	}},
	{"shadcn-design-tokens", "shadcn/ui Design Tokens", "shadcn-ui/ui", "8f04138777c1b6996e709993362a7b0a12888ecf", "MIT", []DocumentSpec{
		{"apps/v4/content/docs/(root)/theming.mdx", "layout_pattern", "general", ""},
	}},
}

// SourceHTTPClient downloads allowlisted source documents. Tests may replace
// it; production keeps the bounded default client.
var SourceHTTPClient = &http.Client{Timeout: 12 * time.Second}

func SourceImportVersion(spec SourceSpec) string {
	// Changing the import recipe invalidates the completed-source shortcut even
	// when the upstream commit is unchanged (for example, adding a reviewed excerpt).
	reviewed := make(map[string]ReviewedExcerpt)
	// Preserve the version already deployed for the original sources. Earlier
	// releases hashed the entire five-entry review map for every source.
	legacy := spec.ID == "shopify-taxonomy" || spec.ID == "kangise" || spec.ID == "nexscope" || spec.ID == "dlazy" || spec.ID == "buluslan-image2-ecommerce" || spec.ID == "motiful-product-shots" || spec.ID == "xianyu-image-skills"
	for path, excerpt := range ReviewedExcerpts {
		original := strings.HasPrefix(path, "buluslan-image2-ecommerce/") || strings.HasPrefix(path, "motiful-product-shots/") || strings.HasPrefix(path, "xianyu-image-skills/")
		if strings.HasPrefix(path, spec.ID+"/") || (legacy && original) {
			reviewed[path] = excerpt
		}
	}
	recipe, _ := json.Marshal(struct {
		Documents []DocumentSpec
		Reviewed  map[string]ReviewedExcerpt
	}{spec.Documents, reviewed})
	digest := sha256.Sum256(recipe)
	return spec.Commit[:12] + ":visual-v2:" + hex.EncodeToString(digest[:6])
}

func FetchSource(ctx context.Context, url string, maxBytes int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "MeiYeAI-Knowledge-Importer/1.0")
	response, err := SourceHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("source returned HTTP %d", response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("source exceeds %d bytes", maxBytes)
	}
	return data, nil
}

func SourceRawURL(source SourceSpec, path string) string {
	return fmt.Sprintf("https://raw.githubusercontent.com/%s/%s/%s", source.Repository, source.Commit, path)
}

// The Contents API is an official fallback for networks that block the raw host.
// Pinning ref and decoding locally keeps both transports tied to the same revision.
func FetchSourceDocument(ctx context.Context, source SourceSpec, path string, limit int64) ([]byte, error) {
	url := fmt.Sprintf("https://api.github.com/repos/%s/contents/%s?ref=%s", source.Repository, path, source.Commit)
	data, err := FetchSource(ctx, url, limit*2+4096)
	if err == nil {
		var file struct {
			Encoding string `json:"encoding"`
			Content  string `json:"content"`
		}
		if json.Unmarshal(data, &file) == nil && file.Encoding == "base64" {
			decoded, decodeErr := base64.StdEncoding.DecodeString(strings.ReplaceAll(file.Content, "\n", ""))
			if decodeErr == nil && int64(len(decoded)) <= limit {
				return decoded, nil
			}
		}
	}
	return FetchSource(ctx, SourceRawURL(source, path), limit)
}

func SourceEntry(source SourceSpec, path, title, kind, category, platform, body string) model.EcommerceKnowledgeEntry {
	url := fmt.Sprintf("https://github.com/%s/blob/%s/%s", source.Repository, source.Commit, path)
	content, _ := json.Marshal(map[string]string{"guidance": body})
	platforms := "[]"
	if platform != "" {
		encoded, _ := json.Marshal([]string{platform})
		platforms = string(encoded)
	}
	hash := sha256.Sum256([]byte(source.Repository + "\x00" + source.Commit + "\x00" + path + "\x00" + title + "\x00" + body))
	idHash := sha256.Sum256([]byte(source.Repository + "\x00" + path + "\x00" + title))
	if len([]rune(title)) > 240 {
		title = string([]rune(title)[:240])
	}
	now := time.Now().UTC()
	return model.EcommerceKnowledgeEntry{ID: "ek-" + hex.EncodeToString(idHash[:12]), SourceID: "src-" + source.ID, KnowledgeDomain: DomainFor(kind, category), KnowledgeType: kind, Title: title, ContentJSON: string(content), Category: category, PlatformsJSON: platforms, LanguagesJSON: "[]", TagsJSON: "[]", SourceURL: url, SourceCommit: source.Commit, License: source.License, Version: source.Commit[:12], TrustLevel: "community", ReviewStatus: "pending", DedupHash: hex.EncodeToString(hash[:]), CreatedAt: now, UpdatedAt: now}
}

var sourceCodeFence = regexp.MustCompile("(?s)```.*?```")
var sourceHTMLTag = regexp.MustCompile(`<[^>]+>`)

func MarkdownGuidance(data []byte) (string, string) {
	clean := sourceCodeFence.ReplaceAllString(string(data), "")
	clean = sourceHTMLTag.ReplaceAllString(clean, "")
	lines := strings.Split(clean, "\n")
	title, textLines, included := "", make([]string, 0, 80), false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "# ") && title == "" {
			title = strings.TrimSpace(strings.TrimPrefix(trimmed, "# "))
		}
		if strings.HasPrefix(trimmed, "## ") {
			heading := strings.ToLower(trimmed)
			included = guidanceHeading(heading)
		}
		if !included || trimmed == "" || strings.HasPrefix(trimmed, "|") || strings.Contains(trimmed, "npx ") || strings.HasPrefix(trimmed, "http") {
			continue
		}
		textLines = append(textLines, trimmed)
		if len(strings.Join(textLines, "\n")) > 4600 {
			break
		}
	}
	if title == "" {
		title = "电商视觉知识"
	}
	return title, strings.Join(textLines, "\n")
}

func guidanceHeading(heading string) bool {
	for _, keyword := range []string{"流程", "步骤", "原则", "质量", "注意", "常见问题", "摄影", "构图", "场景", "capabilit", "limitation"} {
		if strings.Contains(heading, keyword) {
			return true
		}
	}
	return false
}

type indexRecord struct {
	ID              string   `json:"id"`
	Title           string   `json:"title"`
	Path            string   `json:"path"`
	Summary         string   `json:"summary"`
	BoundarySummary string   `json:"boundary_summary"`
	KeyEntities     []string `json:"key_entities"`
}

func SourceIndexEntries(source SourceSpec, path string, data []byte) ([]model.EcommerceKnowledgeEntry, error) {
	var records []indexRecord
	if err := json.Unmarshal(data, &records); err != nil {
		return nil, err
	}
	entries := make([]model.EcommerceKnowledgeEntry, 0, len(records))
	for _, record := range records {
		if !strings.Contains(strings.ToLower(record.ID+record.Title), "visual") && !strings.Contains(strings.ToLower(record.ID+record.Title), "image") && !strings.Contains(strings.ToLower(record.ID+record.Title), "listing") && !strings.Contains(strings.ToLower(record.ID+record.Title), "广告") && !strings.Contains(strings.ToLower(record.ID+record.Title), "prompt") {
			continue
		}
		body := strings.TrimSpace(record.Summary + "\n适用边界：" + record.BoundarySummary)
		if len([]rune(body)) > 1800 {
			body = string([]rune(body)[:1800])
		}
		if body == "适用边界：" {
			continue
		}
		entry := SourceEntry(source, path, record.Title, "knowledge_index", "general", "", body)
		entry.ReviewStatus = "approved"
		entry.TagsJSON, _ = marshalTags(record.KeyEntities)
		entries = append(entries, entry)
	}
	return entries, nil
}

func marshalTags(tags []string) (string, error) {
	data, err := json.Marshal(tags)
	return string(data), err
}

func TaxonomyGroup(path string) string {
	root := strings.Split(path, " > ")[0]
	switch root {
	case "Electronics":
		return "tech"
	case "Health & Beauty":
		return "beauty"
	case "Baby & Toddler":
		return "maternal"
	case "Apparel & Accessories":
		return "apparel"
	case "Furniture", "Home & Garden":
		return "home"
	case "Food, Beverages & Tobacco":
		return "food"
	default:
		return "taxonomy"
	}
}

func SourceTaxonomyEntries(source SourceSpec, data []byte) ([]model.EcommerceKnowledgeEntry, error) {
	reader, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	scanner := bufio.NewScanner(io.LimitReader(reader, 8<<20))
	scanner.Buffer(make([]byte, 4096), 256<<10)
	entries := make([]model.EcommerceKnowledgeEntry, 0, 15000)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.SplitN(line, ": ", 2)
		if len(parts) != 2 || !strings.HasPrefix(parts[0], "gid://shopify/TaxonomyCategory/") {
			continue
		}
		path := strings.TrimSpace(parts[1])
		entry := SourceEntry(source, "categories.en.txt.gz", path, "product_knowledge", TaxonomyGroup(path), "", "Shopify 官方商品分类路径："+path+"。该分类仅用于商品归类，不证明具体商品的功能、材质或规格，也不是 Shopify 或其他平台的图片规则。")
		entry.SourceURL = "https://github.com/Shopify/product-taxonomy/releases/tag/v2026-08"
		entry.Version = "v2026-08"
		entry.TrustLevel = "official_taxonomy"
		entry.ReviewStatus = "approved"
		now := time.Now().UTC()
		entry.VerifiedAt = &now
		entries = append(entries, entry)
	}
	return entries, scanner.Err()
}

// LicenseVerified checks the pinned license text before a source is trusted.
func LicenseVerified(license, text string) bool {
	switch license {
	case "MIT":
		return strings.Contains(text, "MIT License") || (strings.Contains(text, "Permission is hereby granted") && strings.Contains(text, "THE SOFTWARE IS PROVIDED"))
	case "CC0-1.0":
		return strings.Contains(text, "CC0 1.0 Universal")
	default:
		return true
	}
}

// SourceDocumentEntries downloads one allowlisted document and converts it to
// knowledge entries. All content stays data; nothing is executed.
func SourceDocumentEntries(ctx context.Context, spec SourceSpec, doc DocumentSpec) ([]model.EcommerceKnowledgeEntry, error) {
	if spec.ID == "shopify-taxonomy" {
		data, err := FetchSource(ctx, "https://github.com/Shopify/product-taxonomy/releases/download/v2026-08/categories.en.txt.gz", 1<<20)
		if err != nil {
			return nil, err
		}
		return SourceTaxonomyEntries(spec, data)
	}
	data, err := FetchSourceDocument(ctx, spec, doc.Path, 256<<10)
	if err != nil {
		return nil, err
	}
	if doc.KnowledgeType == "knowledge_index" {
		return SourceIndexEntries(spec, doc.Path, data)
	}
	title, body := MarkdownGuidance(data)
	if len([]rune(body)) < 80 {
		body = strings.TrimSpace(string(data))
		if len([]rune(body)) > 1800 {
			body = string([]rune(body)[:1800])
		}
	}
	entries := []model.EcommerceKnowledgeEntry{SourceEntry(spec, doc.Path, title, doc.KnowledgeType, doc.Category, doc.Platforms, body)}
	ApplyReviewedExcerpt(&entries[0], spec, doc.Path, data)
	return entries, nil
}
