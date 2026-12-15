# `user_errors.go`

> 域：task · 角色：任务错误用户文案分类 · 迁移判断：保留并重写 · 代码量：约 230 行

## 1. 角色（承担什么）

把任务里保存的原始错误（可能含上游 JSON、URL、栈）转成用户可读的中文原因；`UserFacingFailure/Kind` 加操作类型前缀。

## 2. 业务逻辑（可验证的事实）

- ✅ `UserFacingKind`：cloud_agent 操作→“模型调用”；type 含 image→图片生成、video→视频生成、audio→音频生成；canvas_text→文本生成；其余“任务”（`user_errors.go:25-39`）。
- ✅ 分类优先级（`classifyUserFacingTaskError`）：空→默认；含 `；上游：` → 前缀处理（审核→审核文案，可行动上游提示合并）；审核→固定审核文案；先解结构化 provider message（JSON `{...}` 找 message/msg/detail/error.message/error），再解 wrapped（`接口请求失败:`/`Request failed with status code`）；再判存储（UserDisable / 上传失败/OSS/COS/七牛）；网络 pattern→“网络异常。”；无 providerMessage 时按 429→繁忙、401/403→鉴权、404→地址不可用、500/502/503/504→不可用；基础设施 pattern→网络异常；最后截 240 runes（`:85-134`）。
- ✅ 可行动上游提示只对已知类：图片过大/模型无可用渠道/图片尺寸格式不支持（`:174-187`）；**不直接回显上游原文**（注释，`:173`）。
- ✅ `UserFacingError` 最后仍走 `SanitizeUserVisibleError`（隐藏 task ID/URL）（`:71-73`）。
- ❓ 代码注释称与前端 `web/src/lib/generation-error.ts` 保持同一分类，但两处独立实现，无共享测试，存在漂移风险。

## 3. 连接（谁用它 / 它用什么）

上游：`public_task.go:22-24`、`output.go:138`、`cancel.go` 等；下游：`kernel.TruncateRunes`、`provider`。跨域边：文案属用户面（view/surface）。

## 4. 反思（旧实现的反面教材或可复用内核）

做得好：按错误语义给可行动文案，审核文案明确“未扣除或已退还”；不把上游原文/URL 回显；先解结构再分类，比简单截断可靠。问题：分类依赖字符串 pattern 与中英文混合文案，脆弱；与前端重复实现；`UserFacingKind` 用 `strings.Contains(type,"image")` 等同样在猜类型（TSK-03 同源）。绿地把分类留在用户面（view/surface）并以 capability/错误码为主键，不靠文案 pattern。

## 5. 绿地重写落点（What if rewriting）

落 `capability/task/view`（或 surface/http 的 error presenter）：输入 `api.Error`/`diagnostic` 枚举 + 安全英文 code，输出中文文案；与前端共享 code→文案表（单一源）。保留审核/网络/存储/HTTP 分类与不泄露原则。最小测试：审核码→固定文案；带 URL/堆栈的错误→网络/默认；`task_xxx`→隐藏。

## 6. 证据

`backend/internal/task/user_errors.go:13-39,45-134,153-251`。
