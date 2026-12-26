// Package internal owns the pure rules of the skill invariant: validation,
// slug normalization, package path sanitization, Markdown single-file parsing,
// and token estimation. It holds no port, no clock and no IO.
package internal

import (
	"fmt"
	"path"
	"sort"
	"strings"
	"unicode"

	"bashart/backend/capability/skills/api"
)

const (
	MaxNameLength     = 120
	MaxSummaryLength  = 1000
	MaxSlugLength     = 120
	MaxTagLength      = 64
	MaxTags           = 32
	MaxFilesPerSave   = 128
	MaxFileBytes      = 1 << 20
	MaxTotalPkgBytes  = 8 << 20
	PrimaryEntryFile  = "SKILL.md"
	MarkdownMimeType  = "text/markdown; charset=utf-8"
	PlainTextMimeType = "text/plain; charset=utf-8"
)

// Invalid wraps a validation failure under api.ErrInvalidRequest.
func Invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", api.ErrInvalidRequest, fmt.Sprintf(format, args...))
}

// ValidateSkillScope validates the persisted scope on skills rows.
func ValidateSkillScope(scope string) (string, error) {
	s := strings.TrimSpace(strings.ToLower(scope))
	if s == "" {
		return api.SkillScopeUser, nil
	}
	switch s {
	case api.SkillScopeSystem, api.SkillScopeMarketplace, api.SkillScopeUser:
		return s, nil
	default:
		return "", Invalid("unsupported skill scope %q", scope)
	}
}

// ValidateSkillStatus validates a skill lifecycle status.
func ValidateSkillStatus(status string) (string, error) {
	s := strings.TrimSpace(strings.ToLower(status))
	if s == "" {
		return api.StatusDraft, nil
	}
	switch s {
	case api.StatusDraft, api.StatusPublished, api.StatusDisabled:
		return s, nil
	default:
		return "", Invalid("unsupported skill status %q", status)
	}
}

// ValidateOwnerStatusTransition enforces the owner axis of skill status
// changes. Only the owner's own user-scoped skill may move between draft and
// published; disabling a skill and re-enabling a disabled skill stay
// administrator actions.
func ValidateOwnerStatusTransition(existing api.SkillSummary, target string) error {
	if existing.Scope != api.SkillScopeUser {
		return fmt.Errorf("%w: owners may only change the status of user-scoped skills", api.ErrForbidden)
	}
	if target == api.StatusDisabled {
		return fmt.Errorf("%w: only administrators can disable a skill", api.ErrForbidden)
	}
	if existing.Status == api.StatusDisabled {
		return fmt.Errorf("%w: a disabled skill can only be re-enabled by an administrator", api.ErrForbidden)
	}
	if target == existing.Status || (target != api.StatusDraft && target != api.StatusPublished) {
		return Invalid("owner status changes are limited to draft <-> published transitions")
	}
	return nil
}

// NormalizeQueryScope validates the filter scope for ListSkills.
func NormalizeQueryScope(scope string) (string, error) {
	s := strings.TrimSpace(strings.ToLower(scope))
	if s == "" {
		return api.QueryScopeMarketplace, nil
	}
	switch s {
	case api.QueryScopeMarketplace, api.QueryScopeMine, api.QueryScopeCreated,
		api.QueryScopeFavorites, api.QueryScopeAdded:
		return s, nil
	default:
		return "", Invalid("unsupported list scope %q", scope)
	}
}

// NormalizeResolveScope validates the optional scope query parameter for ResolveSkills.
func NormalizeResolveScope(scope string) (string, error) {
	s := strings.TrimSpace(strings.ToLower(scope))
	if s == "" || s == api.DefaultScopeGlobal {
		return api.DefaultScopeGlobal, nil
	}
	switch s {
	case api.DefaultScopeCanvas, api.DefaultScopeDrama, api.DefaultScopePlatform:
		return s, nil
	default:
		return "", Invalid("unsupported resolve scope %q", scope)
	}
}

// NormalizePagination clamps page and page size into valid bounds.
func NormalizePagination(page, pageSize int) (int, int) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = api.DefaultPageSize
	}
	if pageSize > api.MaxPageSize {
		pageSize = api.MaxPageSize
	}
	return page, pageSize
}

