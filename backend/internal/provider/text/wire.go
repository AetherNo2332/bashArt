package text

import (
	"fmt"
	"strings"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	protocolcontract "yingce/backend/internal/protocol"
)

// 文本模型思考等级：统一档位、模型能力声明、档位解析。
//
// 统一档位是产品语义（off/minimal/low/medium/high/max），各家上游的参数名、
// 取值和开关方式都不同，所以模型能力里分开声明「开关怎么表达」(switch) 和
// 「强度怎么表达」(intensity)。写入位置只允许白名单字段，管理员不能借思考
// 配置改写 model、messages 等请求字段。

const (
	LevelOff     = "off"
	LevelMinimal = "minimal"
	LevelLow     = "low"
	LevelMedium  = "medium"
	LevelHigh    = "high"
	LevelMax     = "max"

	// IntentAuto / IntentDeep 是请求侧的意图值，不是档位：auto 用模型默认值；
	// deep 用模型支持的最高档（不含 max）。
	IntentAuto = "auto"
	IntentDeep = "deep"

	ModeNone   = "none"
	ModeToggle = "toggle"
	ModeLevels = "levels"
	ModeAlways = "always"

	SwitchNone         = "none"
	SwitchOmit         = "omit"
	SwitchEffortNone   = "effort-none"
	SwitchEnableFlag   = "enable-flag"
	SwitchThinkingType = "thinking-type"
	SwitchBudgetZero   = "budget-zero"

	IntensityNone        = "none"
	IntensityEffort      = "effort"
	IntensityBudget      = "budget"
	IntensityGeminiLevel = "gemini-level"
	IntensityModelSuffix = "model-suffix"

	// WireGemini 只用于思考参数写入：Gemini generateContent 的请求和响应仍由插件映射。
	WireGemini = "gemini"
)

var levelOrder = []string{LevelOff, LevelMinimal, LevelLow, LevelMedium, LevelHigh, LevelMax}

// Config 与内部子结构归属 internal/generation。
type (
	Config          = generation.TextThinkingConfig
	SwitchConfig    = generation.ThinkingSwitchConfig
	IntensityConfig = generation.ThinkingIntensityConfig
)

// Plan 是一次请求解析后的思考决定。
type Plan struct {
	Config *Config
	// Level 为空表示不发送思考参数。
	Level string
}

// Enabled 表示计划要求开启思考。
func (p Plan) Enabled() bool {
	return p.Level != "" && p.Level != LevelOff
}

// ValidationError 是思考配置的领域校验错误；调用方负责映射成自己的 API 错误码。
type ValidationError struct{ Message string }

func (e *ValidationError) Error() string { return e.Message }

func invalid(format string, args ...any) error {
	return &ValidationError{Message: fmt.Sprintf(format, args...)}
}

// 各协议允许写入的强度字段；第一个是默认值。
var effortFields = map[string][]string{
	protocolcontract.TextWireChatCompletion: {"reasoning_effort", "reasoning.effort"},
	protocolcontract.TextWireResponses:      {"reasoning.effort"},
	protocolcontract.TextWireClaude:         {"output_config.effort"},
}

var budgetFields = map[string][]string{
	protocolcontract.TextWireChatCompletion: {"thinking_budget", "reasoning.max_tokens"},
	protocolcontract.TextWireClaude:         {"thinking.budget_tokens"},
	WireGemini:                              {"generationConfig.thinkingConfig.thinkingBudget"},
}

var switchWires = map[string][]string{
	SwitchEffortNone:   {protocolcontract.TextWireChatCompletion, protocolcontract.TextWireResponses},
	SwitchEnableFlag:   {protocolcontract.TextWireChatCompletion},
	SwitchThinkingType: {protocolcontract.TextWireChatCompletion, protocolcontract.TextWireClaude},
	SwitchBudgetZero:   {protocolcontract.TextWireChatCompletion, WireGemini},
}

// 未配置强度取值时按 maxOutputTokens 的比例给预算。
var budgetRatios = map[string]float64{
	LevelMinimal: 0.1, LevelLow: 0.2, LevelMedium: 0.4, LevelHigh: 0.6, LevelMax: 0.8,
}

const (
	BudgetFloor         = 1024
	BudgetFallbackLimit = 16384
)

