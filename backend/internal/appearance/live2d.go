package appearance

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"image/png"
	"io"
	"path"
	"strings"
	"unicode"
)

const Live2DMaxBytes int64 = 128 << 20
const live2DMaxExpanded uint64 = 384 << 20
const live2DMaxFileBytes int64 = 128 << 20

// Live2DMaxFileBytes 供 app 的模型资源读取复用同一上限。
const Live2DMaxFileBytes = live2DMaxFileBytes

type Live2DImport struct {
	ResourceID string `json:"resourceId"`
	Entry      string `json:"entry"`
}
type live2DNamedFile struct {
	Name string `json:"Name"`
	File string `json:"File"`
}
type live2DMotion struct {
	File        string  `json:"File"`
	Sound       string  `json:"Sound"`
	FadeInTime  float64 `json:"FadeInTime"`
	FadeOutTime float64 `json:"FadeOutTime"`
}
type live2DReferences struct {
	Moc         string                    `json:"Moc"`
	Textures    []string                  `json:"Textures"`
	Physics     string                    `json:"Physics"`
	Pose        string                    `json:"Pose"`
	DisplayInfo string                    `json:"DisplayInfo"`
	UserData    string                    `json:"UserData"`
	Expressions []live2DNamedFile         `json:"Expressions"`
	Motions     map[string][]live2DMotion `json:"Motions"`
}

// live2DArchive 保存一次校验的中间状态，避免把 48 分支塞进单个函数。
type live2DArchive struct {
	files         map[string]*zip.File
	entry         string
	texturePixels int64
}

func ValidLive2DFileName(name string) bool {
	return name != "" && len(name) <= 240 && path.Clean(name) == name && !strings.HasPrefix(name, "/") && name != ".." && !strings.HasPrefix(name, "../") && !strings.ContainsAny(name, "\\:%?#") && strings.IndexFunc(name, unicode.IsControl) == -1
}

func ReadLive2DFile(file *zip.File, max int64) ([]byte, error) {
	return readLive2DFile(file, max)
}

func readLive2DFile(file *zip.File, max int64) ([]byte, error) {
	if file.UncompressedSize64 > uint64(max) {
		return nil, badRequest("Live2D 文件超过大小限制")
	}
	r, err := file.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	data, err := io.ReadAll(io.LimitReader(r, max+1))
	if err != nil {
		return nil, badRequest("Live2D 文件损坏")
	}
	if int64(len(data)) > max {
		return nil, badRequest("Live2D 文件超过大小限制")
	}
	return data, nil
}

// ValidateLive2DArchive 校验模型包结构与 model3.json 引用，返回入口路径。
// Never extract uploaded paths to disk. Only validated data files are served from the archive.
func ValidateLive2DArchive(reader io.ReaderAt, size int64) (string, error) {
	if size <= 0 || size > Live2DMaxBytes {
		return "", badRequest("Live2D ZIP 须为非空文件且不超过 128 MiB")
	}
	z, err := zip.NewReader(reader, size)
	if err != nil {
		return "", badRequest("无法读取 Live2D ZIP")
	}
	if len(z.File) > 256 {
		return "", badRequest("Live2D ZIP 最多 256 个条目")
	}
	archive := live2DArchive{files: map[string]*zip.File{}}
	if err := archive.scan(z.File); err != nil {
		return "", err
	}
	if archive.entry == "" {
		return "", badRequest("模型包缺少 model3.json 入口")
	}
	if err := archive.verifyManifest(); err != nil {
		return "", err
	}
	return archive.entry, nil
}

// scan 遍历条目，校验路径、类型、大小和纹理预算，并定位唯一 model3.json。
func (a *live2DArchive) scan(entries []*zip.File) error {
	folded := map[string]bool{}
	var total uint64
	for _, f := range entries {
		name := strings.TrimSuffix(f.Name, "/")
		if !ValidLive2DFileName(name) {
			return badRequest("模型包包含非法路径")
		}
		if folded[strings.ToLower(name)] {
			return badRequest("模型包包含重复路径")
		}
		folded[strings.ToLower(name)] = true
		if f.FileInfo().IsDir() {
			continue
		}
		if !f.Mode().IsRegular() {
			return badRequest("模型包仅允许普通文件")
		}
		if f.UncompressedSize64 > uint64(live2DMaxFileBytes) || total > live2DMaxExpanded-f.UncompressedSize64 {
			return badRequest("模型包解压内容超过限制")
		}
		total += f.UncompressedSize64
		if err := a.addFile(f, name); err != nil {
			return err
		}
	}
	return nil
}

