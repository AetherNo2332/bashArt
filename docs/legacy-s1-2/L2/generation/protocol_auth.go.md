# `protocol_auth.go`

> 域：generation · 角色：渠道 URL 拼接与协议鉴权/签名（含 SigV4/TC3/Volcengine-V4）· 迁移判断：改判修订 · 代码量：约 353 行（非空）

## 1. 角色（承担什么）

出站请求的 URL 与鉴权适配：按渠道 BaseURL 与协议默认前缀拼路径（兼容显式版本前缀、Gemini `/v1beta`、Agnes 根路径替换）；按 `APIFormat` 或 manifest `Auth` 写入密钥头/SigV4/TC3/火山 V4 签名；判断下载链接是否与渠道同源、是否需 SecretKey。

## 2. 业务逻辑（可验证的事实）

- ✅ URL 前缀常量：`/api/plan/v3,/api/v3,/api/v1,/v1beta,/v1,/v2,/v3`；`ChannelAPIURL` 默认 `/v1`；Gemini 两类默认 `/v1beta`；Agnes 的 `/agnesapi...` 直接替换 BaseURL 路径（`protocol_auth.go:24-54`）。
- ✅ `APIURLWithDefaultPrefix`：请求路径带已知版本前缀时：与 base 前缀相同→拼剩余；不同→去掉 base 前缀再拼；base 已有前缀而请求无→直接拼；否则 `base + defaultPrefix + path`（`:56-98`）。
- ✅ `ProtocolRequestURL`：`OriginPath=true` 时用 BaseURL 的 scheme/host + spec 的绝对 path/query（替换路径）；否则走 `ChannelAPIURL`；两者都 `protocol.AppendQuery`（`:100-118`）。
- ✅ `SameProviderOrigin`：scheme+host 相等才同源；下载外部二进制同源时带 Provider Auth 与自定义头（`:120-128`；`protocol_result.go:265-278`）。
- ✅ `ApplyProviderAuth`：`claude`→`x-api-key`+`anthropic-version: 2023-06-01`；`gemini`→`x-goog-api-key`；已有 Authorization 且 APIKey 空→保留；否则 `Bearer <APIKey>`（`:130-148`）。
- ✅ `ApplyProtocolAuth`（无 auth 类型→`ApplyProviderAuth`）：`none`；`bearer`（默认 `Bearer `、默认头 `Authorization`）；`header/api-key/apikey`（必须有 Header，值为 prefix+credential）；`query`（参数名=query 或 field）；`basic`（用户名可配，密码用 SecretField）；`anthropic`（默认 `x-api-key`，补 `anthropic-version`）；`google-api-key/gemini`（默认 `x-goog-api-key`）；`volcengine-v4/aws-sigv4/tc3` 走签名；未知类型→“尚未启用的鉴权驱动”（`:150-223`）。
- ✅ 凭据字段：`secretkey/secret_key/secret` → `Config.SecretKey`，否则 `Config.APIKey`；`ProtocolAuthUsesSecretKey`：无 auth 或 `none` 为 false，否则看 SecretField 是否 secret（`:354-377`）。
- ✅ 签名：Volcengine V4 需 AccessKey+SecretKey+service，region 默认 `cn-north-1`；AWS SigV4 需 AK/SK，service 默认 `bedrock`，region 从 URL 推断失败报错；TC3 同（`:200-240` 起，余下为规范请求/签名实现）。
- ❓ 鉴权与 URL 拼接属于“provider 传输适配”，放在 generation 使 generation 反向拥有凭据用法与 `net/http`；`Config.APIKey/SecretKey` 也从 domain 类型读取（见 `types.go`）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`protocol_runtime.go:458-490`（URL/auth 应用到请求）、`protocol_result.go:273-276`（同源下载加鉴权）、`provider` 的旧手写协议（`ChannelAPIURL/ChannelAPIURLForProtocol` 被 provider 大量引用，旧 `provider/transport` 也依赖）。
- 下游：`protocol.ManifestAuth/RequestSpec`、`model.ChannelInterfaceType`、`outbound.ApplyOutboundHeaders`、`volc-sdk-golang/base`、`kernel`。
- 跨域边：**generation → 凭据与出站 URL**；实际上这是 provider/transport 的职责，绿地应整体迁到 `capability/provider`（`transport`/`auth`），generation 不接触鉴权。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：URL 前缀拼接/显式版本保留的边界、同源判定、鉴权类型枚举与签名驱动清单、SecretKey 需求判定——是旧仓对接多供应商打磨出的协议知识。
- 反例：**凭据使用与签名在 generation 域**，包括直接 import 火山 SDK，且签名依赖 `http.Request`；违反 G5“internal 禁 net/http”、职责错位、把第三方 SDK 拖进领域包。
- 反例：URL 拼接靠字符串 `HasPrefix/HasSuffix` 猜前缀（`:80-98`），对带子路径的 BaseURL 容易拼错；绿地用 `url.JoinPath` 显式语义 + 测试矩阵。
- 反例：`ApplyProviderAuth` 的 APIFormat 判断（claude/gemini/其他）与 manifest Auth 两套鉴权路径并存；绿地只走 `protocol` 声明的 Auth，遗留 APIFormat 由 manifest 表达。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/provider/transport`（URL/鉴权/签名，经中性 `Fetch` 执行）或 `foundation/outbound`（URL 校验、同源、默认前缀）；`capability/generation` 不保留本文件。
- 保留：鉴权类型语义、SecretKey 需求、版本前缀与 `/v1beta`、同源下载带鉴权、SigV4/TC3 服务/区域默认值。
- 改变：凭据不进入 generation 类型；不直接操作 `*http.Request`；鉴权只由 manifest 声明；URL 用结构化拼接。
- 最小测试：BaseURL 带/不带 `/v1`、path 带版本前缀；Gemini `/v1beta`；同源/跨源下载是否带 Auth；每种 Auth 头；缺 SecretKey fail-closed；未知 Auth 拒绝。

## 6. 证据

- `backend/internal/generation/protocol_auth.go:24-148` — URL 前缀、拼接、同源、Provider Auth。
- `backend/internal/generation/protocol_auth.go:150-240` — Manifest Auth 分发与签名入口。
- `backend/internal/generation/protocol_auth.go:354-377` — 凭据字段与 SecretKey 判定。
- 使用：`backend/internal/generation/protocol_runtime.go:458-490`。
