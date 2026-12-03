// 节点目录的字段文件索引：ls -l、错误文案与字段文件寻址的唯一数据源。
//
// 索引完全从 Field 声明派生（AddressKey + Kind 后缀），不维护第二张名字表；
// 只读产物 result.* 是独立投影，读 mediaVersions / currentMediaVersionId / status，
// 不是 Field 声明（06 F15/F17）。
package app

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"yingce/backend/internal/assets"
	"yingce/backend/internal/canvas/capability"
)

// canvasShellModelFieldPath 是 model 字段的唯一判据：与生成合同的 descriptor.Path 一致。
// 读边界只凭它认出模型字段，不在多处散落 "model" 字面量。
const canvasShellModelFieldPath = "metadata.generationSpec.modelSelection"

// canvasShellFieldSuffix 是 Kind → 扩展名的唯一实现（06 §2）。新增字段只声明 Kind，
// 后缀自动确定；不存在第二张后缀映射表。
func canvasShellFieldSuffix(kind string) (string, bool) {
	switch kind {
	case capability.KindString:
		return ".txt", true
	case capability.KindNumber:
		return ".num", true
	case capability.KindBoolean:
		return ".bool", true
	case capability.KindStrings:
		return ".list", true
	case capability.KindMap, capability.KindCollection:
		return ".json", true
	}
	return "", false
}

// canvasShellProductSuffix 是媒体节点类型 → 只读产物后缀。产物不属于 Field 声明，
// 所以不在 canvasShellFieldSuffix 里；这里只按节点类型派生（06 F15）。
func canvasShellProductSuffix(nodeType string) (string, bool) {
	switch nodeType {
	case "image", "video", "audio":
		return "." + nodeType, true
	}
	return "", false
}

// canvasShellFieldFile 是节点目录里的一个字段文件。
//
// Product 非 nil 表示这是只读产物 result.*（Field 为零值，不进可写面）。
type canvasShellFieldFile struct {
	Name     string
	Field    capability.Field
	Key      string
	Ext      string
	Writable bool
	Product  *canvasShellProductFile
	// Schema 表示 params.schema.json 这类只读派生文件：它不是 capability.Field，
	// 与 result.* 同属「只读投影」，内容由节点字段投影生成。
	Schema bool
}

// canvasShellProductFile 是 result.image / .video / .audio 的投影：只读、不发字节。
type canvasShellProductFile struct {
	Name       string
	Ext        string
	Kind       string
	Status     string
	Width      float64
	Height     float64
	DurationMs float64
}

// canvasShellActiveFields 是节点级字段可见性投影：类型级声明仍是唯一的字段表，
// 这里只按当前节点的模型能力裁掉「这个模型不支持的字段」。模型缺失或解析失败时
// fail-open 返回静态全集——读面不应因为目录暂时不可用而清空编辑面。
func canvasShellActiveFields(entry canvasShellNode, projections ...*canvasNodeFieldProjection) capability.Fields {
	if !entry.Known {
		return entry.Descriptor.Fields
	}
	return canvasShellProjectionOf(projections).activeSpecFields(entry.Descriptor, entry.Node)
}

// canvasShellFieldIndex 列出节点目录下的字段文件：先可写面，再只读投影面。
//
// 判据是声明标记，不是字段名（06 §1.1）：Writable || Editable 是可写文件；
// Projected || Summary 且不可写是只读文件。没有任何声明的键不生成文件。
// 视频节点还会按当前模型能力过滤（canvasShellActiveFields）。
func canvasShellFieldIndex(entry canvasShellNode, projections ...*canvasNodeFieldProjection) []canvasShellFieldFile {
	if !entry.Known {
		return nil
	}
	fields := canvasShellActiveFields(entry, projections...)
	out := make([]canvasShellFieldFile, 0, len(fields))
	for _, key := range fields.Ordered() {
		field := fields[key]
		ext, ok := canvasShellFieldSuffix(field.Kind)
		if !ok {
			continue
		}
		name := field.AddressKey(key) + ext
		if field.Writable || field.Editable {
			out = append(out, canvasShellFieldFile{
				Name: name, Field: field, Key: key, Ext: ext, Writable: true,
			})
			continue
		}
		if field.Projected || field.Summary {
			out = append(out, canvasShellFieldFile{
				Name: name, Field: field, Key: key, Ext: ext,
			})
		}
	}
	for _, synthetic := range canvasShellSyntheticFieldFiles(entry.Descriptor) {
		ext, ok := canvasShellFieldSuffix(synthetic.Kind)
		if !ok {
			continue
		}
		out = append(out, canvasShellFieldFile{
			Name: synthetic.Name, Field: capability.Field{Kind: synthetic.Kind},
			Ext: ext, Schema: true,
		})
	}
	return out
}

