package skill

import (
	"fmt"
	"html"
	"regexp"
	"sort"
	"strings"
)

const RuntimeLegacy = "legacy-go"
const RuntimeNative = "pi-native"

var nativeSkillPromptCWD = regexp.MustCompile(`<cwd>\n([^\r\n]+)\n</cwd>`)
var nativeSkillWorkerCWD = regexp.MustCompile(`^(?:/|[A-Za-z]:/).*/canvas-pi-run-[^/]+/cwd$`)

// NativeSelection contains frozen skill facts, without repository or mutable authorization state.
type NativeSelection struct {
	ID           string
	NativeName   string
	Name         string
	Description  string
	VersionID    string
	Version      string
	VersionLabel string
	Hash         string
	Instruction  string
	NativeFiles  []NativeFile
	Files        []NativeFile
}

type NativeFile struct {
	Path     string `json:"path"`
	SHA256   string `json:"sha256"`
	Size     int64  `json:"size"`
	MimeType string `json:"mimeType,omitempty"`
	Text     bool   `json:"text"`
}

// NativeSnapshot is the native view of one selected Skill. The Go Skill ID,
// version ID and content hash are the authorization identity; nativeName is
// only a stable Pi directory name.
type NativeSnapshot struct {
	ID           string       `json:"id"`
	NativeName   string       `json:"nativeName"`
	DisplayName  string       `json:"displayName"`
	Description  string       `json:"description"`
	VersionID    string       `json:"versionId"`
	Version      string       `json:"version"`
	ContentHash  string       `json:"contentHash"`
	EntryPath    string       `json:"entryPath"`
	Files        []NativeFile `json:"files"`
	EntryContent string       `json:"entryContent,omitempty"`
}

func PromptIdentity(prompt string, names []string) string {
	matches := nativeSkillPromptCWD.FindAllStringSubmatchIndex(prompt, -1)
	if len(matches) == 0 {
		return prompt
	}
	match := matches[len(matches)-1]
	cwd := strings.ReplaceAll(prompt[match[2]:match[3]], "\\", "/")
	if !nativeSkillWorkerCWD.MatchString(cwd) {
		return prompt
	}
	prompt = prompt[:match[2]] + "canvas-agent-run" + prompt[match[3]:]
	for _, name := range names {
		location := cwd + "/skills/" + name + "/SKILL.md"
		for _, candidate := range []string{location, strings.ReplaceAll(location, "/", "\\")} {
			escaped := strings.ReplaceAll(html.EscapeString(candidate), "&#39;", "&apos;")
			escaped = strings.ReplaceAll(escaped, "&#34;", "&quot;")
			prompt = strings.ReplaceAll(prompt, "<location>"+escaped+"</location>", "<location>skills/"+name+"/SKILL.md</location>")
		}
	}
	return prompt
}

func MakeNativeSnapshot(skill NativeSelection) (NativeSnapshot, error) {
	nativeName := strings.TrimSpace(skill.NativeName)
	if nativeName == "" {
		nativeName = NativeName(skill.ID)
	}
	files := append([]NativeFile(nil), skill.NativeFiles...)
	if len(files) == 0 {
		for _, file := range skill.Files {
			path, hash := file.Path, file.SHA256
			if IsTextPath(path) {
				files = append(files, NativeFile{Path: path, SHA256: hash, Text: true})
			}
		}
	}
	if len(files) == 0 && strings.TrimSpace(skill.Instruction) != "" {
		files = []NativeFile{{Path: EntryPath, Text: true}}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return NativeSnapshot{
		ID: skill.ID, NativeName: nativeName, DisplayName: skill.Name,
		Description: NormalizeDescription(skill.Description, skill.Name),
		VersionID:   firstNonEmpty(skill.VersionID, skill.Version, skill.ID+":"+skill.Hash),
		Version:     firstNonEmpty(skill.VersionLabel, skill.Version), ContentHash: skill.Hash,
		EntryPath: EntryPath, Files: files,
	}, nil
}

func NativeSnapshots(skills []NativeSelection) ([]NativeSnapshot, error) {
	result := make([]NativeSnapshot, 0, len(skills))
	seen := map[string]string{}
	for _, skill := range skills {
		snapshot, err := MakeNativeSnapshot(skill)
		if err != nil {
			return nil, err
		}
		if _, ok := seen[snapshot.NativeName]; ok {
			return nil, fmt.Errorf("native Skill name collision: %s", snapshot.NativeName)
		}
		seen[snapshot.NativeName] = snapshot.ID
		result = append(result, snapshot)
	}
	return result, nil
}
