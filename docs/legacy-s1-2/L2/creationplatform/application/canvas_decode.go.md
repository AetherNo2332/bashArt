# `application/canvas_decode.go`

> 域：creationplatform · 角色：画布文档/对象/新增节点的解码包装（`DecodeObjects`/`DecodeDocument`/`DecodeAddedNode`） · 迁移判断：明确退役 · 代码量：约 48 行

## 1. 角色（承担什么）

对 `canvas_raw.go` 三个原始校验函数的上层包装：`DecodeObjects(value any)` 校验序列化节点/连线数组并返回原对象 map（保持指针语义供回写）；`DecodeDocument(raw string)` 校验并解码文档为通用 map；`DecodeAddedNode(op CreationCanvasOp)` 把新增节点 op 按默认值生成节点对象。它们是 CP 作为 canvas 文档编解码器的导出面（decommission CPF-02）。

## 2. 业务逻辑（可验证的事实）

- ✅ `DecodeObjects(value any)`（`:7-16`）：`json.Marshal(value)` → `DomainObjectsRaw(raw)` 校验/index → 再 `creationObjects(value)` 返回 `map[string]map[string]any`（指向原始 map，注释：调用方保留指针身份）；`Marshal` 失败/`DomainObjectsRaw` 失败返回错误。
- ✅ `DecodeDocument(raw string)`（`:20-30`）：`DocumentRaw(json.RawMessage(raw))` 校验/规范化 → `decodeCanvasRaw(encoded, &value)`（`UseNumber`、禁尾随 JSON）。
- ✅ `DecodeAddedNode(op CreationCanvasOp)`（`:34-48`）：`json.Marshal(op)` → `AddedNodeRaw(raw)`（校验+`creationAddedNode`）→ `decodeCanvasRaw` 成 map。
- ✅ 三个函数把 `CreationCanvasOp`（CP 的 HTTP 外观）与 canvas 的文档形状互转；调用方若直接用 `map[string]any`/`json.RawMessage`，需自己 `Marshal`。
- 快照内非测试调用点：`canvas/application/document_raw.go:14-16` 只包装了 `DomainObjectsRaw/DocumentRaw/AddedNodeRaw`（不调本文件的 Decode*）；本文件主要是给测试/旧画布适配的导出包装（❓ 无生产调用点，见证据）。

## 3. 连接（谁用它 / 它用什么）

- 上游：旧画布/测试（`cmd/server/bootstrap/legacy_*_test.go` 等引用 `ApprovalBaseline`/`Validate*` 等同类包装）；`application` 包内 `canvas_raw.go`/`application_legacy_3.go`。
- 下游：`canvas_raw.go`（`DomainObjectsRaw/DocumentRaw/AddedNodeRaw`）、`application_legacy_3.go`（`creationObjects`/`creationAddedNode`）。
- 跨域边：`creationplatform → canvas`（文档形状/节点类型/默认值）。绿地：文档校验/默认节点/编解码全部归 Canvas 2.0 的 `canvas` 域（`contract`/`document`/`commands`/`snapshot`）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例：画布文档的编解码/默认值/校验三件事分别放在 CP 的 `canvas_raw.go`、`canvas_decode.go`、`application_legacy_3.go`，再被 `canvas/application/document_raw.go` 反向委托（`canvas → cpapp`）——**方向倒挂**：canvas 自己应有的文档规则寄生在 CP，CP 又 import canvas 的 `capability`/`commands`。这是 decommission 判 CPF-02/CPF-03 的根源。
- 可复用：`UseNumber` + 单值 JSON（禁尾随）的严格解析；校验后返回原 map 保留写回指针；新增节点默认值由能力声明生成。
- 变化：Canvas 2.0 用统一声明表（字段级 `Writers/Readers`、`x/y/width/height/locked/scopeId` 与内容字段同表）和 `Write.Apply`，不再需要 CP 的 “HTTP op → 文档 map” 双形状转换。

## 5. 绿地重写落点（What if rewriting）

- 落点：**删除**。能力归 `canvas`：文档结构在 `canvas/contract`（或 Canvas 2.0 声明表），严格 JSON 解码与默认值/校验在 `canvas` 的纯规则子包，写入在 `canvas` 的 `Write.Apply`；CP 不再导出任何画布编解码函数。
- 保留：严格 JSON（禁尾随/`UseNumber`）；新增节点默认尺寸/标题/元数据来自节点能力声明；校验失败不产生半成品。
- 最小测试（canvas 侧）：尾随 JSON 拒；`null` 文档拒；节点 ID 重复拒；默认值来自节点声明；未知节点类型拒。

## 6. 证据

- `backend/internal/creationplatform/application/canvas_decode.go:7-48` — 三个 Decode 包装。
- `backend/internal/creationplatform/application/canvas_raw.go:12-55` — 原始校验与严格解码。
- `backend/internal/canvas/application/document_raw.go:14-16` — 画布侧反向委托 CP 的 Raw 函数。
- `PR13 docs/design/gen2/creationplatform-decommission-decision-2026-12-12.md` §2.3/§4 — 画布文档 321 行 → canvas（CPF-02）。
