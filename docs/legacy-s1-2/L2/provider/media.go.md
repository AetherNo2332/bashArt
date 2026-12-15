# `media.go`

> 域：provider · 角色：媒体输入/协议形态判定纯函数 · 迁移判断：收敛合并 · 代码量：约 110 行

## 1. 角色（承担什么）

一组无 IO 的媒体相关判定：公共媒体 URL 判定、图片分辨率档位映射、视频协议形态识别（Seedance/Grok/方舟 Agent Plan）、OpenAI 文本多模态参考图/视频 URL 校验、MIME 归一、对象存储资源判定。属于“协议特化策略 + 输入校验”层，但被放在 provider 根包共享。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：`IsPublicMediaURL` 仅判断 `http://`/`https://` 前缀（大小写不敏感）；data URL 与本地路径不算（`media.go:12-16`）。注意它**不校验**主机是否私网——SSRF 校验不在此处，需依赖统一下载/出站安全边界。
- ✅ 沿用：`NormalizeImageQuality`：`1k→low`、`2k→medium`、`4k→high`（忽略大小写/空白）；其他值**原样返回**（`:18-30`）。
- ✅ 沿用：视频协议识别——`IsSeedanceVideoConfig` 当模型名含 `seedance` 或 `doubao-seedance`，或 `IsArkPlanVideoConfig`（`:32-36`）；`IsGrokVideoConfig` 含 `grok`（`:38-41`）；`IsArkPlanVideoConfig` 要求 BaseURL 含 `/api/plan/v3`，且 InterfaceType **不是** `volcengine-ark-agent-plan-image`/`volcengine-ark-agent-plan-image` 的图片协议（`:43-53`）。
- ✅ 沿用：`OpenAIImageInputURL`：优先取 `DataURL`：`data:image/` 直接用；其他 `data:` 报“参考图片 MIME 类型无效，请重新读取或上传图片”。否则看 `URL`：`data:image/` 或 http(s) 可用；其他 `data:` 报 MIME 无效；否则报“OpenAI 文本多模态参考图片需要公网 URL 或 base64 data URL”（`:55-72`）。`OpenAIVideoInputURL` 同构，后缀改为 `data:video/`、文案为参考视频（`:74-91`）。
- ✅ 沿用：`NormalizedMediaMimeType(declared, data)`：取 `declared` 分号前部分；非空且不等于 `application/octet-stream` 就采用；否则 `http.DetectContentType(data)` 探测；仍为空则 `application/octet-stream`（`:93-104`）。
- ✅ 沿用：`ResourceUsesObjectStorage(providerID)`：非空且不是 `local` 即视为对象存储托管（`:106-110`）。

## 3. 连接（谁用它 / 它用什么）

- 上游：provider 的 text/image/video/audio 适配器与 `transport` 的请求构建/媒体下载路径（按模型与接口类型分流请求体）；媒体输入校验在构造 OpenAI 多模态请求时调用。
- 下游：`generation`（`Config`、`Media`）、`model`（`ChannelInterfaceVolcengineArkImage` 常量）、`net/http`（`DetectContentType`）。
- 跨域边：`provider` 内部共享 + `generation → provider` 的 `Config/Media` 类型。绿地里“模型名/URL 子串判别协议形态”属于 `provider/<axis>` 的适配器选择，不应成为跨域公共函数。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例：用**模型名/BaseURL 子串**猜协议形态（`seedance`、`grok`、`/api/plan/v3`）是隐式魔法分流；改模型名或换中转 URL 就会误判，且 `IsSeedanceVideoConfig` 的 `doubao-seedance` 被 `seedance` 包含而冗余。绿地应按 `protocolID` + manifest/显式能力分派到适配器。
- 反例：`NormalizeImageQuality` 对未知档位原样返回（fail-open 式透传），会把非法值带进上游；`NormalizeImageQuality` 又把 1k/2k/4k 与 low/medium/high 两套词汇硬绑，属于某个供应商的映射，不应放 provider 根包。
- 反例：`IsPublicMediaURL` 名字声称“公网”，实现只看 scheme；若调用方误当安全校验会造成 SSRF 盲区。`OpenAIImageInputURL` 只校验 scheme/前缀，同样不做域名/私网/IP 校验。
- 可复用内核：参考素材只收 `data:image|video` 或 http(s) 的 MIME/协议约束与对应中文错误；“声明 MIME 优先、octet-stream 才探测”的归一顺序；对象存储不等于 local 的判定；Ark Plan 需排除图片接口以避免视频请求形态误用。

## 5. 绿地重写落点（What if rewriting）

- 落点：协议形态判定与参考素材 URL 校验 → `capability/provider/<axis>`（如 `video` 的 seedance/ark 适配器、`image` 的 grok 适配器）内部；MIME 归一 → `capability/provider/transport` 媒体处理或 `capability/generation/submission` 的输入校验；对象存储判定 → assets/channeladmin 资源解析，不属 provider。
- 保留：`data:image/`、`data:video/` 与前缀校验的错误分支；1k/2k/4k 档位语义（以显式能力映射表达）；octet-stream 才探测；Ark Plan 排除图片。
- 改变：显式协议分发替代子串猜模型；未知质量档显式拒绝而不是原样返回；公网 URL 校验交给统一出站安全策略（scheme + 私网/DNS 复核），本层只做形态校验。
- 最小测试点：data:image/video 正反例；data:text 报 MIME 无效；未知质量档行为；MIME 探测回退；Ark Plan 图片接口排除。

## 6. 证据

- `backend/internal/provider/media.go:12-16` — `IsPublicMediaURL` 只判 scheme。
- `backend/internal/provider/media.go:18-30` — 分辨率→质量档映射及 default 原样。
- `backend/internal/provider/media.go:32-53` — 三种视频形态的子串判别与 Ark Plan 排除。
- `backend/internal/provider/media.go:55-91` — OpenAI 参考图/视频 URL 校验与文案。
- `backend/internal/provider/media.go:93-110` — MIME 归一与对象存储判定。
- `backend/internal/provider/media.go:8-9` — 反向 import `generation` 与 `model`。
