package appearance

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"yingce/backend/internal/model"
)

func NormalizeCopy(value string) string {
	return strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(value, "\r\n", "\n"), "\r", "\n"))
}

func NormalizeSingleLine(value string) string {
	return strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(value, "\r\n", " "), "\r", " "))
}

func ValidBrandSlug(value string) bool {
	if len(value) == 0 || len(value) > 48 || value[0] == '-' || value[len(value)-1] == '-' {
		return false
	}
	for _, char := range value {
		if (char < 'a' || char > 'z') && (char < '0' || char > '9') && char != '-' {
			return false
		}
	}
	return true
}

func ValidateCopy(value string, label string, maxRunes int, required bool) error {
	if required && value == "" {
		return badRequest(label + "不能为空")
	}
	if utf8.RuneCountInString(value) > maxRunes {
		return badRequest(fmt.Sprintf("%s不能超过 %d 个字符", label, maxRunes))
	}
	for _, char := range value {
		if unicode.IsControl(char) && char != '\n' {
			return badRequest(label + "不能包含控制字符")
		}
	}
	return nil
}

// NormalizeSetting applies the write-path normalization that does not need
// storage access. Resource ownership and existence checks stay in app.
func NormalizeSetting(value AppearanceSetting) (AppearanceSetting, error) {
	value.SchemaVersion = SchemaVersion
	value.Canvas.AvatarBundleResourceID = strings.TrimSpace(value.Canvas.AvatarBundleResourceID)
	canvas, err := NormalizeCanvasAppearance(value.Canvas)
	if err != nil {
		return value, err
	}
	value.Canvas = canvas
	updates, err := NormalizeUpdateAnnouncement(value.Updates)
	if err != nil {
		return value, err
	}
	value.Updates = updates
	value.BrandName = strings.TrimSpace(value.BrandName)
	value.BrandSlug = strings.ToLower(strings.TrimSpace(value.BrandSlug))
	value.AuthHeroTitle = NormalizeCopy(value.AuthHeroTitle)
	value.AuthHeroDescription = NormalizeCopy(value.AuthHeroDescription)
	value.LogoResourceID = strings.TrimSpace(value.LogoResourceID)
	value.DarkLogoResourceID = strings.TrimSpace(value.DarkLogoResourceID)
	value.AuthVideoResourceID = strings.TrimSpace(value.AuthVideoResourceID)
	value.AuthVideoPosterResourceID = strings.TrimSpace(value.AuthVideoPosterResourceID)
	value.SkinID = strings.TrimSpace(value.SkinID)
	if len(value.SkinThemes) == 0 {
		value.SkinThemes = DefaultAppearanceSkinThemes()
	}
	value.SkinThemes = NormalizeAppearanceSkinThemes(value.SkinThemes)
	value.SEOTitle = NormalizeSingleLine(value.SEOTitle)
	value.SEODescription = NormalizeCopy(value.SEODescription)
	value.SEOKeywords = NormalizeSingleLine(value.SEOKeywords)
	value.FooterCopyright = NormalizeSingleLine(value.FooterCopyright)
	value.ICPFilingNumber = NormalizeSingleLine(value.ICPFilingNumber)
	value.RedeemPurchaseURL = strings.TrimSpace(value.RedeemPurchaseURL)
	if err := ValidateSetting(value); err != nil {
		return value, err
	}
	return value, nil
}

// NormalizeStoredSetting repairs defaults and legacy fields after decoding the
// stored JSON. Stored skin themes are decoded with a nil slice first so omitted
// fields migrate by each theme's own identity instead of reusing built-ins.
func NormalizeStoredSetting(value AppearanceSetting) AppearanceSetting {
	value.SchemaVersion = SchemaVersion
	value.BrandName = strings.TrimSpace(value.BrandName)
	if value.BrandName == "" {
		value.BrandName = DefaultBrandName
	}
	value.BrandSlug = strings.ToLower(strings.TrimSpace(value.BrandSlug))
	if value.BrandSlug == "" {
		value.BrandSlug = DefaultBrandSlug
	}
	value.AuthHeroTitle = NormalizeCopy(value.AuthHeroTitle)
	if value.AuthHeroTitle == "" {
		value.AuthHeroTitle = DefaultHeroTitle
	}
	value.AuthHeroDescription = NormalizeCopy(value.AuthHeroDescription)
	value.SkinID = strings.TrimSpace(value.SkinID)
	if value.SkinID == "" {
		value.SkinID = DefaultSkinID
	}
	if len(value.SkinThemes) == 0 {
		value.SkinThemes = DefaultAppearanceSkinThemes()
	}
	value.SkinThemes = NormalizeAppearanceSkinThemes(value.SkinThemes)
	value.SEOTitle = NormalizeSingleLine(value.SEOTitle)
	value.SEODescription = NormalizeCopy(value.SEODescription)
	value.SEOKeywords = NormalizeSingleLine(value.SEOKeywords)
	value.FooterCopyright = NormalizeSingleLine(value.FooterCopyright)
	value.ICPFilingNumber = NormalizeSingleLine(value.ICPFilingNumber)
	value.RedeemPurchaseURL = strings.TrimSpace(value.RedeemPurchaseURL)
	return value
}

