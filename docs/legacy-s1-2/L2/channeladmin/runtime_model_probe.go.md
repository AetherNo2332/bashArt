# `runtime_model_probe.go`

> 域：channeladmin · 角色：管理端「测试模型」在线探测（直连上游真实调用） · 迁移判断：改判修订（W1 延后不做 ModelProbe） · 代码量：约 205 行

## 1. 角色（承担什么）

管理员在编辑渠道模型时点「测试」：按模型能力构造一个最小真实请求（文本/图片/视频/音频的 prompt 与默认参数），通过 `ModelTestPort` 复用生成运行时（协议、并发槽、熔断、分析）真实调用一次上游，返回耗时；**不创建用户任务、不建计费订单**。W1 明确延后该能力（PR13 §1.1、`docs/README.md` 三节）。

## 2. 业务逻辑（可验证的事实）

- ✅ 入口（19-33）：`RequireAdmin` → 取系统渠道（`adminSystemChannel` 解密）→ `normalizeChannelModelContract` 校验模型/协议/能力 → `validateTestCapability`：对 `text|image|video` 必须能用 registry 规范化能力配置；`audio` 不做能力配置校验（直接通过，196-205）。
- ✅ 前置（35-44）：渠道 `BaseURL` 与 `APIKey` 必须非空（否则 400「请先在渠道中配置 Base URL 和 API Key」）；`ValidateOutboundURL(channel.BaseURL)`；解析 `HeadersJSON`。
- ✅ 最小请求（46-116）：
  - prompt：`text="Reply with OK."`、`image="A simple gray circle on a white background."`、`video="A static gray circle on a white background."`、`audio="Model test."`；
  - 固定 `Count="1"`、`VideoGenerateAudio="false"`、`VideoWatermark="false"`、`AudioVoice="alloy"`、`AudioFormat="mp3"`、`AudioSpeed="1"`；
  - 图片：取能力画像的默认 size（`Size.Parameter=="none"` 时不发 size）与默认 quality（仅 Supported 时发）；如有 `Parameters` → `ImageParameterDefaults` 写入 `Config.ImageParameters`；`Resolution.Supported` 时写 `ImageResolution=Resolution.Default`；再 `ApplyImageParameterValues`；
  - 视频：`videoTestDefaults(profile)`（无画像回退 `16:9` / `720`；否则 `DefaultRatio` → `Ratios[0]` → `16:9`，`DefaultResolution` → `Resolutions[0]` → `720`）；`videoTestSeconds(profile)`（`Duration.Default>0` 用它，否则 `6`）；带 `VideoCapability` 画像，避免声明式协议把裸数字发给上游（注释 65-66）。
- ✅ 超时与错误（118-130）：总超时 **10 分钟**（`context.WithTimeout`）；失败时 HTTP 502（`context.DeadlineExceeded` → 504），文案「模型测试失败：<provider.UserFacingErrorMessage(err)>」；成功返回 `{DurationMs}`；测试复用真实并发槽/熔断/统计，`ModelTestRequest` 携带 `UserID/ChannelID/Capability/Model/VideoSeconds/ProxyURL/Input/ImageCapability/VideoCapability`（`model_test_port.go:8-26`），不经 JSON 传能力画像。
- ✅ 现成测试断言（`runtime_defaults_test.go`）：空画像回退 `16:9/720`；`DefaultRatio`/`DefaultResolution` 优先；无默认取首枚举；Ark Seedance 取声明枚举并可 round-trip；图片 fixed `2048x2048` / `quality=high`；`videoTestSeconds(nil)=6`、Novita 枚举 5/10 取 5、Veo 取声明默认（9-126）。
- 🛠️ 圣经口径：PR13 `docs/greenfield/04-slice2-w1bc-spec.md` §1.1 与 `docs/distilled/02-task-generation-models.md` 四.3 明确「W1 仅落 `logical_model + system_channel`，`/api/ai/custom` 与 `ModelProbe` 延后且不收敛进 `task`」。绿地**不做**该管理端在线测模。