// addFile 校验单文件内容（JSON、moc3、PNG）并登记。
func (a *live2DArchive) addFile(f *zip.File, name string) error {
	ext := strings.ToLower(path.Ext(name))
	if ext != ".json" && ext != ".moc3" && ext != ".png" {
		return badRequest("仅支持 JSON、moc3 和 PNG；请移除脚本、音频及其他文件")
	}
	data, err := readLive2DFile(f, live2DMaxFileBytes)
	if err != nil {
		return err
	}
	switch ext {
	case ".json":
		if len(data) > 2<<20 || !json.Valid(data) {
			return badRequest("模型 JSON 无效或超过 2 MiB")
		}
	case ".moc3":
		if len(data) < 4 || string(data[:4]) != "MOC3" {
			return badRequest("模型 moc3 文件无效")
		}
	case ".png":
		if err := a.addTexture(data); err != nil {
			return err
		}
	}
	a.files[name] = f
	if strings.HasSuffix(name, ".model3.json") {
		if a.entry != "" {
			return badRequest("一个 ZIP 只能包含一个 model3.json")
		}
		a.entry = name
	}
	return nil
}

func (a *live2DArchive) addTexture(data []byte) error {
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width > 4096 || cfg.Height > 4096 {
		return badRequest("纹理须为有效 PNG，且不超过 4096×4096")
	}
	a.texturePixels += int64(cfg.Width) * int64(cfg.Height)
	if a.texturePixels > 32*1024*1024 {
		return badRequest("模型纹理总像素超过 32 Mi，需压缩纹理")
	}
	return nil
}

func (a *live2DArchive) verifyManifest() error {
	data, err := readLive2DFile(a.files[a.entry], 2<<20)
	if err != nil {
		return err
	}
	var manifest struct {
		Version        int             `json:"Version"`
		FileReferences json.RawMessage `json:"FileReferences"`
	}
	if json.Unmarshal(data, &manifest) != nil || manifest.Version != 3 {
		return badRequest("仅支持 model3.json Version 3")
	}
	var refs live2DReferences
	decoder := json.NewDecoder(bytes.NewReader(manifest.FileReferences))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&refs); err != nil {
		return badRequest("模型资源引用格式不受支持")
	}
	if refs.Moc == "" || len(refs.Textures) == 0 || len(refs.Textures) > 8 {
		return badRequest("模型须包含 moc3 和 1–8 张纹理")
	}
	return a.verifyReferences(refs)
}

func (a *live2DArchive) verifyReferences(refs live2DReferences) error {
	if err := a.check(refs.Moc, ".moc3", true); err != nil {
		return err
	}
	for _, name := range refs.Textures {
		if err := a.check(name, ".png", true); err != nil {
			return err
		}
	}
	for _, name := range []string{refs.Physics, refs.Pose, refs.DisplayInfo, refs.UserData} {
		if err := a.check(name, ".json", false); err != nil {
			return err
		}
	}
	for _, expression := range refs.Expressions {
		if err := a.check(expression.File, ".exp3.json", true); err != nil {
			return err
		}
	}
	for _, motions := range refs.Motions {
		for _, motion := range motions {
			if motion.Sound != "" {
				return badRequest("首期不支持模型音频，请移除 Sound 引用")
			}
			if err := a.check(motion.File, ".motion3.json", true); err != nil {
				return err
			}
		}
	}
	return nil
}

func (a *live2DArchive) check(name, suffix string, required bool) error {
	if name == "" && !required {
		return nil
	}
	if !ValidLive2DFileName(name) || !strings.HasSuffix(strings.ToLower(name), suffix) || a.files[path.Join(path.Dir(a.entry), name)] == nil {
		return badRequest("模型资源缺失、路径非法或类型不符：" + name)
	}
	return nil
}
