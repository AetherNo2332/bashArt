# `application/canvas_raw.go`

> 域：creationplatform · 角色：画布原始 JSON 的严格解码/校验（`DomainObjectsRaw`/`DocumentRaw`/`AddedNodeRaw`） · 迁移判断：明确退役 · 代码量：约 55 行

## 1. 角色（承担什么）

对 `json.RawMessage` 形状的画布输入（对象数组/文档/新增节点 op）做“严格解码 → 结构校验 → 规范化再编码”的三个纯函数；`decodeCanvasRaw` 用 `json.Decoder.UseNumber()` 并拒绝尾随 JSON。`canvas/application/document_raw.go:14-16` 直接委托这三个函数。

## 2. 业务逻辑（可验证的事实）

- ✅ `DomainObjectsRaw(raw)`（`:12-22`）：`decodeCanvasRaw(raw,&value)`（`any`）→ `creationObjects(value)`（`[]any`，每项 map，`id` 非空且唯一）→ `json.Marshal(indexed)` 返回 `id→object` 的 JSON 对象（**数组变对象**的规范化）。空/非数组 → 400 “画布节点或连线格式无效”；id 缺失/重复 → 400 “画布对象 ID 缺失或重复”。
- ✅ `DocumentRaw(raw)`（`:23-32`）：`decodeCanvasRaw(raw,&doc map[string]any)`；`doc == nil`（`null` 输入）→ 400 “画布文档格式无效”；返回 `json.Marshal(doc)`。
- ✅ `AddedNodeRaw(raw)`（`:33-39`）：`decodeCanvasRaw` 到 `creationCanvasOp` → `json.Marshal(creationAddedNode(op))`（节点默认值在 `application_legacy_3.go:286-316`）。
- ✅ `decodeCanvasRaw(raw, dst)`（`:41-55`）：`json.NewDecoder(bytes.NewReader(raw))` + `UseNumber()`（保留数字原文，避免 float64 精度/格式变化）；`Decode(dst)`；再 `Decode(&extra)`：若不是 `io.EOF`（有尾随值）→ 错误 `unexpected trailing canvas JSON value`。→ **单值严格 JSON**，尾随内容被拒绝。
- 注意：`UseNumber` 只在解码到 `any`/map 的路径生效；`AddedNodeRaw` 解码到 `creationCanvasOp` 的结构体字段（`*float64`/`map[string]any`），数字会按字段类型（float64 或 any 里的 json.Number）呈现——`creationAddedNode` 之后 `json.Marshal` 可能输出 `json.Number` 原样文本，与普通 float64 序列化一致。
- ❓ 该函数直接返回 `kernel.BadAuthRequest` 错误（400），不区分“格式错/结构错”；与 `creationDocument`（`application_legacy_3.go:81-88`）的 `Unmarshal` 解析（非严格、不 `UseNumber`）并存两套解码。

## 3. 连接（谁用它 / 它用什么）

- 上游：`canvas/application/document_raw.go:14-16`（`DomainObjects/Document/AddedNode` 三函数委托）；`application/canvas_decode.go`（`DecodeObjects/DecodeDocument/DecodeAddedNode` 调用）；`application_legacy_3.go:81-88` 同类的非严格版 `creationDocument`。
- 下游：`creationObjects`、`creationAddedNode`（`application_legacy_3.go`）、`kernel`、`encoding/json`/`bytes`/`io`/`fmt`。
- 跨域边：`creationplatform → canvas`（文档结构与 op 形状）；`canvas → creationplatform/application`（`document_raw.go` 包装）。绿地：全部归 `canvas` 的文档/命令子包，CP 不导出画布 JSON 函数。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：`UseNumber` + 尾随值拒绝 + 规范化（数组→id 索引对象）+ “节点 ID 唯一” 的严格解析规则；对数字不丢精度的态度。
- 反例：同一画布文档在旧壳有三套解码（`decodeCanvasRaw` 严格 / `creationDocument` 普通 / `json.Unmarshal` 在别处），错误类型/消息不一；由 CP 导出给 canvas 用，方向倒挂（`canvas/application/document_raw.go` 调 `cpapp`）。
- 反例：`DomainObjectsRaw` 把“数组”规范化为“id→对象”的 JSON 对象，改变了调用方拿到的形状（`document_raw.go:14`），但 `DecodeObjects` 又返回原始 map——同一个“对象集合”有两种表示，容易误用。

## 5. 绿地重写落点（What if rewriting）

- 落点：**删除**；严格 JSON 解析/规范化归 `canvas`（Canvas 2.0 的文档/命令契约校验），节点默认值归 canvas 声明表；CP 不参与。
- 保留：`UseNumber`、拒绝尾随 JSON、`id` 唯一、数组/索引对象形状明确。
- 最小测试（canvas 侧）：`"null"` 文档拒；`[]` 空对象数组按约定处理；尾随 JSON 拒；重复 id 拒；大整数不丢精度。

## 6. 证据

- `backend/internal/creationplatform/application/canvas_raw.go:12-55` — 三个 Raw 函数与严格解码器。
- `backend/internal/canvas/application/document_raw.go:14-16` — 画布侧委托。
- `backend/internal/creationplatform/application/canvas_decode.go:18-48` — `Decode*` 包装。
- `backend/internal/creationplatform/application/application_legacy_3.go:81-88,286-316` — 另一套 `creationDocument` 与节点默认值。