// presets 是后台的快捷模板。取值以各家官方文档为准，型号差异由管理员在档位里增删。
var presets = map[string]Config{
	"openai-gpt5": {Mode: ModeLevels, Levels: []string{"off", "minimal", "low", "medium", "high", "max"},
		Switch: SwitchConfig{Kind: SwitchEffortNone}, Intensity: IntensityConfig{Kind: IntensityEffort, Values: map[string]string{"max": "xhigh"}}},
	"openai-o": {Mode: ModeAlways, Levels: []string{"low", "medium", "high"}, Default: "medium",
		Switch: SwitchConfig{Kind: SwitchNone}, Intensity: IntensityConfig{Kind: IntensityEffort}},
	"claude-adaptive": {Mode: ModeAlways, Levels: []string{"low", "medium", "high", "max"},
		Switch: SwitchConfig{Kind: SwitchNone}, Intensity: IntensityConfig{Kind: IntensityEffort, Field: "output_config.effort"}},
	"claude-budget": {Mode: ModeLevels, Levels: []string{"off", "low", "medium", "high"}, Default: "off",
		Switch: SwitchConfig{Kind: SwitchOmit}, Intensity: IntensityConfig{Kind: IntensityBudget, Field: "thinking.budget_tokens"}},
	"gemini-3-pro": {Mode: ModeAlways, Levels: []string{"low", "high"},
		Switch: SwitchConfig{Kind: SwitchNone}, Intensity: IntensityConfig{Kind: IntensityGeminiLevel}},
	"gemini-3-flash": {Mode: ModeAlways, Levels: []string{"minimal", "low", "medium", "high"},
		Switch: SwitchConfig{Kind: SwitchNone}, Intensity: IntensityConfig{Kind: IntensityGeminiLevel}},
	"gemini-2.5": {Mode: ModeLevels, Levels: []string{"off", "low", "medium", "high"},
		Switch: SwitchConfig{Kind: SwitchBudgetZero}, Intensity: IntensityConfig{Kind: IntensityBudget}},
	"deepseek": {Mode: ModeLevels, Levels: []string{"off", "low", "high", "max"},
		Switch: SwitchConfig{Kind: SwitchThinkingType}, Intensity: IntensityConfig{Kind: IntensityEffort, Field: "reasoning_effort"}},
	"qwen-hybrid": {Mode: ModeToggle, Levels: []string{"off", "medium"},
		Switch: SwitchConfig{Kind: SwitchEnableFlag}, Intensity: IntensityConfig{Kind: IntensityNone}},
	"qwen-budget": {Mode: ModeLevels, Levels: []string{"off", "low", "medium", "high"},
		Switch: SwitchConfig{Kind: SwitchEnableFlag}, Intensity: IntensityConfig{Kind: IntensityBudget, Field: "thinking_budget"}},
	"thinking-type-toggle": {Mode: ModeToggle, Levels: []string{"off", "medium"},
		Switch: SwitchConfig{Kind: SwitchThinkingType}, Intensity: IntensityConfig{Kind: IntensityNone}},
	"openrouter": {Mode: ModeLevels, Levels: []string{"off", "minimal", "low", "medium", "high", "max"},
		Switch: SwitchConfig{Kind: SwitchEffortNone}, Intensity: IntensityConfig{Kind: IntensityEffort, Field: "reasoning.effort"}},
	"model-suffix": {Mode: ModeToggle, Levels: []string{"off", "medium"}, Default: "off",
		Switch: SwitchConfig{Kind: SwitchOmit}, Intensity: IntensityConfig{Kind: IntensityModelSuffix, Values: map[string]string{"medium": "-thinking"}}},
}

// Presets 返回后台快捷模板的快照；调用方只能读取。
func Presets() map[string]Config {
	result := make(map[string]Config, len(presets))
	for name, preset := range presets {
		result[name] = preset
	}
	return result
}

func levelRank(level string) int {
	for index, item := range levelOrder {
		if item == level {
			return index
		}
	}
	return -1
}

func isLevel(level string) bool { return levelRank(level) >= 0 }

// IsLevel 判断值是否为统一档位（不含 auto/deep 意图）。
func IsLevel(level string) bool { return isLevel(level) }

// ValidateLevelRequest 校验请求侧的思考档位：空、auto、deep 或统一档位。
func ValidateLevelRequest(value string) error {
	switch strings.TrimSpace(value) {
	case "", IntentAuto, IntentDeep:
		return nil
	}
	if isLevel(strings.TrimSpace(value)) {
		return nil
	}
	return invalid("思考等级 %q 无效，仅支持 off、minimal、low、medium、high、max、auto、deep", value)
}

