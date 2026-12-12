package generation

import (
	"context"
	"net/http"
	"time"

	"yingce/backend/internal/generation/polling"
	"yingce/backend/internal/protocol"
)

// MediaResolver 把画布上的参考素材水合为签名 URL 或内嵌 data URL。
type MediaResolver interface {
	HydrateGenerationMedia(userID string, input *Input, preferURL bool) error
}

// TaskProgress 更新上游生成进度并追加任务执行日志。
type TaskProgress interface {
	SyncProviderTaskProgress(taskID string, responseBody []byte)
	Log(userID, taskID, level, message, payload string) error
}

// BillingHooks 提供计费核对、结算与退款端口，保证终态判定边界单向。
type BillingHooks interface {
	MarkBillingUncertain(taskID, reason string) error
	Settle(taskID string) error
	Refund(taskID, reason string) error
	RestoreRefunded(taskID, reason string) error
}

// ChannelLimiter 提供渠道级并发槽位与失败反馈端口。
type ChannelLimiter interface {
	AcquireChannelSlot(ctx context.Context, channelID string) (release func(), err error)
	RecordChannelResult(channelID string, success bool)
}

// MediaPersister 把生成结果中的临时媒体转存为持久资源并回填输出结构。
type MediaPersister interface {
	PersistGeneratedMediaResult(ctx context.Context, userID, taskID string, result map[string]interface{}) (map[string]interface{}, error)
}

// Transport 是 generation 执行出站 HTTP 与二进制下载的宿主边界（含 SSRF、熔断、限流与审计）。
type Transport interface {
	Do(ctx context.Context, req *http.Request) ([]byte, string, error)
	DoWithConsumer(ctx context.Context, req *http.Request, onChunk func(string, []byte)) ([]byte, string, error)
	DownloadExternal(ctx context.Context, config Config, rawURL string) ([]byte, string, error)
	DownloadBinary(ctx context.Context, config Config, path string) ([]byte, string, error)
}

// TaskLifecycleHook 提供协议执行期间的幂等键、恢复 ID、分离式回查入队与终态失败通知。
type TaskLifecycleHook interface {
	ResumedProviderRequestID(ctx context.Context) string
	SubmissionKey(ctx context.Context) string
	RecordDetachedProviderTask(ctx context.Context, providerTaskID string, nextPollAt time.Time) error
	RecordTerminalFailure(ctx context.Context, err TerminalError)
	RecoverProtocolMedia(ctx context.Context, config Config, mode string, references []protocol.MediaReference) (map[string]interface{}, bool, error)
	DefaultVideoPollPolicy() polling.Policy
}

// PromptPreparer 编译用户提示词并展开工具提及。
type PromptPreparer interface {
	PreparePrompt(userID string, input *Input) (promptTemplateOperation string, err error)
}

// TextStreamingConfigurer 绑定文本流发布回调。
type TextStreamingConfigurer interface {
	ConfigureTextStreaming(ctx context.Context, taskType string, userID string, input *Input) (cleanup func(), err error)
}

// WorkflowRunner 判定并执行云端工作流接口。
type WorkflowRunner interface {
	IsWorkflowInterface(interfaceType string) bool
	RunWorkflow(ctx context.Context, userID string, input Input) (map[string]interface{}, error)
}

// ConfigResolver 解析渠道、模型与鉴权配置。
type ConfigResolver interface {
	ResolveConfig(config Config) (Config, error)
}

// StyleProfileApplier 把项目画风合并进生成请求。
type StyleProfileApplier interface {
	ApplyStyleProfile(userID string, projectID string, input *Input) error
}

// CapabilityValidator 校验模型能力与参考素材约束。
type CapabilityValidator interface {
	ValidateCapabilityAndAssets(ctx context.Context, userID string, input *Input, skipHydration bool) error
}

// MediaPreparation 水合参考素材并完成协议准备步骤。
type MediaPreparation interface {
	HydrateAndPrepareMedia(ctx context.Context, userID string, input *Input, policy MediaHydrationPolicy) error
}

// ProtocolTextExecutor 执行声明式文本创建请求。
type ProtocolTextExecutor interface {
	ExecuteProtocolTextCreate(ctx context.Context, input Input, spec protocol.RequestSpec) ([]byte, *protocol.Result, error)
}