## 3. 连接（谁用它 / 它用什么）

- 上游：旧 handler 的 `finance_ports.go`（`TestAdminChannelModel`）、模型编辑页「测试」按钮。
- 下游：`ModelTestPort.RunAdminModelTest`（旧仓 bootstrap 注入，真实走 generation/provider/transport 并发槽与熔断）、`generation.NormalizeModelCapabilityConfigWith`、`text.WireForProtocol / NormalizeConfig`、`generation.ImageParameterDefaults / ApplyImageParameterValues / DefaultModelCapabilityConfigForModel`（默认值）、`outbound.ValidateOutboundURL`、`provider.UserFacingErrorMessage`。
- 02 边：`channeladmin → generation`（测试请求构造）、`channeladmin → provider`（错误文案与执行，经 port）；绿地不保留此边（W1）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 病灶：探测会真实消耗上游 token/费用却「不建任务、不建订单」，缺乏配额/计费/审计/频控与并发隔离；任何管理员可反复点，可能造成成本与上游风控问题；旧仓仅复用运行时并发槽与熔断（注释 118）。
- 病灶：测试请求的构造逻辑依赖多个 generation 内部函数并带 10 分钟超时；`audio` 能力跳过能力配置校验；`ModelTestPort` 是 `channeladmin` 定义、bootstrap 实现，属于端口倒置但测试回调 `ModelTestFunc` 是闭包适配（`runtime_adapters.go`），装配顺序靠延迟解析。
- 病灶：没有把「测试结果/耗时/错误」写审计或调用日志；`provider.UserFacingErrorMessage` 可能把上游错误带给管理员（可接受，但需脱敏）。
- 可复用内核（若未来恢复）：按能力取模型默认值（Ratio/Resolution/Duration/Size/Quality）而非硬编码；必须带能力画像；超时上限；失败分类 502/504；不建任务/订单的探测语义需补审计与限额。
- W1 处理：**延后**，不要用 `task` 的提交路径拼一个「测试任务」；不要恢复「管理端直连 generation runtime」旁路。

## 5. 绿地重写落点（What if rewriting）

- 落点：驳回（W1 不做）。若 Slice 4+ 重启：作为独立管理工具能力，走 `capability/generation` 的只读探测端口或 `provider` 的 `Probe`，经 `assembly` 注入；配额/审计/超时/并发/日志必须纳入 `policysettings` 与 `audit`；`channeladmin` 只提供模型契约与默认参数。
- 必须保留（若恢复）：按能力验证配置；模型默认参数优先；10 分钟超时；错误分类；不建任务/订单。
- 必须改变：限额、审计、脱敏、并发隔离；不得成为绕过计费/任务的旁路。
- 最小测试点（若恢复）：无 BaseURL/APIKey；能力与协议不匹配；默认值回退表；超时 504；上游 401/500 文案；不产生 task/order 记录；审计一条。

## 6. 证据

- `backend/internal/channeladmin/runtime_model_probe.go:19-44` — 入口、鉴权、契约与前置。
- `backend/internal/channeladmin/runtime_model_probe.go:46-116` — 最小请求与图片/视频默认参数。
- `backend/internal/channeladmin/runtime_model_probe.go:118-131` — 10m 超时、错误分类、返回耗时。
- `backend/internal/channeladmin/runtime_model_probe.go:133-178` — 视频/图片默认值规则。
- `backend/internal/channeladmin/runtime_model_probe.go:180-205` — 端口调用与能力校验。
- `backend/internal/channeladmin/runtime_defaults_test.go:9-126` — 默认值断言。
- `backend/internal/channeladmin/model_test_port.go:8-26` — 探测端口合同。
- `PR13 docs/greenfield/04-slice2-w1bc-spec.md` §1.1；`PR13 docs/distilled/02-task-generation-models.md` 四.3 — W1 不做 ModelProbe。