// NormalizeConfig 展开预设并校验。wire 为空表示保存时无法确定协议格式，只做通用校验。
func NormalizeConfig(value *Config, wire string, maxOutputTokens int) (*Config, error) {
	if value == nil {
		return nil, nil
	}
	config := *value
	config.Preset = strings.TrimSpace(config.Preset)
	applyPreset(&config, value.Mode == "")
	config.Mode = strings.TrimSpace(config.Mode)
	if config.Mode == ModeNone {
		return &Config{Preset: config.Preset, Mode: ModeNone, Switch: SwitchConfig{Kind: SwitchNone}, Intensity: IntensityConfig{Kind: IntensityNone}}, nil
	}
	if config.Mode != ModeToggle && config.Mode != ModeLevels && config.Mode != ModeAlways {
		return nil, invalid("思考模式仅支持 none、toggle、levels 或 always")
	}
	levels, err := normalizeLevels(config.Levels)
	if err != nil {
		return nil, err
	}
	config.Levels = levels
	hasOff := LevelsContain(levels, LevelOff)
	if err := validateModeLevels(config.Mode, levels, hasOff); err != nil {
		return nil, err
	}
	config.Default = strings.TrimSpace(config.Default)
	if config.Default != "" && !LevelsContain(levels, config.Default) {
		return nil, invalid("默认思考档位必须属于支持的档位")
	}
	if err := normalizeSwitch(&config, hasOff); err != nil {
		return nil, err
	}
	if err := normalizeIntensity(&config.Intensity, levels, maxOutputTokens); err != nil {
		return nil, err
	}
	if config.Switch.Kind == SwitchEffortNone && config.Intensity.Kind != IntensityEffort {
		return nil, invalid("「effort 发 none 关闭」需要强度方式为 effort")
	}
	if config.Switch.Kind == SwitchBudgetZero && config.Intensity.Kind != IntensityBudget {
		return nil, invalid("「预算发 0 关闭」需要强度方式为 budget")
	}
	if wire != "" {
		if err := validateWire(&config, wire); err != nil {
			return nil, err
		}
	}
	return &config, nil
}

func normalizeLevels(values []string) ([]string, error) {
	seen := map[string]bool{}
	for _, value := range values {
		level := strings.TrimSpace(value)
		if !isLevel(level) {
			return nil, invalid("思考档位 %q 无效", value)
		}
		seen[level] = true
	}
	levels := make([]string, 0, len(seen))
	for _, level := range levelOrder {
		if seen[level] {
			levels = append(levels, level)
		}
	}
	if len(levels) == 0 {
		return nil, invalid("请至少配置一个思考档位")
	}
	return levels, nil
}

func normalizeIntensity(value *IntensityConfig, levels []string, maxOutputTokens int) error {
	value.Kind = strings.TrimSpace(value.Kind)
	value.Field = strings.TrimSpace(value.Field)
	for level := range value.Values {
		if !LevelsContain(levels, level) || level == LevelOff {
			return invalid("思考取值映射里的档位 %q 不在支持的开启档位中", level)
		}
	}
	for level := range value.Budgets {
		if !LevelsContain(levels, level) || level == LevelOff {
			return invalid("思考预算里的档位 %q 不在支持的开启档位中", level)
		}
	}
	switch value.Kind {
	case IntensityNone:
		value.Field, value.Values, value.Budgets = "", nil, nil
	case IntensityEffort:
		value.Budgets = nil
		for level, wireValue := range value.Values {
			if strings.TrimSpace(wireValue) == "" {
				return invalid("档位 %s 的上游取值不能为空", level)
			}
		}
		if value.Field != "" && !fieldAllowed(effortFields, value.Field) {
			return invalid("思考强度字段不在允许的写入位置中")
		}
	case IntensityBudget:
		return normalizeBudget(value, maxOutputTokens)
	case IntensityGeminiLevel:
		value.Field, value.Budgets = "", nil
	case IntensityModelSuffix:
		value.Field, value.Budgets = "", nil
		for _, level := range levels {
			if level == LevelOff {
				continue
			}
			suffix := strings.TrimSpace(value.Values[level])
			if suffix == "" || strings.ContainsAny(suffix, " /?#") {
				return invalid("档位 %s 需要配置不含空格和斜杠的模型名后缀", level)
			}
		}
	default:
		return invalid("思考强度方式无效")
	}
	return nil
}

func validateModeLevels(mode string, levels []string, hasOff bool) error {
	switch mode {
	case ModeToggle:
		if len(levels) != 2 || !hasOff {
			return invalid("开关型思考只能配置「关闭」加一个开启档位")
		}
	case ModeAlways:
		if hasOff {
			return invalid("必须思考的模型不能包含「关闭」档位")
		}
	case ModeLevels:
		if len(levels) < 2 {
			return invalid("分档思考至少需要两个档位")
		}
	}
	return nil
}

