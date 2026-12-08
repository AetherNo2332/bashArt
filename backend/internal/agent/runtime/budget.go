// Package runtime 是 Agent 运行的纯规则层：上下文预算换算、首步合同与状态常量。
//
// 它不依赖 repository、app 或任何业务域包；调用方负责解析模型能力、路由与策略，
// 再把纯数字交给这里换算。这样预算算式只有一个来源，界面读数、压缩判据与请求
// 装配不会各算一套。
package runtime

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	DefaultContextWindowTokens = 128_000
	DefaultMaxOutputTokens     = 16_384
	MinContextWindowTokens     = 4_096
	MaxContextWindowTokens     = 10_000_000
	MinOverheadTokens          = 4_096
	MaxOverheadTokens          = 32_768
	MinInputTokens             = 1_024
	// CompactionPercent 是压缩触发线（输入预算的百分比）。
	CompactionPercent = 85
	// BudgetVersion 是预算结构版本，进入摘要与前端读数。
	BudgetVersion = "canvas-context-budget/v1"
)

// ContextBudget 是一次模型调用可用的输入预算（token 口径）。
//
// 口径来源与上游一致（窗口算式）：工具 schema、协议包装与兜底轮都不体现在 canonical
// 正文里，必须按窗口比例留一份 overhead，否则大窗口模型也用不满容量。
//
// 与上游的差别是 P2 保留的三项语义：
//   - 输出预留自动取本步输出预算，不再读取历史手填的预留值；
//   - 逻辑模型取所有可用 text 路由中最小的可用输入容量（路由交集），而不是任选一条；
//   - 窗口未知（未声明 / 越界）时 Configured=false：界面不能声称"配置了模型上限"，
//     压缩判据也要退回字节/条数兜底。
type ContextBudget struct {
	Version             string `json:"version"`
	Digest              string `json:"digest"`
	ContextWindowTokens int    `json:"contextWindowTokens"`
	// MaxOutputTokens is the actual request ceiling; the reserve is input-budget metadata.
	MaxOutputTokens         int    `json:"maxOutputTokens"`
	ReservedOutputTokens    int    `json:"reservedOutputTokens"`
	OverheadTokens          int    `json:"overheadTokens"`
	InputBudgetTokens       int    `json:"inputBudgetTokens"`
	CompactAtTokens         int    `json:"compactAtTokens"`
	CompactionReserveTokens int    `json:"compactionReserveTokens"`
	KeepRecentTokens        int    `json:"keepRecentTokens"`
	SummaryOutputTokens     int    `json:"summaryOutputTokens"`
	Source                  string `json:"source"`
	// Configured 为 false 表示没有解析到任何模型声明的窗口，这份预算是兜底默认值。
	Configured bool `json:"configured"`
}

// Seal 补齐派生字段与摘要。派生值只由预算自身决定，重复调用结果一致。
func (b ContextBudget) Seal() ContextBudget {
	b.Version, b.Digest = BudgetVersion, ""
	b.CompactionReserveTokens = b.ContextWindowTokens - b.CompactAtTokens
	b.KeepRecentTokens = min(20_000, max(1, b.InputBudgetTokens/4))
	b.SummaryOutputTokens = min(8_192, max(1, b.InputBudgetTokens/8))
	if b.MaxOutputTokens > 0 {
		b.SummaryOutputTokens = min(b.SummaryOutputTokens, b.MaxOutputTokens)
	}
	raw, _ := json.Marshal(b)
	b.Digest = digest(string(raw))
	return b
}

// DefaultBudget 是没有解析到真实窗口时的兜底预算，Configured=false。
func DefaultBudget() ContextBudget {
	budget := BudgetFor(DefaultContextWindowTokens, DefaultMaxOutputTokens, "default")
	budget.Configured = false
	return budget.Seal()
}

// OverheadTokens 是工具 schema / 协议包装与兜底轮的比例预留（窗口的 4%，夹在 4K–32K）。
func OverheadTokens(contextWindow int) int {
	if contextWindow <= 0 {
		return 0
	}
	return min(max(contextWindow/25, MinOverheadTokens), MaxOverheadTokens)
}

// EffectiveOutputReserve 使用声明的输出上限；没有声明时按窗口比例给一个有界请求预算。
func EffectiveOutputReserve(contextWindow, maxOutput int) int {
	if maxOutput > 0 {
		return maxOutput
	}
	if contextWindow > 0 {
		return min(32_768, max(1, contextWindow/8))
	}
	return DefaultMaxOutputTokens
}