// canvasShellSyntheticFieldFile 是不属于 Field 声明、但必须出现在节点目录里的只读文件。
// 它只承载派生投影（当前是 params.schema.json），写面永远拒绝。
type canvasShellSyntheticFieldFile struct {
	Name        string
	Kind        string
	Label       string
	Description string
}

// canvasShellSyntheticFieldFiles 是合成字段文件的唯一来源：目录索引与
// canvas_list_node_types 的 fieldFiles 共用它，避免两边各写一份文件名。
//
// 只有图片节点有参数袋；视频节点没有。
func canvasShellSyntheticFieldFiles(descriptor capability.Descriptor) []canvasShellSyntheticFieldFile {
	if descriptor.GenerationMode != "image" {
		return nil
	}
	return []canvasShellSyntheticFieldFile{{
		Name:        "params.schema.json",
		Kind:        capability.KindMap,
		Label:       "图片参数 schema",
		Description: "只读：当前模型声明且允许 Agent 使用的图片参数 schema",
	}}
}

// canvasShellProductFiles 投影媒体节点的只读产物。后缀按节点类型，尺寸/时长取当前
// 媒体版本，状态取 metadata.status；不返回 storageKey / content 等定位符。
func canvasShellProductFiles(entry canvasShellNode) []canvasShellProductFile {
	ext, ok := canvasShellProductSuffix(entry.Type)
	if !ok {
		return nil
	}
	meta, _ := entry.Node["metadata"].(map[string]any)
	status := strings.TrimSpace(stringValue(meta["status"]))
	if status == "" {
		status = "idle"
	}
	width := numberValue(meta["naturalWidth"], 0)
	height := numberValue(meta["naturalHeight"], 0)
	duration := numberValue(meta["durationMs"], 0)
	currentID := strings.TrimSpace(stringValue(meta["currentMediaVersionId"]))
	for _, version := range creationMaps(meta["mediaVersions"]) {
		if currentID == "" || stringValue(version["id"]) != currentID {
			continue
		}
		media, _ := version["media"].(map[string]any)
		width = numberValue(media["naturalWidth"], width)
		height = numberValue(media["naturalHeight"], height)
		duration = numberValue(media["durationMs"], duration)
		break
	}
	return []canvasShellProductFile{{
		Name: "result" + ext, Ext: ext, Kind: entry.Type,
		Status: status, Width: width, Height: height, DurationMs: duration,
	}}
}

// canvasShellFieldFilePath 是节点目录 + 文件名的唯一路径投影。
func canvasShellFieldFilePath(entry canvasShellNode, name string) string {
	return entry.Path + name
}

// errCanvasShellNotFieldFile 表示路径不是「节点目录 + 文件名」的形状；调用方据此给出
// 「这是节点目录 / 需要字段文件路径」的专门文案。
var errCanvasShellNotFieldFile = errors.New("not a field file path")

// lookupFieldFile 按 ./<节点目录>/<文件名>.<ext> 解析一个**可写**字段文件。
//
// 错误码：未知字段 unknown_field、后缀不符 invalid_value、只读字段/产物 read_only_field。
// 只读投影字段与 result.* 要读时走 lookupReadableFieldFile。
func (fs *canvasShellFS) lookupFieldFile(path string) (canvasShellNode, canvasShellFieldFile, error) {
	return fs.resolveFieldFile(path, true)
}

// lookupReadableFieldFile 与 lookupFieldFile 相同，但允许只读投影字段与 result.*。
func (fs *canvasShellFS) lookupReadableFieldFile(path string) (canvasShellNode, canvasShellFieldFile, error) {
	return fs.resolveFieldFile(path, false)
}