// ValidateName checks a skill name.
func ValidateName(name string) (string, error) {
	n := strings.TrimSpace(name)
	if n == "" {
		return "", Invalid("skill name is required")
	}
	if len([]rune(n)) > MaxNameLength {
		return "", Invalid("skill name exceeds %d characters", MaxNameLength)
	}
	return n, nil
}

// ValidateSummary trims and bounds a skill summary.
func ValidateSummary(summary string) (string, error) {
	s := strings.TrimSpace(summary)
	if len([]rune(s)) > MaxSummaryLength {
		return "", Invalid("skill summary exceeds %d characters", MaxSummaryLength)
	}
	return s, nil
}

// NormalizeTags trims, deduplicates and bounds tags.
func NormalizeTags(tags []string) ([]string, error) {
	if len(tags) == 0 {
		return []string{}, nil
	}
	seen := make(map[string]bool, len(tags))
	out := make([]string, 0, len(tags))
	for _, raw := range tags {
		t := strings.TrimSpace(raw)
		if t == "" {
			continue
		}
		if len([]rune(t)) > MaxTagLength {
			return nil, Invalid("tag exceeds %d characters", MaxTagLength)
		}
		key := strings.ToLower(t)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, t)
	}
	if len(out) > MaxTags {
		return nil, Invalid("too many tags (max %d)", MaxTags)
	}
	return out, nil
}

// NormalizeSlug validates an explicit slug or derives one from name and fallbackID.
func NormalizeSlug(explicit, name, fallbackID string) (string, error) {
	if raw := strings.TrimSpace(strings.ToLower(explicit)); raw != "" {
		if len(raw) > MaxSlugLength || !isValidSlug(raw) {
			return "", Invalid("slug must contain lowercase ASCII letters, digits and hyphens only")
		}
		return raw, nil
	}
	base := slugify(name)
	if base == "" {
		suffix := shortID(fallbackID)
		if suffix == "" {
			return "", Invalid("unable to derive skill slug")
		}
		return "skill-" + suffix, nil
	}
	if len(base) > MaxSlugLength {
		base = strings.Trim(base[:MaxSlugLength], "-")
	}
	return base, nil
}

func isValidSlug(s string) bool {
	if s == "" || s[0] == '-' || s[len(s)-1] == '-' {
		return false
	}
	prevDash := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9'):
			prevDash = false
		case c == '-':
			if prevDash {
				return false
			}
			prevDash = true
		default:
			return false
		}
	}
	return true
}

func slugify(s string) string {
	var b strings.Builder
	lastDash := true
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastDash = false
		} else if !lastDash {
			b.WriteByte('-')
			lastDash = true
		}
	}
	return strings.Trim(b.String(), "-")
}

func shortID(id string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(id) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			if b.Len() >= 8 {
				break
			}
		}
	}
	return b.String()
}

// SanitizeFilePath enforces a clean relative POSIX package path with no traversal.
func SanitizeFilePath(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", Invalid("file path is required")
	}
	if strings.ContainsRune(raw, 0) {
		return "", Invalid("file path contains NUL byte")
	}
	for _, r := range raw {
		if unicode.IsControl(r) {
			return "", Invalid("file path contains control character")
		}
	}
	if strings.ContainsRune(raw, '\\') {
		return "", Invalid("file path must use forward slashes")
	}
	if strings.HasPrefix(raw, "/") {
		return "", Invalid("file path must be relative")
	}
	segments := strings.Split(raw, "/")
	for _, seg := range segments {
		if seg == "" || seg == "." || seg == ".." {
			return "", Invalid("invalid segment in file path %q", raw)
		}
	}
	cleaned := path.Clean(strings.Join(segments, "/"))
	if cleaned == "." || cleaned == "" || strings.HasPrefix(cleaned, "/") {
		return "", Invalid("invalid file path %q", raw)
	}
	return cleaned, nil
}

