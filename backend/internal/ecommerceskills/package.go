package ecommerceskills

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"yingce/backend/internal/kernel"
)

// MaxPackageBytes bounds one uploaded or downloaded ecommerce skill package.
const MaxPackageBytes int64 = 1 << 30

var skillLink = regexp.MustCompile("\\]\\(<?([^\\r\\n)]+)>?\\)|`([^`\\r\\n]+\\.(?:md|markdown|txt))`")

// InstalledTerms extracts the bounded keyword list used to match an installed
// skill to a product brief. Only the skill name and description are scanned.
func InstalledTerms(text string) []string {
	result := []string{}
	seen := map[string]bool{}
	add := func(term string) {
		if len([]rune(term)) >= 2 && !seen[term] && len(result) < 200 {
			seen[term] = true
			result = append(result, term)
		}
	}
	text = strings.ToLower(text)
	for _, word := range strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) }) {
		runes := []rune(word)
		if len(runes) < 30 {
			add(word)
		}
		for i := 0; i+1 < len(runes); i++ {
			if unicode.Is(unicode.Han, runes[i]) && unicode.Is(unicode.Han, runes[i+1]) {
				add(string(runes[i : i+2]))
			}
		}
	}
	return result
}

// References resolves packaged markdown references of one skill file. Only
// package members are inputs; explicit broken links still fail at read time.
func References(from, body string, files map[string]bool) []string {
	var result []string
	for _, match := range skillLink.FindAllStringSubmatch(body, -1) {
		raw := strings.Trim(strings.TrimSpace(match[1]+match[2]), "<>")
		if strings.Contains(raw, ":") || strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "\\") {
			continue
		}
		raw = strings.SplitN(strings.SplitN(raw, "#", 2)[0], "?", 2)[0]
		raw = strings.Trim(strings.SplitN(raw, " \"", 2)[0], "<>")
		ext := strings.ToLower(path.Ext(raw))
		if ext != ".md" && ext != ".markdown" && ext != ".txt" {
			continue
		}
		resolved := path.Clean(path.Join(path.Dir(from), strings.ReplaceAll(raw, "\\", "/")))
		if resolved == ".." || strings.HasPrefix(resolved, "../") {
			continue
		}
		// Inline code often names a proposed output such as `analysis.md`.
		if match[2] != "" && !files[resolved] {
			continue
		}
		result = append(result, resolved)
	}
	return result
}

// ReadPackage reads one ZIP skill package, selects its single SKILL.md (or the
// requested subdirectory) and returns the bounded planning text plus manifest.
func ReadPackage(filename, subdir string) ([]byte, string, error) {
	reader, err := zip.OpenReader(filename)
	if err != nil {
		return nil, "", invalidInput("ZIP 技能包无效")
	}
	defer reader.Close()
	if len(reader.File) > 50000 {
		return nil, "", invalidInput("技能包文件数量超过 50000")
	}
	manifest, err := packageManifest(reader.File, subdir)
	if err != nil {
		return nil, "", err
	}
	texts, err := packageTexts(reader.File, path.Dir(manifest.Name))
	if err != nil {
		return nil, "", err
	}
	return readPackageTexts(texts)
}

func packageManifest(entries []*zip.File, subdir string) (*zip.File, error) {
	var total uint64
	manifests := []*zip.File{}
	seen := map[string]bool{}
	for _, entry := range entries {
		name := strings.ReplaceAll(entry.Name, "\\", "/")
		clean := path.Clean(name)
		if strings.HasPrefix(clean, "/") || clean == ".." || strings.HasPrefix(clean, "../") || strings.Contains(clean, ":") || entry.Mode()&os.ModeSymlink != 0 {
			return nil, invalidInput("技能包包含不安全路径或软链接")
		}
		if entry.FileInfo().IsDir() {
			continue
		}
		if seen[clean] {
			return nil, invalidInput("技能包包含重复路径")
		}
		seen[clean] = true
		if entry.UncompressedSize64 > uint64(MaxPackageBytes)-total {
			return nil, invalidInput("文件太大，技能包解压后不能超过 1GB")
		}
		total += entry.UncompressedSize64
		if path.Base(clean) == "SKILL.md" && (subdir == "" || strings.HasSuffix(path.Dir(clean), "/"+subdir) || path.Dir(clean) == subdir) {
			manifests = append(manifests, entry)
		}
	}
	if len(manifests) != 1 {
		return nil, invalidInput("请选择仅含一个 SKILL.md 的技能目录；合集请指定子目录")
	}
	return manifests[0], nil
}

func packageTexts(entries []*zip.File, root string) (map[string]*zip.File, error) {
	texts := map[string]*zip.File{}
	for _, entry := range entries {
		rel := strings.TrimPrefix(entry.Name, root+"/")
		if root == "." {
			rel = entry.Name
		}
		if rel == entry.Name && root != "." {
			continue
		}
		ext := strings.ToLower(path.Ext(rel))
		if ext != ".md" && ext != ".txt" && ext != ".markdown" {
			continue
		}
		if entry.UncompressedSize64 > 32000 {
			if rel == "SKILL.md" {
				return nil, invalidInput("SKILL.md 正文超过 32KB，请精简策划方法")
			}
			continue
		}
		texts[rel] = entry
	}
	return texts, nil
}