func validateWire(config *Config, wire string) error {
	if wires, ok := switchWires[config.Switch.Kind]; ok && !containsString(wires, wire) {
		return invalid("当前接口格式（%s）不支持这种思考开关写法", wire)
	}
	switch config.Intensity.Kind {
	case IntensityEffort:
		if _, ok := EffortField(config.Intensity.Field, wire); !ok {
			return invalid("当前接口格式（%s）不支持 effort 思考强度或该字段", wire)
		}
	case IntensityBudget:
		if _, ok := BudgetField(config.Intensity.Field, wire); !ok {
			return invalid("当前接口格式（%s）不支持思考预算或该字段", wire)
		}
	case IntensityGeminiLevel:
		if wire != WireGemini {
			return invalid("thinkingLevel 只适用于 Gemini generateContent 接口")
		}
	case IntensityModelSuffix:
		if wire == WireGemini {
			return invalid("Gemini generateContent 的模型名在请求路径里，不能用模型名后缀切换思考")
		}
	}
	if wire == WireGemini && config.Intensity.Kind == IntensityNone && config.Mode != ModeAlways {
		return invalid("Gemini generateContent 需要配置 thinkingLevel 或 thinkingBudget")
	}
	return nil
}

func fieldAllowed(fields map[string][]string, field string) bool {
	for _, items := range fields {
		if containsString(items, field) {
			return true
		}
	}
	return false
}

// EffortField 返回该协议下实际写入的 effort 字段。
func EffortField(field, wire string) (string, bool) { return wireField(effortFields, field, wire) }

// BudgetField 返回该协议下实际写入的预算字段。
func BudgetField(field, wire string) (string, bool) { return wireField(budgetFields, field, wire) }

func wireField(fields map[string][]string, field, wire string) (string, bool) {
	allowed := fields[wire]
	if len(allowed) == 0 {
		return "", false
	}
	if field == "" {
		return allowed[0], true
	}
	return field, containsString(allowed, field)
}

// LevelsContain 判断档位列表是否包含目标档位。
func LevelsContain(levels []string, level string) bool { return containsString(levels, level) }

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func cloneStringMap(values map[string]string) map[string]string {
	if values == nil {
		return nil
	}
	result := make(map[string]string, len(values))
	for key, value := range values {
		result[key] = value
	}
	return result
}

// LegacyConfig 是模型未声明思考能力时的行为：开 = medium，默认关闭。
// Claude 网关可能默认开启思考，关闭时显式发送 disabled；其他协议省略参数。
// Gemini 和插件自定义接口没有通用写法，视为不支持。
func LegacyConfig(wire string) *Config {
	switch wire {
	case protocolcontract.TextWireChatCompletion, protocolcontract.TextWireResponses:
		return &Config{Mode: ModeToggle, Levels: []string{"off", "medium"}, Default: "off",
			Switch: SwitchConfig{Kind: SwitchOmit}, Intensity: IntensityConfig{Kind: IntensityEffort}}
	case protocolcontract.TextWireClaude:
		return &Config{Mode: ModeToggle, Levels: []string{"off", "medium"}, Default: "off",
			Switch: SwitchConfig{Kind: SwitchThinkingType}, Intensity: IntensityConfig{Kind: IntensityBudget, Budgets: map[string]int{"medium": BudgetFloor}}}
	default:
		return &Config{Mode: ModeNone}
	}
}

// EffectiveConfig 取本次请求实际生效的思考能力：模型声明优先，未声明按协议兜底。
func EffectiveConfig(input generation.Input, wire string) *Config {
	if capability := input.Config.CapabilityConfig; capability != nil && capability.Text != nil && capability.Text.Thinking != nil {
		return capability.Text.Thinking
	}
	return LegacyConfig(wire)
}

// ResolveLevel 把请求的档位或意图归一到模型实际支持的档位。
// 返回空字符串表示不发送任何思考参数，交给上游默认行为。
func ResolveLevel(config *Config, requested string) (string, error) {
	requested = strings.TrimSpace(requested)
	if err := ValidateLevelRequest(requested); err != nil {
		return "", err
	}
	if config == nil || config.Mode == ModeNone || len(config.Levels) == 0 {
		return "", nil
	}
	switch requested {
	case "", IntentAuto:
		return config.Default, nil
	case IntentDeep:
		deepest := ""
		for _, level := range config.Levels {
			if level != LevelOff && level != LevelMax {
				deepest = level
			}
		}
		if deepest == "" {
			deepest = config.Levels[len(config.Levels)-1]
		}
		return deepest, nil
	}
	if LevelsContain(config.Levels, requested) {
		return requested, nil
	}
	if requested == LevelOff {
		// 不能关闭的模型降到最低开启档，而不是发一个上游会拒绝的关闭参数。
		return config.Levels[0], nil
	}
	// 就近取档，等距取低档；开启请求不会被归到 off。
	target := levelRank(requested)
	best, bestDistance := "", 0
	for _, level := range config.Levels {
		if level == LevelOff {
			continue
		}
		distance := levelRank(level) - target
		if distance < 0 {
			distance = -distance
		}
		if best == "" || distance < bestDistance {
			best, bestDistance = level, distance
		}
	}
	if best == "" {
		return LevelOff, nil
	}
	return best, nil
}