// ValidateFiles normalizes paths, rejects duplicates, infers MIME types and
// enforces per-file and total package size limits.
func ValidateFiles(files []api.SkillFileInput) ([]api.SkillFileInput, int64, error) {
	if len(files) == 0 {
		return nil, 0, Invalid("at least one skill file is required")
	}
	if len(files) > MaxFilesPerSave {
		return nil, 0, Invalid("too many files (max %d)", MaxFilesPerSave)
	}
	seen := make(map[string]bool, len(files))
	out := make([]api.SkillFileInput, 0, len(files))
	var total int64
	for _, f := range files {
		cleanPath, err := SanitizeFilePath(f.Path)
		if err != nil {
			return nil, 0, err
		}
		if seen[cleanPath] {
			return nil, 0, fmt.Errorf("%w: duplicate file path %q", api.ErrConflict, cleanPath)
		}
		seen[cleanPath] = true
		size := int64(len(f.Content))
		if size > MaxFileBytes {
			return nil, 0, Invalid("file %q exceeds %d bytes", cleanPath, MaxFileBytes)
		}
		total += size
		if total > MaxTotalPkgBytes {
			return nil, 0, Invalid("skill package exceeds %d bytes", MaxTotalPkgBytes)
		}
		mime := strings.TrimSpace(f.MimeType)
		if mime == "" {
			mime = GuessMimeType(cleanPath)
		}
		out = append(out, api.SkillFileInput{
			Path:     cleanPath,
			Content:  f.Content,
			MimeType: mime,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Path < out[j].Path
	})
	return out, total, nil
}

// GuessMimeType infers a safe text MIME type from the package file extension.
func GuessMimeType(cleanPath string) string {
	switch strings.ToLower(path.Ext(cleanPath)) {
	case ".md", ".markdown":
		return MarkdownMimeType
	case ".json":
		return "application/json; charset=utf-8"
	case ".yaml", ".yml":
		return "application/yaml; charset=utf-8"
	case ".js", ".mjs":
		return "text/javascript; charset=utf-8"
	case ".ts", ".mts":
		return "text/typescript; charset=utf-8"
	case ".py":
		return "text/x-python; charset=utf-8"
	case ".sh":
		return "text/x-shellscript; charset=utf-8"
	default:
		return PlainTextMimeType
	}
}

// ParsedMarkdown holds metadata extracted from a single-file Markdown skill.
type ParsedMarkdown struct {
	Name         string
	Summary      string
	Slug         string
	VersionLabel string
	Tags         []string
	Content      string
}

// ParseMarkdownSkill parses optional YAML-style frontmatter and headings from a
// single-file Markdown skill payload.
func ParseMarkdownSkill(raw string) (ParsedMarkdown, error) {
	if strings.TrimSpace(raw) == "" {
		return ParsedMarkdown{}, Invalid("markdown content is required")
	}
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	parsed := ParsedMarkdown{Content: normalized}
	body := normalized

	if strings.HasPrefix(normalized, "---\n") {
		rest := normalized[4:]
		if idx := strings.Index(rest, "\n---\n"); idx >= 0 {
			front := rest[:idx]
			body = rest[idx+5:]
			parseFrontmatter(front, &parsed)
		} else if strings.HasSuffix(rest, "\n---") {
			front := rest[:len(rest)-4]
			body = ""
			parseFrontmatter(front, &parsed)
		}
	}

	if parsed.Name == "" || parsed.Summary == "" {
		extractFromBody(body, &parsed)
	}
	return parsed, nil
}

func parseFrontmatter(front string, out *ParsedMarkdown) {
	lines := strings.Split(front, "\n")
	inTagsList := false
	for _, rawLine := range lines {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if inTagsList && strings.HasPrefix(trimmed, "- ") {
			item := unquote(strings.TrimSpace(strings.TrimPrefix(trimmed, "- ")))
			if item != "" {
				out.Tags = append(out.Tags, item)
			}
			continue
		}
		inTagsList = false
		colon := strings.IndexByte(trimmed, ':')
		if colon <= 0 {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(trimmed[:colon]))
		val := strings.TrimSpace(trimmed[colon+1:])
		switch key {
		case "name", "title":
			out.Name = unquote(val)
		case "summary", "description":
			out.Summary = unquote(val)
		case "slug":
			out.Slug = unquote(val)
		case "version", "version_label":
			out.VersionLabel = unquote(val)
		case "tags":
			if val == "" {
				inTagsList = true
				continue
			}
			out.Tags = append(out.Tags, parseInlineList(val)...)
		}
	}
}

func parseInlineList(val string) []string {
	trimmed := strings.TrimSpace(val)
	trimmed = strings.TrimPrefix(trimmed, "[")
	trimmed = strings.TrimSuffix(trimmed, "]")
	if strings.TrimSpace(trimmed) == "" {
		return nil
	}
	parts := strings.Split(trimmed, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if item := unquote(strings.TrimSpace(p)); item != "" {
			out = append(out, item)
		}
	}
	return out
}

func unquote(s string) string {
	if len(s) >= 2 {
		if (s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'') {
			return strings.TrimSpace(s[1 : len(s)-1])
		}
	}
	return s
}

func extractFromBody(body string, out *ParsedMarkdown) {
	for _, line := range strings.Split(body, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "#") {
			if out.Name == "" {
				heading := strings.TrimSpace(strings.TrimLeft(trimmed, "#"))
				if heading != "" {
					out.Name = heading
				}
			}
			continue
		}
		if out.Summary == "" {
			runes := []rune(trimmed)
			if len(runes) > 240 {
				out.Summary = string(runes[:240])
			} else {
				out.Summary = trimmed
			}
			if out.Name != "" {
				return
			}
		}
	}
}

