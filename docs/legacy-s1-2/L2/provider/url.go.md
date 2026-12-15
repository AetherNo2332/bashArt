# `url.go`

> 域：provider · 角色：供应商 URL 拼接与版本前缀归一（纯函数） · 迁移判断：保留并重写 · 代码量：约 93 行

## 1. 角色（承担什么）

provider 请求 URL 拼接的唯一公共入口：把渠道 `baseURL` 与协议 `path` 拼成最终地址，按协议补默认版本前缀（OpenAI 兼容默认 `/v1`，Gemini 默认 `/v1beta`），并处理 base/请求中已显式出现的版本前缀冲突，以及 AgnesVideo 的 `/agnesapi` 特例。纯字符串/`net/url` 计算，无 IO。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：版本前缀白名单（按序）：`/api/plan/v3`、`/api/v3`、`/api/v1`、`/v1beta`、`/v1`、`/v2`、`/v3`（`url.go:10`）。
- ✅ 沿用：`APIURL(base, path)` 默认前缀 `/v1`；`GeminiURL` 默认 `/v1beta`（`:14-21`）；`APIURLForProtocol`：`GeminiVeo`/`GeminiImage` 默认 `/v1beta`，其他默认 `/v1`（`:37-41`）。
- ✅ 沿用：`APIURLWithDefaultPrefix(base, path, defaultPrefix)` 规则（`:44-68`）：
  1. base 去尾 `/` 与空白；path 空则原样返回 base；path 补前导 `/`；
  2. `requestPrefix`（path 显式版本）非空：若与 `basePrefix` 相同 → `base + path 去掉该前缀`；不同 → `base 去掉 basePrefix + 完整 path`（**请求路径的显式版本优先**，例如 base 残留 `/v1`、path 是 `/v2/...` 时切到 `/v2`）；
  3. 否则若 base 已带版本前缀 → `base + path`（不重复补）；
  4. 否则 → `base + defaultPrefix + path`。
- ✅ 沿用：前缀识别：请求侧大小写不敏感，要求 `== prefix` 或 `prefix+"/"`/`prefix+"?"`/`prefix+"#"`；base 侧大小写不敏感，要求 `== prefix` 或以 `prefix` 结尾（`:70-92`）。
- ✅ 沿用：`APIURLForProtocol` 的 AgnesVideo 特例：仅当接口是 `AgnesVideo` 且 path 以 `/agnesapi` 开头，且 base/path 都可解析、base 有 scheme/host、path 以 `/` 开头时，用 path 的 Path/RawPath/RawQuery 替换 base 的对应部分并清空 Fragment 后返回（`url.go:25-36`）。
- ✅ 沿用（测试）：`url_test.go:33`（Gemini 默认 v1beta）、`url_test.go:41`（Agnes 特例）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`provider/transport/client.go:208`、`transport/video.go:326,336` 用 `provider.APIURL` 拼请求；`cmd/server/bootstrap/text_gemini.go:98`、`provider_http_transport.go:40` 用 `provider.GeminiURL`；`bootstrap/generation_consumers.go:17` 的 `apiURL` 也是转发；`proxy.go` 的路径归一边界复用前缀识别。
- 下游：`net/url`、`strings`、`model.ChannelInterfaceType`。
- 跨域边：`provider → model`；同时 `generation/protocol_auth.go:28-57` 复制了一份几乎相同的 `APIURLWithDefaultPrefix`，说明 URL 规则在 provider 与 generation 双处实现（❓ 以哪份为准需核对）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例：同一套版本前缀归一在 `provider/url.go` 与 `generation/protocol_auth.go` 各写一份（`ChannelAPIURLForProtocol`/`APIURLWithDefaultPrefix`），而 `proxy.go` 又引用了另一套前缀函数与 `model` 类型——双实现极易漂移。绿地应只在 transport 归一一次。
- 反例：用“前缀字符串 + 前后缀匹配”拼 URL 而不是 `url.JoinPath/ResolveReference`，对 base 带 query、多个版本段、编码字符等边界脆弱；`channelAPIPrefixes` 中的 `/api/plan/v3` 比 `/v1` 长，依赖列表顺序先匹配长前缀，隐式约束强。
- 反例：`APIURLForProtocol` 依赖 `model.ChannelInterfaceType` 枚举做默认前缀与 Agnes 特例，把协议判定与存储枚举耦合；绿地的默认前缀应由 `protocol` 适配器/manifest 声明。
- 可复用内核：**请求路径显式版本 > baseURL 残留版本 > 协议默认版本**这条优先级是真实踩过坑的兼容规则；不重复拼前缀；Agnes 查询参数原样保留；Gemini 用 `/v1beta`、OpenAI 兼容用 `/v1`。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/provider/transport` 内部的 URL 归一纯函数（可用 `net/url`，不 import `net/http`）；默认版本前缀由各 `capability/provider/<axis>` 适配器/manifest 声明并传入；`generation` 的重复实现删除，统一引用 transport/`protocol` 侧。
- 保留：上述优先级顺序、7 个版本前缀集合、Gemini `/v1beta` / OpenAI `/v1` 默认、Agnes 特例的 path+query 替换、不重复补前缀。
- 改变：去掉 `model.ChannelInterfaceType` 依赖，以协议/接口声明传入默认前缀与特例标记；合并 `RequestAPIPathPrefix` 与 `proxy.go` 的前缀表；补 base 带 query/fragment 与多重前缀的测试。
- 最小测试点：无前缀 base/path 补默认；base 有前缀不重复；path 与 base 不同版本时 path 胜；已同前缀去重；Agnes `/agnesapi` 带 query；空 path；大小写。

## 6. 证据

- `backend/internal/provider/url.go:10` — 版本前缀白名单。
- `backend/internal/provider/url.go:14-42` — 三个入口与协议默认前缀、Agnes 特例。
- `backend/internal/provider/url.go:44-68` — `APIURLWithDefaultPrefix` 优先级规则。
- `backend/internal/provider/url.go:70-92` — 请求/base 侧前缀识别。
- `backend/internal/provider/url_test.go:33,41` — Gemini 与 Agnes 断言。
- `backend/internal/generation/protocol_auth.go:28-57` — 重复实现（双份证据）。
- `backend/internal/provider/transport/client.go:208`、`transport/video.go:326,336` — 调用点。