func (fs *canvasShellFS) resolveFieldFile(path string, forWrite bool) (canvasShellNode, canvasShellFieldFile, error) {
	normalized := canvasShellNormalizePath(path)
	index := strings.LastIndex(normalized, "/")
	if index <= 0 {
		return canvasShellNode{}, canvasShellFieldFile{}, errCanvasShellNotFieldFile
	}
	dir := normalized[:index]
	name := normalized[index+1:]
	if name == "" {
		return canvasShellNode{}, canvasShellFieldFile{}, errCanvasShellNotFieldFile
	}
	entry, ok := fs.lookupLoose(dir)
	if !ok {
		return canvasShellNode{}, canvasShellFieldFile{}, canvasShellNotFound(fs, path)
	}
	if !entry.Known {
		return canvasShellNode{}, canvasShellFieldFile{}, canvasShellError("not_found", fmt.Sprintf(
			"节点 %s 的类型 %q 未注册能力，无法按字段读取；它只出现在 canvas ls 里", entry.ID, entry.Type))
	}
	for _, file := range canvasShellFieldIndex(entry, fs.projection) {
		if file.Name == name {
			if forWrite && !file.Writable {
				return canvasShellNode{}, canvasShellFieldFile{}, canvasShellError("read_only_field", fmt.Sprintf(
					"%s 是只读字段（由服务端维护），不能写", name))
			}
			return entry, file, nil
		}
	}
	for _, product := range canvasShellProductFiles(entry) {
		if product.Name == name {
			if forWrite {
				return canvasShellNode{}, canvasShellFieldFile{}, canvasShellError("read_only_field", fmt.Sprintf(
					"%s 是只读产物，不能写", product.Name))
			}
			return entry, canvasShellFieldFile{
				Name: product.Name, Ext: product.Ext, Product: &product,
			}, nil
		}
	}
	return canvasShellNode{}, canvasShellFieldFile{}, canvasShellUnknownFieldError(entry, name, fs.projection)
}

// canvasShellUnknownFieldError 区分「字段名写错」与「后缀写错」：两者要改的位置不同，
// 文案只点出错在哪一步；字段清单用 ls -l 取，不在回执里列。
func canvasShellUnknownFieldError(entry canvasShellNode, name string, projections ...*canvasNodeFieldProjection) error {
	stem := name
	ext := ""
	if index := strings.LastIndex(name, "."); index > 0 {
		stem, ext = name[:index], name[index:]
	}
	if field, key, ok := canvasShellDeclaredFieldByAddress(entry, stem); ok {
		if _, active := canvasShellActiveFields(entry, projections...)[key]; !active {
			return canvasShellError("unsupported_field_for_model", fmt.Sprintf(
				"%s 当前模型不支持", field.AddressKey(key)))
		}
		if want, suffixOK := canvasShellFieldSuffix(field.Kind); suffixOK && !strings.EqualFold(ext, want) {
			return canvasShellError("invalid_value", fmt.Sprintf(
				"%s 不是合法字段文件：%s 的类型是 %s，后缀应是 %s；正确文件名是 %s",
				name, stem, field.Kind, want, canvasShellFieldFilePath(entry, field.AddressKey(key)+want)))
		}
	}
	return canvasShellError("unknown_field", fmt.Sprintf(
		"节点 %s 没有字段文件 %s", entry.Path, name))
}

// canvasShellDeclaredFieldByAddress 按地址名找声明（含不发文件的密钥字段），
// 用来把「后缀写错」与「字段名写错」分开。
func canvasShellDeclaredFieldByAddress(entry canvasShellNode, name string) (capability.Field, string, bool) {
	if !entry.Known || name == "" {
		return capability.Field{}, "", false
	}
	for _, key := range entry.Descriptor.Fields.Ordered() {
		field := entry.Descriptor.Fields[key]
		if field.AddressKey(key) == name {
			return field, key, true
		}
	}
	return capability.Field{}, "", false
}

// canvasShellFieldFileNames 是节点目录下的合法文件名清单（字段文件 + 只读产物）。
func canvasShellFieldFileNames(entry canvasShellNode, projections ...*canvasNodeFieldProjection) []string {
	files := canvasShellFieldIndex(entry, projections...)
	names := make([]string, 0, len(files)+1)
	for _, file := range files {
		names = append(names, file.Name)
	}
	for _, product := range canvasShellProductFiles(entry) {
		names = append(names, product.Name)
	}
	return names
}

// canvasShellDefaultFieldFile 取节点的缺省地址字段文件（Descriptor.AddressField）。
// 只有 string 字段有「值行」语义；没有缺省字段或类型不是 string 时返回 false。
func canvasShellDefaultFieldFile(entry canvasShellNode, projections ...*canvasNodeFieldProjection) (canvasShellFieldFile, bool) {
	if !entry.Known || entry.Descriptor.AddressField == "" {
		return canvasShellFieldFile{}, false
	}
	for _, file := range canvasShellFieldIndex(entry, projections...) {
		if file.Key == entry.Descriptor.AddressField && file.Field.Kind == capability.KindString {
			return file, true
		}
	}
	return canvasShellFieldFile{}, false
}

