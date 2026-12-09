package skill

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"html"
	"path"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// EntryPath 是技能包的入口文件。
const EntryPath = "SKILL.md"

// Pi 原生技能面限制。名称与描述会进入系统前缀，必须在冻结时收敛到稳定上限。
const (
	NativeNameMaxLength = 64
	DescriptionMaxRunes = 500
	ReadMaxRunes        = 12_000
	ReadDefaultLimit    = 12_000
	readPathMaxBytes    = 1000
)

// ErrVersionChanged 表示技能在冻结过程中发生了版本或内容变化。
var ErrVersionChanged = errors.New("skill version changed while freezing the run snapshot")

// ErrMissingEntry 表示版本缺少 SKILL.md。
var ErrMissingEntry = errors.New("skill version is missing SKILL.md")

// Version 是一次冻结的技能版本身份。
type Version struct {
	SkillID     string
	VersionID   string
	Version     string
	ContentHash string
}

// Matches reports whether the current version facts still equal the frozen ones.
func (v Version) Matches(currentID, currentHash string) bool {
	return v.VersionID == currentID && v.ContentHash == currentHash
}

// RequireVersion rejects a skill whose live version no longer matches the
// selection frozen for this run.
func RequireVersion(expectedID, expectedHash, currentID, currentHash string) error {
	if expectedID != currentID || expectedHash != currentHash {
		return ErrVersionChanged
	}
	return nil
}

// File is the immutable, non-secret file metadata exposed to the Pi worker.
type File struct {
	Path     string `json:"path"`
	SHA256   string `json:"sha256"`
	Size     int64  `json:"size"`
	MimeType string `json:"mimeType,omitempty"`
	Text     bool   `json:"text"`
}

// Snapshot is the frozen model of one selected Skill. VersionID and ContentHash
// are the authorization identity; NativeName is only a stable directory name.
type Snapshot struct {
	Source       string            `json:"source,omitempty"`
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	Description  string            `json:"description,omitempty"`
	Version      string            `json:"version"`
	Hash         string            `json:"hash"`
	Instruction  string            `json:"instruction,omitempty"`
	Files        map[string]string `json:"files,omitempty"`
	NativeName   string            `json:"nativeName,omitempty"`
	VersionID    string            `json:"versionId,omitempty"`
	VersionLabel string            `json:"versionLabel,omitempty"`
	NativeFiles  []File            `json:"nativeFiles,omitempty"`
}

// PackageFile is one file row of a frozen skill version.
type PackageFile struct {
	Path     string
	SHA256   string
	Size     int64
	MimeType string
}

// BuildSnapshot freezes a skill version from repository file rows. Only text
// references are listed; executable or binary packages are never exposed.
func BuildSnapshot(version Version, displayName, description string, files []PackageFile) (Snapshot, error) {
	entry := ""
	for _, file := range files {
		if file.Path == EntryPath {
			entry = file.Path
			break
		}
	}
	if entry == "" {
		return Snapshot{}, fmt.Errorf("%w: %s", ErrMissingEntry, version.SkillID)
	}
	snapshot := Snapshot{
		ID: version.SkillID, Name: displayName, Description: description,
		Version: version.Version, VersionID: version.VersionID, VersionLabel: version.Version,
		NativeName: NativeName(version.SkillID), Hash: version.ContentHash,
		Files: map[string]string{EntryPath: ""},
	}
	for _, file := range files {
		if file.Path == EntryPath || !IsTextPath(file.Path) {
			continue
		}
		snapshot.Files[file.Path] = ""
	}
	for _, file := range files {
		if file.Path == EntryPath || IsTextPath(file.Path) {
			snapshot.NativeFiles = append(snapshot.NativeFiles, File{
				Path: file.Path, SHA256: file.SHA256, Size: file.Size, MimeType: file.MimeType, Text: true,
			})
		}
	}
	sort.Slice(snapshot.NativeFiles, func(i, j int) bool { return snapshot.NativeFiles[i].Path < snapshot.NativeFiles[j].Path })
	return snapshot, nil
}

// NativeName derives a stable Pi directory name from the Go skill ID only.
// Display names are author-controlled and must not be able to collide.
func NativeName(skillID string) string {
	digest := sha256.Sum256([]byte(skillID))
	name := "skill-" + hex.EncodeToString(digest[:])[:24]
	if len(name) > NativeNameMaxLength {
		return name[:NativeNameMaxLength]
	}
	return name
}

