# `application/input_rules.go`

> 域：task · 角色：输入/路由信号/幂等键辅助规则 · 迁移判断：保留并重写 · 代码量：约 152 行

## 1. 角色（承担什么）

application 侧的输入与路由信号工具：严格 decode、归一/替换、客户端渠道/系统渠道/工作流接口识别、可执行视频判定、幂等 key/fingerprint 包装、错误转换。

## 2. 业务逻辑（可验证的事实）

- ✅ `decodeObject`：空→空 map；`UseNumber`；`Decode` 后再解一次要求 `io.EOF`，否则“trailing data”或错误（`application/input_rules.go:18-36`）。
- ✅ `normalizeInput`：decode→`taskmod.NormalizeInput`；`InvalidInputError`→kernel 400；`replaceInput` clear+copy（`:37-59`）。
- ✅ 渠道信号：`customChannel` 需 baseUrl+apiKey 且非 workflow、无 channelId、baseUrl 不是系统渠道；`systemChannel` 需 config.channelId；`workflowInterface`=非系统且 `IsRunningHubInterface(interfaceType)`；`executableVideo` 需 mode=video、有 config；workflow 要 workflowId/webappId/model 之一+baseUrl+apiKey，否则 model+channelId 或 baseUrl+apiKey（`:70-104`）。
- ✅ `CanRunProviderTask`：video_* 或 canvas_video 且可执行；`replayRequest` 委托 provider/text；`ruleError` 把 LifecycleError → kernel.AppError，InvalidInputError→400（`:106-124`）。
- ✅ `SubmissionKey`=decode→`taskmod.SubmissionKey(idempotencyKey, clientOperationID, input)`；`SubmissionFingerprint`=normalize→`taskmod.Fingerprint(...)`（`:126-139`）；`NormalizeTaskInputRaw`、`ResolveExplicitTaskRouteKind`、`UsesCustomChannel`（`:141-160`）。

## 3. 连接（谁用它 / 它用什么）

上游：`application/creation.go:43`、`application/creation_preflight.go:30-80`、`application/creation_route_rules.go:22-37`；下游：`task.NormalizeInput/SubmissionKey/Fingerprint`、`provider/text`、`tools/workflow`、`generation`、`kernel`。跨域边：task intake → provider/text replay 规则、workflow 工具。

## 4. 反思（旧实现的反面教材或可复用内核）

做得好：decode 严格防 trailing；渠道判定用显式信号而非默认放行；`executableVideo` 对“声称 video 但无配置”显式拒绝（避免进入执行才失败）。问题：这里 import `provider/text` 与 `tools/workflow` 来判 replay/workflow，`ReplayRequest` 的实际规则在 provider 域——task 输入合法性依赖具体 provider 实现；`customChannel` 的 baseUrl/apiKey 判定把“自定义中转”业务细节放进 task（该能力 W1 延后）。

## 5. 绿地重写落点（What if rewriting）

纯函数部分（decode/normalize/信号判定/幂等包装/错误映射）落 `capability/task/intake/internal`；`replayRequest` 移出（text replay 独立），`workflow` 路由不在 W1（可返回不支持），`customChannel` 随自定义渠道延后。`api.Intent` 已用 capability/model 显式表达，不再让客户端通过 config 字段决定路由。

## 6. 证据

`backend/internal/task/application/input_rules.go:18-59,70-124,126-160`；W1 范围 `PR13 docs/greenfield/04-slice2-w1bc-spec.md:78-80`。