// canvasShellFieldFileText 把一个字段文件的当前值渲染成文件正文。
//
// string 原样；number 十进制；boolean true/false；strings 一行一项；map/collection JSON。
// 值本身是上传资源定位符时只给指路注释，不泄漏 resource ID（与节点文档视图同一条不变量）。
// model 字段是唯一例外：值即 selectionId，投影成节点读面的单一模型展示名——
// 从 selectionId 经服务端凭证解析 + 公共目录反查得出，不读任何本地展示名目录。
// v3 裁决：模型引用完全不重放，4AI 走 selectionId；解析失败、跨用户或目录查不到时
// 退回原始 selectionId 文本（fail-closed，不编造语义名）。
func canvasShellFieldFileText(entry canvasShellNode, file canvasShellFieldFile, userID string, projections ...*canvasNodeFieldProjection) (string, bool) {
	if file.Product != nil {
		return canvasShellProductDescription(*file.Product), true
	}
	projection := canvasShellProjectionOf(projections)
	if file.Schema {
		text, err := projection.paramSchemaJSON(entry.Node)
		if err != nil {
			return `{"parameters":[]}`, true
		}
		return text, true
	}
	if file.Field.Path == canvasNodeAspectRatioFieldPath {
		ratio, ok := projection.aspectRatioRead(entry.Node)
		if !ok {
			return "", true
		}
		return ratio, true
	}
	if file.Field.Path == canvasNodeImageParamsFieldPath {
		parameters, err := projection.paramRead(entry.Node)
		if err != nil {
			return "", false
		}
		encoded, err := marshalJSONNoHTMLEscape(parameters)
		if err != nil {
			return "", false
		}
		return string(encoded), true
	}
	return canvasShellStoredFieldText(entry, file, userID, projection)
}

func canvasShellStoredFieldText(entry canvasShellNode, file canvasShellFieldFile, userID string, projection *canvasNodeFieldProjection) (string, bool) {
	value, exists := file.Field.Value(entry.Node)
	if !exists || value == nil {
		return "", true
	}
	switch file.Field.Kind {
	case capability.KindString:
		text, _ := value.(string)
		if assets.ResourceID(text) != "" {
			return "# 正文在上传资源里，不在字段文件中：" + canvasShellResourceReferenceHint(entry.ID), true
		}
		if file.Field.Path == canvasShellModelFieldPath {
			if projection.userID == "" {
				projection.userID = userID
			}
			if name := projection.ModelDisplayName(text); name != "" {
				return name, true
			}
		}
		return text, true
	case capability.KindNumber:
		return strconv.FormatFloat(numberValue(value, 0), 'f', -1, 64), true
	case capability.KindBoolean:
		return strconv.FormatBool(boolValue(value, false)), true
	case capability.KindStrings:
		items := stringIDs(value)
		return strings.Join(items, "\n"), true
	case capability.KindMap, capability.KindCollection:
		encoded, err := marshalJSONNoHTMLEscape(value)
		if err != nil {
			return "", false
		}
		return string(encoded), true
	}
	return "", false
}

// canvasShellProjectionOf 取可选的节点字段投影；没有时给一个不依赖模型目录的
// nil-safe 实例：比例字符串与 params 原样可读，像素与 schema 返回空。
func canvasShellProjectionOf(projections []*canvasNodeFieldProjection) *canvasNodeFieldProjection {
	if len(projections) > 0 && projections[0] != nil {
		return projections[0]
	}
	return &canvasNodeFieldProjection{}
}

// canvasShellFieldKindLabel 是 ls -l 的类型列：strings 显示为 list（与 06 §4.1 示例一致）。
func canvasShellFieldKindLabel(kind string) string {
	if kind == capability.KindStrings {
		return "list"
	}
	return kind
}

// canvasShellProductDescription 是只读产物的描述（状态 / 尺寸 / 时长），不含定位符。
func canvasShellProductDescription(product canvasShellProductFile) string {
	parts := []string{product.Status}
	if product.Width > 0 && product.Height > 0 {
		parts = append(parts, fmt.Sprintf("%.0fx%.0f", product.Width, product.Height))
	}
	if product.DurationMs > 0 {
		parts = append(parts, fmt.Sprintf("%.1fs", product.DurationMs/1000))
	}
	return strings.Join(parts, " ")
}

// canvasShellFieldDisplayValue 是 ls -l 的当前值列：单行、截断。
func canvasShellFieldDisplayValue(text string) string {
	text = strings.TrimSpace(strings.ReplaceAll(text, "\r", ""))
	if text == "" {
		return "（空）"
	}
	text = strings.ReplaceAll(text, "\n", " / ")
	return truncateRunes(text, 60)
}
