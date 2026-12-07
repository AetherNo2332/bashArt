// 文本模型思考等级：统一档位、模型能力声明、档位解析与按协议写入上游请求。
//
// 统一档位是产品语义（off/minimal/low/medium/high/max），各家上游的参数名、取值和
// 开关方式都不同，所以模型能力里分开声明「开关怎么表达」(switch) 和「强度怎么表达」
// (intensity)。写入位置只允许白名单字段，管理员不能借思考配置改写 model、messages
// 等请求字段。规则本体在 internal/provider/text，这里保留 app 侧兼容名与错误码映射。

package app

import (
	"yingce/backend/internal/provider/text"
)

const (
	ThinkingLevelOff     = text.LevelOff
	ThinkingLevelMinimal = text.LevelMinimal
	ThinkingLevelLow     = text.LevelLow
	ThinkingLevelMedium  = text.LevelMedium
	ThinkingLevelHigh    = text.LevelHigh
	ThinkingLevelMax     = text.LevelMax

	// 请求侧的意图值，不是档位：auto = 用模型默认值；deep = 模型支持的最高档（不含 max）。
	ThinkingIntentAuto = text.IntentAuto
	ThinkingIntentDeep = text.IntentDeep

	ThinkingModeNone   = text.ModeNone
	ThinkingModeToggle = text.ModeToggle
	ThinkingModeLevels = text.ModeLevels
	ThinkingModeAlways = text.ModeAlways

	ThinkingSwitchNone         = text.SwitchNone
	ThinkingSwitchOmit         = text.SwitchOmit
	ThinkingSwitchEffortNone   = text.SwitchEffortNone
	ThinkingSwitchEnableFlag   = text.SwitchEnableFlag
	ThinkingSwitchThinkingType = text.SwitchThinkingType
	ThinkingSwitchBudgetZero   = text.SwitchBudgetZero

	ThinkingIntensityNone        = text.IntensityNone
	ThinkingIntensityEffort      = text.IntensityEffort
	ThinkingIntensityBudget      = text.IntensityBudget
	ThinkingIntensityGeminiLevel = text.IntensityGeminiLevel
	ThinkingIntensityModelSuffix = text.IntensityModelSuffix

	// thinkingWireGemini 只用于思考参数写入：Gemini generateContent 的请求和响应仍由插件映射。
	thinkingWireGemini = text.WireGemini
)

// TextThinkingConfig 与内部子结构归属 internal/generation。
type (
	TextThinkingConfig      = text.Config
	ThinkingSwitchConfig    = text.SwitchConfig
	ThinkingIntensityConfig = text.IntensityConfig
)

// textThinkingPlan 是 app 侧沿用的思考计划名。
type textThinkingPlan = text.Plan

// textThinkingPresets 是后台快捷模板的只读快照，规则本体在 text 子包。
var textThinkingPresets = text.Presets()

// isThinkingLevel 判断值是否为统一档位（不含 auto/deep 意图）。
func isThinkingLevel(level string) bool { return text.IsLevel(level) }

// ValidateThinkingLevelRequest 校验请求侧的思考档位：空、auto、deep 或统一档位。
func ValidateThinkingLevelRequest(value string) error {
	if err := text.ValidateLevelRequest(value); err != nil {
		return thinkingBadRequest(err)
	}
	return nil
}

// normalizeTextThinkingConfig 展开预设并校验。wire 为空表示保存时无法确定协议格式，只做通用校验。
func normalizeTextThinkingConfig(value *TextThinkingConfig, wire string, maxOutputTokens int) (*TextThinkingConfig, error) {
	config, err := text.NormalizeConfig(value, wire, maxOutputTokens)
	if err != nil {
		return nil, thinkingBadRequest(err)
	}
	return config, nil
}

// resolveThinkingLevel 把请求的档位或意图归一到模型实际支持的档位。
// 返回空字符串表示不发送任何思考参数，交给上游默认行为。
func resolveThinkingLevel(config *TextThinkingConfig, requested string) (string, error) {
	level, err := text.ResolveLevel(config, requested)
	if err != nil {
		return "", thinkingBadRequest(err)
	}
	return level, nil
}

// legacyTextThinkingConfig 是模型未声明思考能力时的行为：开 = medium，默认关闭。
func legacyTextThinkingConfig(wire string) *TextThinkingConfig {
	return text.LegacyConfig(wire)
}

// effectiveTextThinkingConfig 取本次请求实际生效的思考能力：模型声明优先，未声明按协议兜底。
func effectiveTextThinkingConfig(input canvasGenerationInput, wire string) *TextThinkingConfig {
	return text.EffectiveConfig(input, wire)
}

// thinkingBadRequest 把领域校验错误映射成 app 的请求错误。
func thinkingBadRequest(err error) error {
	validation, ok := err.(*text.ValidationError)
	if !ok {
		return err
	}
	return BadAuthRequest(validation.Message)
}