// BudgetFor 由窗口与输出预留算出输入预算与压缩触发线。
//
// 入参越界（未声明 0、或超出 4K–10M）时退回兜底默认值并把 Configured 置为 false：
// 上游的单返回值签名要保住（压缩兜底也依赖一个可用的预算），
// 但"这是默认值而不是真实能力"必须能被界面与判据区分出来。
func BudgetFor(contextWindow, maxOutput int, source string) ContextBudget {
	configured := true
	if contextWindow < MinContextWindowTokens || contextWindow > MaxContextWindowTokens {
		contextWindow, configured = DefaultContextWindowTokens, false
	}
	if maxOutput < 0 {
		maxOutput = 0
	}
	// 输出预留不得吃掉整个窗口：留出至少一半给输入。
	if maxOutput >= contextWindow {
		maxOutput = contextWindow / 2
	}
	maxOutput = min(maxOutput, contextWindow-MinInputTokens)
	overhead := min(OverheadTokens(contextWindow), contextWindow-maxOutput-MinInputTokens)
	inputBudget := contextWindow - maxOutput - overhead
	return ContextBudget{
		ContextWindowTokens:  contextWindow,
		MaxOutputTokens:      maxOutput,
		ReservedOutputTokens: maxOutput,
		OverheadTokens:       overhead,
		InputBudgetTokens:    inputBudget,
		CompactAtTokens:      max(MinInputTokens, inputBudget*CompactionPercent/100),
		Source:               source,
		Configured:           configured,
	}.Seal()
}

// RouteCapacity 是一条可用 text 路由的窗口与输出声明。调用方已完成能力解析，
// 这里只处理数字，避免把渠道/模型协议带进运行时规则。
type RouteCapacity struct {
	ContextWindowTokens int
	MaxOutputTokens     int
}

// RouteIntersectionBudget 取所有可用 text 路由中最小的可用输入容量。
//
// 逐条路由先算 window - 输出预留 - overhead，再按输入预算取最小值。
// 不能分别取"最小窗口"与"最小输出预留"：当两者落在不同路由上时，小窗口那条会被高估
// （512k/64k 与 1M/16k 会得到 512000-16000-20480 = 475520，而 512k 路由实际只有
// 512000-64000-20480 = 427520）。按被高估的预算装配出的请求，最终落到小窗口路由上
// 会被上游直接拒绝——这正是"路由交集"要防的事。
func RouteIntersectionBudget(routes []RouteCapacity, stepOutput ...int) (ContextBudget, bool) {
	var budget ContextBudget
	found := false
	minWindow := 0
	minOutput := 0
	for _, route := range routes {
		output := EffectiveOutputReserve(route.ContextWindowTokens, route.MaxOutputTokens)
		if len(stepOutput) > 0 && stepOutput[0] > 0 {
			output = min(output, stepOutput[0])
		}
		if minOutput == 0 || output < minOutput {
			minOutput = output
		}
		if route.ContextWindowTokens <= 0 {
			continue
		}
		if minWindow == 0 || route.ContextWindowTokens < minWindow {
			minWindow = route.ContextWindowTokens
		}
		candidate := BudgetFor(route.ContextWindowTokens, output, "logical-route-intersection")
		if !found || candidate.InputBudgetTokens < budget.InputBudgetTokens {
			budget = candidate
			found = true
		}
	}
	if !found || minWindow < MinContextWindowTokens {
		return ContextBudget{}, false
	}
	// The smallest input budget and smallest output ceiling may belong to different routes.
	budget.MaxOutputTokens = minOutput
	return budget.Seal(), true
}

// EstimatedTokens 对非 ASCII 文本刻意保守：它只是规划估算，不是 provider 分词器；
// 低估会让请求在到达上游之后才失败。
func EstimatedTokens(value []byte) int {
	if len(value) == 0 {
		return 1
	}
	ascii, nonASCII := 0, 0
	for len(value) > 0 {
		r, size := utf8.DecodeRune(value)
		if r == utf8.RuneError && size == 1 {
			nonASCII++
			value = value[1:]
			continue
		}
		if r < 0x80 {
			ascii++
		} else {
			nonASCII++
		}
		value = value[size:]
	}
	return max(1, int(math.Ceil(float64(ascii)/4+float64(nonASCII)*1.5)))
}

// EstimatedRequestTokens 序列化请求后按 EstimatedTokens 估算。
func EstimatedRequestTokens(request any) (int, error) {
	raw, err := json.Marshal(request)
	if err != nil {
		return 0, err
	}
	return EstimatedTokens(raw), nil
}

// BudgetMessage 是输入超预算时返回给调用方的稳定文案。
func BudgetMessage(budget ContextBudget) string {
	return "用户指令与当前执行事实超过模型输入预算（" + FormatTokenCount(budget.InputBudgetTokens) + " Token，能力来源：" + strings.TrimSpace(budget.Source) + "），请缩小本轮范围"
}

// FormatTokenCount 是界面与错误文案共用的 token 简写。
func FormatTokenCount(value int) string {
	if value < 1_000 {
		return strconv.Itoa(value)
	}
	return strconv.Itoa(value/1_000) + "K"
}

func digest(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}
