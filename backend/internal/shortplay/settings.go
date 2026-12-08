package shortplay

import (
	"encoding/json"
	"strings"

	"yingce/backend/internal/production"
)

// 短剧设置 = 制作意图（production.Settings 里短剧真正会用的那几项）+ 分步骤模型 + 参考图方案。
//
// JSON 键沿用 drama 的同义名（models.text / models.characterImage / assets.mode /
// extractSkill …），前端因此可以直接复用 drama 的模型下拉、参考图方案面板与技能选择器。
// 设置解析、归一与编码都是域规则：保存时归一过的值就是执行时用的值。

// ModelChoice 是一个模型选择。平台目录模型只有 LogicalModelID；渠道模型要
// ChannelID + ModelKey 成对。短剧不复用 drama 的类型，drama 增删字段不该波及这里。
type ModelChoice struct {
	LogicalModelID string `json:"logicalModelId,omitempty"`
	ChannelID      string `json:"channelId,omitempty"`
	ModelKey       string `json:"modelKey,omitempty"`
	Label          string `json:"label,omitempty"`
}

// Empty 判「没选」。不完整的选择退化成「没选」，避免执行期拿 channelId 去解模型却缺 modelKey。
func (c ModelChoice) Empty() bool {
	return strings.TrimSpace(c.LogicalModelID) == "" &&
		(strings.TrimSpace(c.ChannelID) == "" || strings.TrimSpace(c.ModelKey) == "")
}

// Normalized 去空白并截断显示字段；不完整的选择整体退化为空。
func (c ModelChoice) Normalized() ModelChoice {
	if c.Empty() {
		return ModelChoice{}
	}
	return ModelChoice{
		LogicalModelID: truncateSettingRunes(strings.TrimSpace(c.LogicalModelID), 80),
		ChannelID:      truncateSettingRunes(strings.TrimSpace(c.ChannelID), 80),
		ModelKey:       truncateSettingRunes(strings.TrimSpace(c.ModelKey), 160),
		Label:          truncateSettingRunes(strings.TrimSpace(c.Label), 120),
	}
}

// Models 是各步骤 / 各类参考图的模型选择。空 = 跟随平台目录默认，
// 不是「不许用模型」—— 兜底由调用方的目录查询完成。
type Models struct {
	// Text 是默认文本模型，「制作模型」里选的那个。
	Text ModelChoice `json:"text"`
	// BibleText 是资产提取单独指定的文本模型；为空跟随 Text。
	BibleText ModelChoice `json:"bibleText"`
	// Image 是三类参考图共用的图片模型；按类别覆盖见下面三个。
	Image          ModelChoice `json:"image"`
	CharacterImage ModelChoice `json:"characterImage"`
	PropImage      ModelChoice `json:"propImage"`
	SceneImage     ModelChoice `json:"sceneImage"`
	// Audio 是音色样本使用的音频模型；为空跟随平台目录第一个可用项。
	Audio ModelChoice `json:"audio"`
}

// ImageFor 返回某类参考图实际使用的图片模型：按类别覆盖优先，否则跟随默认图片模型。
func (m Models) ImageFor(kind string) ModelChoice {
	switch kind {
	case AssetCharacter:
		if !m.CharacterImage.Empty() {
			return m.CharacterImage
		}
	case AssetProp:
		if !m.PropImage.Empty() {
			return m.PropImage
		}
	case AssetScene:
		if !m.SceneImage.Empty() {
			return m.SceneImage
		}
	}
	return m.Image
}

// Normalized 归一全部模型选择。
func (m Models) Normalized() Models {
	return Models{
		Text:           m.Text.Normalized(),
		BibleText:      m.BibleText.Normalized(),
		Image:          m.Image.Normalized(),
		CharacterImage: m.CharacterImage.Normalized(),
		PropImage:      m.PropImage.Normalized(),
		SceneImage:     m.SceneImage.Normalized(),
		Audio:          m.Audio.Normalized(),
	}
}

