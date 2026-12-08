package app

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"

	"yingce/backend/internal/production"
	"yingce/backend/internal/shortplay"
)

// 短剧设置 = 制作意图（production.Settings 里短剧真正会用的那几项）+ 分步骤模型 + 参考图方案。
//
// 类型与解析/归一/编码已下沉到 internal/shortplay/settings.go；本文件保留 app 的
// 模型目录校验、技能读取与持久化入口。下面的别名只服务本包既有调用点。

type (
	shortplayModelChoice = shortplay.ModelChoice
	shortplayModels      = shortplay.Models
	shortplaySettings    = shortplay.Settings
	shortplaySkillRef    = shortplay.SkillRef
)

func parseShortplaySettings(raw string) shortplaySettings {
	return shortplay.ParseSettings(raw)
}

func applyShortplayChannelSelection(config map[string]any, choice shortplayModelChoice) {
	shortplay.ApplyChannelSelection(config, choice)
}

func shortplayAssetImageRatio(assets production.AssetSettings, kind string) string {
	return shortplay.AssetImageRatio(assets, kind)
}

func shortplayDefaultImageModelText(models shortplayModels) string {
	return shortplay.DefaultImageModelText(models)
}

// UpdateShortplaySettings 保存「设置」里的改动：分步骤模型、参考图方案、风格与语言。
//
// 画幅不在可改范围内：权威在 projects 容器行，建档后改画幅会让已出的参考图与构图全部错配。
// 请求里带的 aspectRatio 被覆盖成容器行的值，而不是报错 —— 前端只是把整份设置回传，
// 为这个字段单独拦一次会让「改了个模型却保存失败」难以理解。
func (s *Service) UpdateShortplaySettings(userID, projectID string, raw json.RawMessage) (shortplay.SettingsUpdateResult, error) {
	owner, err := s.shortplayRowForUser(userID, projectID)
	if err != nil {
		return shortplay.SettingsUpdateResult{}, err
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return shortplay.SettingsUpdateResult{}, BadAuthRequest("设置不能为空")
	}
	var incoming shortplaySettings
	if err := json.Unmarshal(raw, &incoming); err != nil {
		return shortplay.SettingsUpdateResult{}, BadAuthRequest("设置格式无效：" + err.Error())
	}
	next := incoming.Normalized()
	project, err := s.repo.ProjectForUser(owner.UserID, owner.ProjectID)
	if err != nil {
		return shortplay.SettingsUpdateResult{}, err
	}
	next.AspectRatio = firstNonEmpty(strings.TrimSpace(project.AspectRatio), production.AspectRatios[0])
	if !production.ValidAspectRatio(next.AspectRatio) {
		next.AspectRatio = production.AspectRatios[0]
	}
	// 与 drama 保存设置同一道校验：提示词变量、模型可用性、参考图画幅与档位、技能可读。
	// 都在保存时判，避免开工后每张参考图各失败一次。
	if problem := production.ValidateAssetPrompts(next.Assets); problem != "" {
		return shortplay.SettingsUpdateResult{}, BadAuthRequest(problem)
	}
	if err := s.validateShortplayModels(userID, next.Models); err != nil {
		return shortplay.SettingsUpdateResult{}, err
	}
	if err := s.validateShortplayImageSettings(next.Models, next.Assets); err != nil {
		return shortplay.SettingsUpdateResult{}, err
	}
	if _, err := s.shortplayWritingSkill(userID, next.ExtractSkill); err != nil {
		return shortplay.SettingsUpdateResult{}, err
	}
	encoded, err := next.Encode()
	if err != nil {
		return shortplay.SettingsUpdateResult{}, err
	}
	if err := s.repo.UpdateShortplaySettings(owner.ID, encoded); err != nil {
		return shortplay.SettingsUpdateResult{}, err
	}
	// 投影「默认图片模型」到容器行：设置权威在 settingsJson，但 agent 的 project_meta
	// 每轮只按 projects.default_image_model 反查。投影失败只记日志：设置已落库，
	// 这一行读数滞后会在下次保存时自动修正。
	if err := s.repo.UpdateProjectDefaultImageModel(owner.UserID, owner.ProjectID, shortplayDefaultImageModelText(next.Models)); err != nil {
		slog.Warn("短剧默认图片模型投影失败，设置本身已保存",
			"projectId", owner.ProjectID, "shortplayId", owner.ID, "error", err)
	}
	return shortplay.SettingsUpdateResult{SettingsJSON: encoded}, nil
}

// validateShortplayModels 确认每个选了模型的步骤都在当前用户可用的短剧模型目录里，
// 挡住提交任意渠道标识（与 drama 的 validateDramaModelOverrides 同一道门）。
func (s *Service) validateShortplayModels(userID string, models shortplayModels) error {
	for _, item := range []struct {
		capability string
		choice     shortplayModelChoice
	}{
		{"text", models.Text},
		{"text", models.BibleText},
		{"image", models.Image},
		{"image", models.CharacterImage},
		{"image", models.PropImage},
		{"image", models.SceneImage},
		{"audio", models.Audio},
	} {
		if item.choice.Empty() {
			continue
		}
		if err := s.requireDramaModelOption(userID, item.capability, shortplayDramaChoice(item.choice)); err != nil {
			return err
		}
	}
	return nil
}

// validateShortplayImageSettings 确认角色、道具、场景各自的图片模型能按该类参考图的画幅与
// 分辨率出图。画幅与档位用与派发时同一个函数算，避免「保存时能过、出图时失败」。
func (s *Service) validateShortplayImageSettings(models shortplayModels, assets production.AssetSettings) error {
	for _, kind := range shortplay.AssetKinds {
		choice := models.ImageFor(kind)
		if choice.Empty() {
			continue
		}
		request := s.dramaImageRequestFor(shortplayDramaChoice(choice), shortplayAssetImageRatio(assets, kind), assets.ResolutionFor(kind))
		if request.Issue != "" {
			return BadAuthRequest(shortplay.AssetKindLabel(kind) + "参考图设置与图片模型不匹配：" + request.Issue)
		}
	}
	return nil
}

// shortplayWritingSkill 读取资产提取选定的写作技能；技能不可读时报错，不悄悄退回内置写法。
func (s *Service) shortplayWritingSkill(userID string, ref *shortplaySkillRef) (*production.WritingSkill, error) {
	if ref == nil {
		return nil, nil
	}
	return s.dramaWritingSkill(userID, &DramaSkillRef{SkillID: ref.SkillID, SkillName: ref.SkillName, Path: ref.Path}, "资产提取")
}

// shortplayDramaChoice 把短剧的模型选择转成 drama 的目录校验形状。
func shortplayDramaChoice(choice shortplayModelChoice) DramaModelChoice {
	return DramaModelChoice{
		LogicalModelID: choice.LogicalModelID,
		ChannelID:      choice.ChannelID,
		ModelKey:       choice.ModelKey,
		Label:          choice.Label,
	}
}
