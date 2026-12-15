# `text/wire_validation.go`

> 域：provider · 角色：thinking 请求校验错误的分类适配 · 迁移判断：改判修订 · 代码量：约 23 行

## 1. 角色（承担什么）

把 `wire_thinking.go` 的 `*ValidationError` 翻译成 `kernel.BadAuthRequest(...)`，并给四个 thinking 入口函数套上该翻译。属于“错误分类桥”，不改校验规则本身。

## 2. 业务逻辑（可验证的事实）

- ✅ `ThinkingRequestError(err)`：若 `err` 是 `*ValidationError` → 返回 `kernel.BadAuthRequest(validation.Message)`；否则原样返回（`wire_validation.go:5-12`）。
- ✅ 包装的四个入口：`ValidateThinkingLevelRequest`、`NormalizeThinkingConfig`、`ResolveThinkingLevel`（`wire_validation.go:13-23`）——异常一律转成“请求参数错误”类。
- ❓ `kernel.BadAuthRequest` 的具体 HTTP 状态/错误码与下游分类在 `kernel` 包；本文件只证明“校验失败被归类为调用方请求错误而非上游 5xx”。
- ❓ 是否所有 `ValidationError` 都应归为 Bad Request（例如配置侧内部不一致）需核对 `wire_thinking.go` 的产出点。

## 3. 连接（谁用它 / 它用什么）

- 上游：旧仓 thinking 校验/配置入口的调用方（`wire.go`、`task*.go`、bootstrap 中的请求预处理）经这些包装函数调用（`grep ValidateThinkingLevelRequest/NormalizeThinkingConfig` 可见）。
- 下游：`wire_thinking.go` 的 `ValidateLevelRequest` / `NormalizeConfig` / `ResolveLevel`；`kernel.BadAuthRequest`。
- 跨域边：`provider/text → kernel`（错误分类）。绿地下不应再由 provider 直接产生“鉴权/请求错误”的 HTTP 语义。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用内核：区分“用户传参非法”与“上游/内部失败”的错误分类意识是正确的；thinking 参数校验错误应显式、可归因。
- 反例：错误分类应在 API 边界做，却下沉进线格式包并 import `kernel`（HTTP 请求错误语义）；`provider` 因此无法脱离旧 `kernel` 独立测试。`ThinkingRequestError` 用类型断言而非 `errors.As`，包装过的错误会漏判。
- 反例：函数名带 `Request` 直接把 HTTP 语境带进协议层；绿地 adapter 应返回 typed error（如 `ErrInvalidThinkingLevel`），由 surface 映射状态码。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/provider/text/internal` 返回 `Err*` sentinel / 校验错误类型；状态码映射放 `surface/http` 或 `task` 的 API 层；`capability/protocol` 的 Build 错误保持协议层语义。
- 必须改变：去掉 `kernel` import；用 `errors.As` 兼容包装；把“请求参数错误 vs 配置不支持”分开。
- 最小测试点：四入口对非法 level/配置返回可识别错误；包装后仍能 `errors.As` 命中；不含 HTTP 状态码知识。

## 6. 证据

- `backend/internal/provider/text/wire_validation.go:3` — `kernel` import。
- `backend/internal/provider/text/wire_validation.go:5-12` — 断言 + 转换逻辑。
- `backend/internal/provider/text/wire_validation.go:13-23` — 四个包装入口。