func readPackageTexts(texts map[string]*zip.File) ([]byte, string, error) {
	queue := []string{"SKILL.md"}
	visited := map[string]bool{}
	blocks := []string{}
	size := 0
	files := map[string]bool{}
	manifest := ""
	for name := range texts {
		files[name] = true
	}
	for len(queue) > 0 {
		name := queue[0]
		queue = queue[1:]
		if visited[name] {
			continue
		}
		visited[name] = true
		entry, ok := texts[name]
		if !ok {
			return nil, "", invalidInput("技能引用缺失、非文本或超过 32KB：" + name)
		}
		f, err := entry.Open()
		if err != nil {
			return nil, "", err
		}
		b, err := io.ReadAll(io.LimitReader(f, 32001))
		f.Close()
		if err != nil {
			return nil, "", err
		}
		if !utf8.Valid(b) || len(b) > 32000 {
			return nil, "", invalidInput("技能文本过大或不是 UTF-8：" + name)
		}
		body := string(b)
		if name == "SKILL.md" {
			manifest = body
		}
		size += len(body)
		if size > 32000 || len(visited) > 12 {
			return nil, "", invalidInput("技能及引用正文超过 32KB 或 12 个文本文件")
		}
		blocks = append(blocks, "文件 "+name+"：\n"+body)
		queue = append(queue, References(name, body, files)...)
	}
	return []byte(strings.Join(blocks, "\n\n")), manifest, nil
}

// InstallReader stores one uploaded ZIP or Markdown package on disk and returns
// its record. The caller owns admin checks, source metadata and commit.
func (i *Installer) InstallReader(reader io.Reader, filename, subdir string) (InstalledSkill, error) {
	return ExtractReader(i.dataDir, reader, filename, subdir)
}

// ExtractReader writes one package under dataDir and returns its record without
// persisting anything. It is also used by callers that validate a package
// before deciding whether to install it.
func ExtractReader(dataDir string, reader io.Reader, filename, subdir string) (InstalledSkill, error) {
	var item InstalledSkill
	dir := filepath.Join(dataDir, "ecommerce-skill-packages")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return item, err
	}
	f, err := os.CreateTemp(dir, "package-*")
	if err != nil {
		return item, err
	}
	temp := f.Name()
	defer os.Remove(temp)
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, hash), io.LimitReader(reader, MaxPackageBytes+1))
	closeErr := f.Close()
	if err != nil {
		return item, err
	}
	if closeErr != nil {
		return item, closeErr
	}
	if n == 0 || n > MaxPackageBytes {
		return item, invalidInput("文件太大或为空，电商 Skills 最大支持 1GB")
	}
	var body []byte
	var manifest string
	if strings.EqualFold(filepath.Ext(filename), ".zip") {
		body, manifest, err = ReadPackage(temp, subdir)
	} else {
		if n > 32000 {
			return item, invalidInput("Markdown 正文不能超过 32KB，大型附件请使用 ZIP")
		}
		body, err = os.ReadFile(temp)
		manifest = string(body)
	}
	if err != nil {
		return item, err
	}
	if !utf8.Valid(body) || strings.TrimSpace(manifest) == "" {
		return item, invalidInput("技能正文必须是 UTF-8 文本")
	}
	name := strings.TrimSuffix(filepath.Base(filename), filepath.Ext(filename))
	description := "用户安装的电商策划方法"
	// Accept the common scalar frontmatter without treating it as executable config.
	for _, line := range strings.Split(manifest, "\n") {
		if strings.HasPrefix(line, "name:") {
			name = strings.Trim(strings.TrimSpace(strings.TrimPrefix(line, "name:")), "\"'")
		}
		if strings.HasPrefix(line, "description:") {
			description = strings.Trim(strings.TrimSpace(strings.TrimPrefix(line, "description:")), "\"'")
		}
	}
	if len([]rune(name)) > 80 || name == "" {
		return item, invalidInput("技能名称必须为 1-80 个字符")
	}
	if len([]rune(description)) > 500 {
		description = string([]rune(description)[:500])
	}
	id := "installed-" + kernel.NewID()
	key := id + filepath.Ext(filename)
	if err := os.Rename(temp, filepath.Join(dir, key)); err != nil {
		return item, err
	}
	now := time.Now().UTC()
	item = InstalledSkill{ManagedSkill: ManagedSkill{ID: id, Name: name, Description: description, Group: "用户安装", Origin: "user-installed", Version: now.Format("20060102.150405"), Instructions: string(body), ContentHash: hex.EncodeToString(hash.Sum(nil)), Priority: 12, PureProduct: true, Terms: InstalledTerms(name + " " + description), Types: []string{}, Categories: []string{}, Platforms: []string{}}, PackageKey: key, LastCheckedAt: now, LastSyncedAt: now}
	return item, nil
}