// LegacyDispatcher 判定并执行遗留手写协议。
type LegacyDispatcher interface {
	ShouldUseLegacyMode(ctx context.Context, input Input) bool
	RunLegacyMode(ctx context.Context, userID string, input Input, promptTemplateOperation string) (map[string]interface{}, error)
}

// TextResultPostProcessor 生成后处理文本结果。
type TextResultPostProcessor interface {
	PostProcessTextResult(userID string, input Input, promptTemplateOperation string, result map[string]interface{}) error
}

// ExecutionHost 是过渡期的聚合端口。生产组合根已按关注点注入 Prompt、
// Streaming、Workflow、Config、Style、Validate、Prepare、Protocol、Legacy 与
// PostProcess；这里仅为既有测试夹具保留兼容入口，新代码不得依赖。
type ExecutionHost interface {
	PreparePrompt(userID string, input *Input) (promptTemplateOperation string, err error)
	ResolveConfig(config Config) (Config, error)
	IsWorkflowInterface(interfaceType string) bool
	ConfigureTextStreaming(ctx context.Context, taskType string, userID string, input *Input) (cleanup func(), err error)
	RunWorkflow(ctx context.Context, userID string, input Input) (map[string]interface{}, error)
	ApplyStyleProfile(userID string, projectID string, input *Input) error
	ValidateCapabilityAndAssets(ctx context.Context, userID string, input *Input, skipHydration bool) error
	HydrateAndPrepareMedia(ctx context.Context, userID string, input *Input, policy MediaHydrationPolicy) error
	ExecuteProtocolTextCreate(ctx context.Context, input Input, spec protocol.RequestSpec) ([]byte, *protocol.Result, error)
	ShouldUseLegacyMode(ctx context.Context, input Input) bool
	RunLegacyMode(ctx context.Context, userID string, input Input, promptTemplateOperation string) (map[string]interface{}, error)
	PostProcessTextResult(userID string, input Input, promptTemplateOperation string, result map[string]interface{}) error
}

// Deps 汇集 generation 域需要的全部窄端口依赖；本包不持有 Service，也不回环到 internal/service 或 internal/app。
// 各端口由 provider/transport、provider/text、provider/legacymedia 或组合根侧的 task 效果适配器实现。
type Deps struct {
	Media       MediaResolver
	Progress    TaskProgress
	Billing     BillingHooks
	Channel     ChannelLimiter
	Persist     MediaPersister
	Transport   Transport
	Lifecycle   TaskLifecycleHook
	Prompt      PromptPreparer
	Streaming   TextStreamingConfigurer
	Workflow    WorkflowRunner
	Config      ConfigResolver
	Style       StyleProfileApplier
	Validate    CapabilityValidator
	Prepare     MediaPreparation
	Protocol    ProtocolTextExecutor
	Legacy      LegacyDispatcher
	PostProcess TextResultPostProcessor
	Host        ExecutionHost // 已弃用：仅用于旧测试夹具，生产接线不再填充
	Registry    *protocol.Registry
	RegistryFn  func() *protocol.Registry
}

// withCompatibilityHost 把旧夹具提供的聚合端口投影到新窄端口。显式注入的
// 窄端口优先，因此生产构造不会走到聚合接口。
func (d Deps) withCompatibilityHost() Deps {
	if d.Host == nil {
		return d
	}
	if d.Prompt == nil {
		d.Prompt = d.Host
	}
	if d.Streaming == nil {
		d.Streaming = d.Host
	}
	if d.Workflow == nil {
		d.Workflow = d.Host
	}
	if d.Config == nil {
		d.Config = d.Host
	}
	if d.Style == nil {
		d.Style = d.Host
	}
	if d.Validate == nil {
		d.Validate = d.Host
	}
	if d.Prepare == nil {
		d.Prepare = d.Host
	}
	if d.Protocol == nil {
		d.Protocol = d.Host
	}
	if d.Legacy == nil {
		d.Legacy = d.Host
	}
	if d.PostProcess == nil {
		d.PostProcess = d.Host
	}
	return d
}
