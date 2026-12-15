# `selection.go`

> 域：logicalmodel · 角色：Agent 媒体工具的 selectionId 合同与参数校验 · 迁移判断：保留并重写（W1 范围外） · 代码量：约 200 行

## 1. 角色（承担什么）
定义模型选择的“不透明句柄”合同：`selectionId` 用 HMAC-SHA256 签名并绑定 `(version=2, userID, channelModelID)`；只在选中时证明“哪条渠道模型记录”，使用权时重新校验价格/能力/权限/预算。另含 selection 字段的 JSON 存在性/类型校验、旧字段识别、`channel::modelKey` 解析、显示标签。主要服务 Agent 媒体工具（Slice 4 范畴），**不在 W1 目录/路由 Batch 2A 范围**。

## 2. 业务逻辑（可验证的事实）
- ✅ Token 结构（`selection.go:20-44,58-109`）：`SelectionClaimVersion = 2`；签名域字符串 `cloud-agent-selection`；payload = base64url(JSON `{v,u,m}`)；签名 = base64url(HMAC-SHA256(key, domain+"\n"+payload))；格式 `payload.signature`。
- ✅ 解码校验顺序：格式（有点、两段非空）→ HMAC 常量时间比较 → base64/JSON 解析 → 版本必须为 2 → `claims.UserID` 必须等于当前用户（去空白）→ `claims.ChannelModelID` 非空；错误分类 `malformed/signature/payload/version/user/missing_record` + 中文可读消息；签发要求 userID 与 channelModelID 非空。
- ✅ 合法选择字段只有四个：`selectionId`、`logicalModelId`、`channelId`、`channelModelKey`（`selection.go:111-127`）。`SelectionProvided` 只要任一字段**出现**（包括显式 null/空串）就为 true；JSON 解析失败也返回 true（保守）。
- ✅ `ValidateSelectionFields`（`selection.go:198-223`）：对出现的每个字段要求 JSON 值为 string（null/非 string → `type_mismatch`）；非空但全空白 → `invalid_value`。`FirstLegacySelectionField`：旧字段 `logicalModelId/channelId/channelModelKey` 中第一个“显式非空字符串”（null/空不算）。
- ✅ `SplitChannelModel`（`selection.go:129-134`）：按 `::` 切分 `channel::modelKey`，两侧去空白，必须都非空才 ok。
- ✅ `ModeLabel`：video→“视频”，其他→“图片”。
- 说明：`selectionId` 只绑定渠道模型记录身份，**不绑定价格/能力/预算**；真正提交时重查（文件头注释 `selection.go:1-4`）。

## 3. 连接（谁用它 / 它用什么）
- 上游：Agent 媒体工具/模型列表调用方（`canvas/agentadapter/agentmedia` 等）使用 selection 字段与 token；`logicalmodel` 内其他文件未直接调用它。
- 下游：`kernel.BadAuthRequest`、`encoding/json`、`crypto/hmac`、`crypto/sha256`；签名 key 由组合根注入（旧实现来自 service settings）。
- 跨域边：模型选择句柄的签发/验证若保留，应由未来 `capability/agent` 的媒体工具准入使用；不是 `task` 或 `billing` 的边界契约。

## 4. 反思（旧实现的反面教材或可复用内核）
- 可复用内核：版本化 token、域分隔符签名、HMAC 常量时间比较、错误分类（供模型自我修正）、旧字段兼容、null/空白严格校验；“句柄只证身份，提交时重核权限价格”的原则非常关键。
- 反面 1：把 Agent 工具的对话错误文案（“请原样复制 model_list 返回的 selectionId…”）写进领域包；文案应归工具层。
- 反面 2：旧字段白名单与 `FirstLegacySelectionField` 兼容逻辑长期留在一个新合同旁，说明迁移未收尾；绿地只需一个 typed `ModelSelection` 入口。
- 反面 3：签名 key 由 `[]byte` 参数穿入，调用方自行管理；绿地应由专门端口（identity/settings）持有密钥并只暴露 `Issue/Verify`。
- 反面 4：**范围**：PR13 `05` 明确 W1 先落 `logical_model + system_channel`、Agent 是 Slice 4；因此 Batch 2A 不应把本文件当 W1 必做项。

## 5. 绿地重写落点（What if rewriting）
- 落点：W1 不实现；Slice 4 时归 `capability/agent`（媒体工具准入）或其 `selection` 子模块，签名密钥经 `identity`/`policysettings` 窄端口注入；`logicalmodel` 只提供“按 id/modelKey 复核并重新解析路由”的 api。
- 要保留的语义：v2 内容、签名域、用户绑定、错误分类、字段严格类型、`channel::modelKey` 切分；提交时重核权限/价格/能力。
- 必须改变的做法：不再放 `logicalmodel` 主路径；不把工具文案写进领域；句柄不携带价格/额度。
- 最小测试点：token 往返；篡改签名/旧版本/他人 token/缺记录各自错误分类；null/空白字段拒绝；`channel::modelKey` 解析边界。

## 6. 证据
- `backend/internal/logicalmodel/selection.go:1-4,20-44` — 合同意图与版本/分类。
- `backend/internal/logicalmodel/selection.go:58-109` — 签名与校验顺序。
- `backend/internal/logicalmodel/selection.go:111-134,144-173` — 字段白名单、旧字段、`SplitChannelModel`。
- `backend/internal/logicalmodel/selection.go:198-223` — 严格字段校验。
- `PR13 docs/greenfield/05-gen2-impact-and-legacy-distillation.md` §二 Slice 4；`PR13 docs/greenfield/04-slice2-w1bc-spec.md` §1.2（W1 范围未含 selectionId）。