// NormalizeDescription trims and single-lines the model-facing description.
func NormalizeDescription(description, fallback string) string {
	description = strings.TrimSpace(description)
	if description == "" {
		description = strings.TrimSpace(fallback)
	}
	if description == "" {
		description = "Use this skill when the task matches its workflow."
	}
	if utf8.RuneCountInString(description) > DescriptionMaxRunes {
		runes := []rune(description)
		description = strings.TrimSpace(string(runes[:DescriptionMaxRunes])) + "…"
	}
	return strings.ReplaceAll(strings.ReplaceAll(description, "\r", " "), "\n", " ")
}

// IsTextPath reports whether a skill package file is readable model text.
func IsTextPath(path string) bool {
	lower := strings.ToLower(path)
	return strings.HasSuffix(lower, ".md") || strings.HasSuffix(lower, ".txt") || strings.HasSuffix(lower, ".json")
}

// NormalizeReadPath validates a worker-supplied read path and returns its clean
// form. Absolute paths, traversal, .git and drive/stream separators are refused.
func NormalizeReadPath(value string) (string, error) {
	value = strings.ReplaceAll(strings.TrimSpace(value), "\\", "/")
	if value == "" || strings.ContainsRune(value, 0) || strings.HasPrefix(value, "/") {
		return "", errors.New("Skill file path is invalid")
	}
	clean := path.Clean(value)
	for _, segment := range strings.Split(value, "/") {
		if segment == ".." || segment == "." || segment == "" || segment == ".git" || strings.Contains(segment, ":") {
			return "", errors.New("Skill file path escapes the Skill directory")
		}
	}
	if clean == "." || strings.HasPrefix(clean, ".git/") {
		return "", errors.New("Skill file path escapes the Skill directory")
	}
	if len(clean) > readPathMaxBytes {
		return "", errors.New("Skill file path is too long")
	}
	return clean, nil
}

// NormalizeEntry builds the canonical SKILL.md body Pi reads: YAML frontmatter
// with the frozen native name and description, followed by the authored body
// with any pre-existing frontmatter removed.
func NormalizeEntry(nativeName, displayName, description, instruction string) (string, error) {
	name := strings.TrimSpace(nativeName)
	if name == "" {
		name = NativeName(displayName)
	}
	if len(name) == 0 || len(name) > NativeNameMaxLength {
		return "", errors.New("invalid native Skill name")
	}
	description = NormalizeDescription(description, displayName)
	body := instruction
	if first, rest, ok := strings.Cut(body, "\n"); ok && strings.TrimSuffix(first, "\r") == "---" {
		for {
			line, remaining, hasNewline := strings.Cut(rest, "\n")
			if strings.TrimSuffix(line, "\r") == "---" {
				body = remaining
				break
			}
			if !hasNewline {
				break
			}
			rest = remaining
		}
	}
	if !utf8.ValidString(body) {
		return "", errors.New("native Skill entry is not UTF-8")
	}
	return "---\nname: " + strconv.Quote(name) + "\ndescription: " + strconv.Quote(description) + "\n---\n" + body, nil
}

// EntryDigest returns the digest and byte size of the canonical entry body.
func EntryDigest(nativeName, displayName, description, instruction string) (string, int64, error) {
	entry, err := NormalizeEntry(nativeName, displayName, description, instruction)
	if err != nil {
		return "", 0, err
	}
	digest := sha256.Sum256([]byte(entry))
	return hex.EncodeToString(digest[:]), int64(len(entry)), nil
}

// IndexContextBytes estimates the always-present index cost of one skill:
// escaped native name, description and entry location plus Pi's XML wrapper.
func IndexContextBytes(nativeName, displayName, description string) int64 {
	name := firstNonEmpty(nativeName, NativeName(displayName))
	description = NormalizeDescription(description, displayName)
	location := "skills/" + name + "/" + EntryPath
	return int64(len(html.EscapeString(name)) + len(html.EscapeString(description)) + len(html.EscapeString(location)) + 1024)
}

// Page is one rune-based read page.
type Page struct {
	Offset     int
	Limit      int
	Content    string
	HasMore    bool
	TotalRunes int
}

// ReadPage pages a text body by runes, refusing negative or oversized ranges.
func ReadPage(content string, offset, limit int) (Page, error) {
	if offset < 0 || limit < 0 || limit > ReadMaxRunes {
		return Page{}, errors.New("Skill read range is invalid")
	}
	if limit == 0 {
		limit = ReadDefaultLimit
	}
	runes := []rune(content)
	if offset > len(runes) {
		offset = len(runes)
	}
	end := offset + limit
	if end > len(runes) {
		end = len(runes)
	}
	return Page{Offset: offset, Limit: limit, Content: string(runes[offset:end]), HasMore: end < len(runes), TotalRunes: len(runes)}, nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