// ExtractText 返回资产提取实际使用的文本模型：单独指定的 BibleText 优先，否则跟随 Text。
func (m Models) ExtractText() ModelChoice {
	if !m.BibleText.Empty() {
		return m.BibleText
	}
	return m.Text
}

// SkillRef 指向用户技能库里的一个技能文件，作为资产提取的写作方法。
type SkillRef struct {
	SkillID   string `json:"skillId"`
	SkillName string `json:"skillName"`
	Path      string `json:"path"`
}

// NormalizeSkillRef 截断字段长度；没有技能 ID 时视为没选（不明知不完整还保留）。
func NormalizeSkillRef(value *SkillRef) *SkillRef {
	if value == nil {
		return nil
	}
	ref := SkillRef{
		SkillID:   truncateSettingRunes(strings.TrimSpace(value.SkillID), 64),
		SkillName: truncateSettingRunes(strings.TrimSpace(value.SkillName), 120),
		Path:      truncateSettingRunes(strings.TrimSpace(value.Path), 300),
	}
	if ref.SkillID == "" {
		return nil
	}
	return &ref
}

// Settings 是 shortplays.settingsJson 的解析形状。
//
// 嵌入 production.Settings 是为了兼容读取既有行（建档时前端可直接提交同一形状），
// 但写入只用 Encode：它只写短剧会读的那几项，分镜规则与单集时长不落库。
type Settings struct {
	production.Settings
	Models Models `json:"models"`
	// ExtractSkill 是资产提取的写作技能；为空按内置规则，输出结构始终由系统固定。
	ExtractSkill *SkillRef `json:"extractSkill,omitempty"`
}

// ParseSettings 解析 settingsJson；非法 JSON 退化为零值，与旧读路径一致。
func ParseSettings(raw string) Settings {
	var settings Settings
	_ = json.Unmarshal([]byte(raw), &settings)
	return settings
}

// Normalized 补默认值并清掉不完整的选择。
func (s Settings) Normalized() Settings {
	s.Settings = s.Settings.Normalized()
	s.Models = s.Models.Normalized()
	s.ExtractSkill = NormalizeSkillRef(s.ExtractSkill)
	return s
}

// Encode 把设置写成 settingsJson。只写短剧真正会读的字段：分镜规则、单集时长属于
// drama 的生产形态，写进来会让下一个读这份 JSON 的人以为短剧也按这些参数出片。
func (s Settings) Encode() (string, error) {
	payload := struct {
		AspectRatio  string                   `json:"aspectRatio"`
		StyleName    string                   `json:"styleName"`
		StylePrompt  string                   `json:"stylePrompt"`
		Language     string                   `json:"language"`
		Assets       production.AssetSettings `json:"assets"`
		Models       Models                   `json:"models"`
		ExtractSkill *SkillRef                `json:"extractSkill,omitempty"`
	}{s.AspectRatio, s.StyleName, s.StylePrompt, s.Language, s.Assets, s.Models, s.ExtractSkill}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// ApplyChannelSelection 把渠道模型写进任务 config：channelModelKey 与 model 同值，
// 前者是准入侧读的键，后者是执行侧读的键。
func ApplyChannelSelection(config map[string]any, choice ModelChoice) {
	if strings.TrimSpace(choice.ChannelID) == "" {
		return
	}
	config["channelId"], config["model"], config["channelModelKey"] = choice.ChannelID, choice.ModelKey, choice.ModelKey
}

// AssetKinds 是参考图的三类，顺序与页面、出图模板一致。
var AssetKinds = []string{AssetCharacter, AssetProp, AssetScene}

// DefaultImageModelText 把「默认图片模型」压成一句可读标识，供容器行投影。
// 只投 models.image 这一层，不投三类的单独覆盖：容器行只有一个格子。
func DefaultImageModelText(models Models) string {
	if models.Image.Empty() {
		return ""
	}
	return firstNonEmpty(
		strings.TrimSpace(models.Image.Label),
		strings.TrimSpace(models.Image.ModelKey),
		strings.TrimSpace(models.Image.LogicalModelID),
	)
}

func truncateSettingRunes(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit])
}