// ResolvePlan 结合模型声明和请求档位得到本次请求的思考计划。
func ResolvePlan(input generation.Input, wire string) (Plan, error) {
	config := EffectiveConfig(input, wire)
	level, err := ResolveLevel(config, input.TextOptions.ThinkingLevel)
	if err != nil {
		return Plan{}, err
	}
	return Plan{Config: config, Level: level}, nil
}

func applyPreset(config *Config, defaultMode bool) {
	if preset, ok := presets[config.Preset]; ok {
		if config.Mode == "" {
			config.Mode = preset.Mode
		}
		if config.Levels == nil {
			config.Levels = append([]string(nil), preset.Levels...)
		}
		if config.Default == "" && defaultMode {
			config.Default = preset.Default
		}
		if config.Switch.Kind == "" {
			config.Switch = preset.Switch
		}
		if config.Intensity.Kind == "" {
			config.Intensity = preset.Intensity
			config.Intensity.Values = cloneStringMap(preset.Intensity.Values)
		}
	}
}

func normalizeSwitch(config *Config, hasOff bool) error {
	config.Switch.Kind = strings.TrimSpace(config.Switch.Kind)
	switch config.Switch.Kind {
	case SwitchNone:
		if hasOff {
			return invalid("思考开关为「不能关闭」时不能包含「关闭」档位")
		}
	case SwitchOmit, SwitchEffortNone, SwitchEnableFlag, SwitchBudgetZero:
	case SwitchThinkingType:
		config.Switch.OnValue = strings.TrimSpace(config.Switch.OnValue)
		switch config.Switch.OnValue {
		case "", "enabled", "auto", "adaptive":
		default:
			return invalid("thinking.type 开启值仅支持 enabled、auto 或 adaptive")
		}
	default:
		return invalid("思考开关方式无效")
	}
	return nil
}

func normalizeBudget(value *IntensityConfig, maxOutputTokens int) error {
	value.Values = nil
	for level, budget := range value.Budgets {
		if budget < BudgetFloor {
			return invalid("档位 %s 的思考预算不能小于 %d", level, BudgetFloor)
		}
		if maxOutputTokens > 0 && budget >= maxOutputTokens {
			return invalid("档位 %s 的思考预算必须小于最大输出 Token", level)
		}
	}
	if value.Field != "" && !fieldAllowed(budgetFields, value.Field) {
		return invalid("思考预算字段不在允许的写入位置中")
	}
	return nil
}

// WireForProtocol 在后台保存模型配置时确定协议格式；确定不了返回空，只做通用校验。
// 入参是渠道接口类型（如 openai-response），返回值是文本线格式（如 responses）。
func WireForProtocol(protocol string, registry *protocolcontract.Registry) string {
	switch protocol {
	case string(model.ChannelInterfaceChatCompletion):
		return protocolcontract.TextWireChatCompletion
	case string(model.ChannelInterfaceOpenAIResponse):
		return protocolcontract.TextWireResponses
	case string(model.ChannelInterfaceClaudeAPI):
		return protocolcontract.TextWireClaude
	}
	if registry == nil {
		return ""
	}
	adapter, ok := registry.Resolve(protocol)
	if !ok {
		return ""
	}
	metadata := adapter.Metadata()
	if metadata.TextWire != "" {
		return metadata.TextWire
	}
	if metadata.AgentWire != "" {
		return metadata.AgentWire
	}
	if IsGeminiGenerateContentPath(protocolcontract.OperationPath(metadata.Create)) {
		return WireGemini
	}
	return ""
}

// IsGeminiGenerateContentPath 识别 Gemini generateContent 系列路径。
func IsGeminiGenerateContentPath(path string) bool {
	path = strings.ToLower(strings.TrimSpace(path))
	if index := strings.IndexAny(path, "?#"); index >= 0 {
		path = path[:index]
	}
	return strings.HasSuffix(path, ":generatecontent") || strings.HasSuffix(path, ":streamgeneratecontent")
}