func ValidateSetting(value AppearanceSetting) error {
	if value.BrandName == "" || utf8.RuneCountInString(value.BrandName) > 40 {
		return badRequest("品牌名称必须为 1 到 40 个字符")
	}
	for _, char := range value.BrandName {
		if unicode.IsControl(char) {
			return badRequest("品牌名称不能包含控制字符")
		}
	}
	if !ValidBrandSlug(value.BrandSlug) {
		return badRequest("英文品牌标识须为 1 到 48 位小写字母、数字或连字符，且不能以连字符开头或结尾")
	}
	if err := ValidateCopy(value.AuthHeroTitle, "登录页主标题", 80, true); err != nil {
		return err
	}
	if err := ValidateCopy(value.AuthHeroDescription, "登录页说明文案", 160, false); err != nil {
		return err
	}
	if err := ValidateAppearanceSkinThemes(value.SkinThemes, value.SkinID); err != nil {
		return err
	}
	for _, field := range []struct {
		value string
		label string
		max   int
	}{
		{value.SEOTitle, "SEO 标题", 70},
		{value.SEODescription, "SEO 描述", 200},
		{value.SEOKeywords, "SEO 关键词", 300},
		{value.FooterCopyright, "版权信息", 160},
		{value.ICPFilingNumber, "备案号", 64},
	} {
		if err := ValidateCopy(field.value, field.label, field.max, false); err != nil {
			return err
		}
	}
	if value.ICPFilingEnabled && value.ICPFilingNumber == "" {
		return badRequest("显示备案号前请先填写备案号")
	}
	if value.RedeemPurchaseURL != "" {
		parsed, err := url.Parse(value.RedeemPurchaseURL)
		if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
			return badRequest("兑换码购买链接必须是有效的 HTTPS 地址")
		}
	}
	if len(value.Canvas.AvatarBundleResourceID) > 80 {
		return badRequest("Agent 动画包资源 ID 无效")
	}
	for _, resourceID := range []string{value.LogoResourceID, value.DarkLogoResourceID, value.AuthVideoResourceID, value.AuthVideoPosterResourceID} {
		if len(resourceID) > 80 {
			return badRequest("外观资源 ID 无效")
		}
	}
	return nil
}

// PublicSetting projects the stored setting into the anonymous response.
func PublicSetting(setting *model.SystemSetting, value AppearanceSetting) *PublicAppearanceSetting {
	revision := "builtin"
	if setting != nil {
		revision = strconv.FormatInt(setting.UpdatedAt.UTC().UnixNano(), 36)
	}
	result := &PublicAppearanceSetting{
		Updates:             PublicUpdateAnnouncement(value.Updates, revision),
		Canvas:              value.Canvas,
		SchemaVersion:       SchemaVersion,
		BrandName:           value.BrandName,
		BrandSlug:           value.BrandSlug,
		AuthHeroTitle:       value.AuthHeroTitle,
		AuthHeroDescription: value.AuthHeroDescription,
		LogoURL:             DefaultLogoURL,
		DarkLogoURL:         DefaultLogoURL,
		LogoFrameEnabled:    value.LogoFrameEnabled,
		AuthVideoURL:        DefaultVideoURL,
		AuthVideoPosterURL:  DefaultPosterURL,
		AuthVideoAutoplay:   value.AuthVideoAutoplay,
		SkinID:              value.SkinID,
		ActiveSkin:          ActiveAppearanceSkin(value.SkinThemes, value.SkinID),
		SEOTitle:            EffectiveSEOTitle(value),
		SEODescription:      EffectiveSEODescription(value),
		SEOKeywords:         value.SEOKeywords,
		FooterCopyright:     EffectiveCopyright(value),
		ICPFilingEnabled:    value.ICPFilingEnabled && value.ICPFilingNumber != "",
		ICPFilingNumber:     value.ICPFilingNumber,
		RedeemPurchaseURL:   SafePurchaseURL(value.RedeemPurchaseURL),
		Configured:          setting != nil,
		Revision:            revision,
	}
	if setting != nil {
		result.UpdatedAt = setting.UpdatedAt
	}
	if value.LogoResourceID != "" || value.DarkLogoResourceID != "" {
		result.LogoConfigured = true
		if value.LogoResourceID != "" {
			result.LogoURL = AssetURL(AssetLogo, revision)
		} else {
			result.LogoURL = AssetURL(AssetDarkLogo, revision)
		}
		if value.DarkLogoResourceID != "" {
			result.DarkLogoConfigured = true
			result.DarkLogoURL = AssetURL(AssetDarkLogo, revision)
		} else {
			result.DarkLogoURL = result.LogoURL
		}
		if value.LogoResourceID == "" {
			result.LogoURL = result.DarkLogoURL
		}
	}
	if value.AuthVideoResourceID != "" {
		result.AuthVideoConfigured = true
		result.AuthVideoURL = AssetURL(AssetVideo, revision)
		if value.AuthVideoPosterResourceID == "" {
			// A custom video must not briefly reveal the built-in poster while its
			// first frame loads. An optional custom poster may be configured below.
			result.AuthVideoPosterURL = ""
		}
	}
	if value.AuthVideoPosterResourceID != "" {
		result.AuthVideoPosterConfigured = true
		result.AuthVideoPosterURL = AssetURL(AssetPoster, revision)
	}
	return result
}

func SafePurchaseURL(value string) string {
	candidate := strings.TrimSpace(value)
	if candidate == "" {
		return ""
	}
	parsed, err := url.Parse(candidate)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
		return ""
	}
	return parsed.String()
}

func EffectiveSEOTitle(value AppearanceSetting) string {
	if value.SEOTitle != "" {
		return value.SEOTitle
	}
	return value.BrandName
}

func EffectiveSEODescription(value AppearanceSetting) string {
	if value.SEODescription != "" {
		return value.SEODescription
	}
	return value.BrandName + "，面向 AI 影视与短剧创作的工作台。"
}

func EffectiveCopyright(value AppearanceSetting) string {
	if value.FooterCopyright != "" {
		return value.FooterCopyright
	}
	return fmt.Sprintf("© %d %s. All rights reserved.", time.Now().Year(), value.BrandName)
}
