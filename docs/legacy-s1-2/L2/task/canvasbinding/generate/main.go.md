# `canvasbinding/generate/main.go`

> 域：task · 角色：Go wire 类型→TS 契约代码生成器（开发工具） · 迁移判断：明确退役 · 代码量：约 109 行

## 1. 角色（承担什么）

开发用 main：用 `reflect` 遍历 canvas commands 与 task canvasbinding 的 Go 类型，生成 TypeScript 接口到 `../web/src/lib/canvas/command-contract.generated.ts`（可传参覆盖路径）。

## 2. 业务逻辑（可验证的事实）

- ✅ 映射：`canvasDrawingOp→DrawingOperation`、`canvasPrevisPatchOperation→PrevisOperation`；`Document`→`Record<string,unknown>`；`time.Time`→string；string/bool/number/int/int64/float64/interface/map/slice/struct；字段名取 json tag（空或 `-` 跳过）；omitempty 或指针→`?`；指针非 omitempty→`| null`；`Operation.type`→`OperationType`；`protocolVersion`→`1`（`generate/main.go:18-80`）。
- ✅ 输出：`CANVAS_COMMAND_PROTOCOL = 1 as const`、`OperationType` 联合；类型按名字排序；尾部单个换行；写文件 0644（`:86-111`）。
- ⚠️ 全局 `seen`/`output` map；panic on unknown kind；硬编码前端路径。

## 3. 连接（谁用它 / 它用什么）

上游：开发者手动 `go run ./internal/task/canvasbinding/generate`；依赖 `canvas/commands`、`canvas/mediaversions`、`task/canvasbinding`。输出给前端 TS。跨域边：task → 前端生成契约（产物）。

## 4. 反思（旧实现的反面教材或可复用内核）

问题：一个 dev 工具放在 task 包（`canvasbinding/generate`）并反向 import canvas 包；生成结果依赖反射顺序/类型名；`protocolVersion` 写死 `1`；`Document` 全部 unknown。绿地契约单一来源应由 `contracts/`（或 canvas/api）维护，生成器随 owner 域放置，CI 校验生成物一致（PR13 Slice4 已有 contracts 思路）。

## 5. 绿地重写落点（What if rewriting）

删除，不迁移。canvas 命令/任务提交 DTO 的 TS 生成归 `capability/canvas` 或 `contracts/` 的生成工具；task 的 `api` 若需前端类型，同样由统一契约生成，不进运行时包。

## 6. 证据

`backend/internal/task/canvasbinding/generate/main.go:1-112`；生成物路径硬编码 `:87`。