// BlankMarkdown produces a minimal starter SKILL.md document.
func BlankMarkdown(name, summary string) string {
	var b strings.Builder
	b.WriteString("# ")
	b.WriteString(name)
	b.WriteString("\n\n")
	if summary != "" {
		b.WriteString(summary)
		b.WriteString("\n")
	} else {
		b.WriteString("Describe instructions for this skill here.\n")
	}
	return b.String()
}

// PickEntryFile selects SKILL.md (case-insensitive), else the first Markdown
// file, else the first file alphabetically.
func PickEntryFile(files []api.SkillPackageFile) (entryPath, instructions string) {
	if len(files) == 0 {
		return "", ""
	}
	var firstMD *api.SkillPackageFile
	for i := range files {
		f := &files[i]
		base := strings.ToUpper(path.Base(f.Path))
		if base == strings.ToUpper(PrimaryEntryFile) {
			return f.Path, f.Content
		}
		if firstMD == nil && (strings.EqualFold(path.Ext(f.Path), ".md") || strings.EqualFold(path.Ext(f.Path), ".markdown")) {
			firstMD = f
		}
	}
	if firstMD != nil {
		return firstMD.Path, firstMD.Content
	}
	return files[0].Path, files[0].Content
}

// EstimateTokens computes a deterministic byte-based token approximation
// (~4 UTF-8 bytes per token, rounded up).
func EstimateTokens(byteCount int64) int64 {
	if byteCount <= 0 {
		return 0
	}
	return (byteCount + 3) / 4
}

// NextVersionLabel picks an explicit label or bumps vN -> v(N+1) (or fallback v<rev>).
func NextVersionLabel(explicit string, nextRevision int64) string {
	if v := strings.TrimSpace(explicit); v != "" {
		return v
	}
	return fmt.Sprintf("v%d", nextRevision)
}

// IsVisibleToCaller reports whether caller may read a skill on the user axis.
func IsVisibleToCaller(skill api.SkillSummary, callerUserID string) bool {
	if callerUserID == "" {
		return false
	}
	if skill.OwnerUserID == callerUserID {
		return true
	}
	return (skill.Scope == api.SkillScopeSystem || skill.Scope == api.SkillScopeMarketplace) &&
		skill.Status == api.StatusPublished
}

// IsResolvableForCaller reports whether a skill may enter the caller's Agent
// runtime prompt snapshot. Disabled skills never resolve. Defaults and skills
// owned by others require StatusPublished; a caller's own user-scoped skill may
// also resolve while in StatusDraft so personal skills work immediately without
// marketplace publication.
func IsResolvableForCaller(skill api.SkillSummary, callerUserID, source string) bool {
	if skill.Status == api.StatusDisabled {
		return false
	}
	if source == api.ResolvedSourceUser {
		if skill.Scope == api.SkillScopeUser && callerUserID != "" && skill.OwnerUserID == callerUserID {
			return skill.Status == api.StatusDraft || skill.Status == api.StatusPublished
		}
		return skill.Status == api.StatusPublished && IsVisibleToCaller(skill, callerUserID)
	}
	return skill.Status == api.StatusPublished
}
