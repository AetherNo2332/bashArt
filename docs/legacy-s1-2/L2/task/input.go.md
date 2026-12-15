# `input.go`

> 域：task · 角色：任务类型与输入归一 · 迁移判断：保留并重写 · 代码量：约 147 行

## 1. 角色（承担什么）

任务进入队列前的类型边界与输入标准化，纯函数；决定“什么输入是合法任务输入”。

## 2. 业务逻辑（可验证的事实）

- ✅ `ValidateType`：放行 `text, canvas_text, canvas_image, canvas_video, canvas_audio` 与任意非空 `video_<suffix>`；空报错；其他不支持（`input.go:29-41`）。
- ✅ `NormalizeInput`：JSON roundtrip + `UseNumber`；绝对值 ≥2^53 的整数若精确整数则保留 `json.Number`；`config.imageParameters` 为字符串时须能解成对象；`canvasSnapshot` 经 `CompactPersistedValue` 清空任何以 `data:` 开头的字符串（`input.go:45-75,78-110,136-157`）。
- ✅ `WorkbenchKind`：仅 `metadata.source=="workbench"` 且 `input.mode==kind` 才归档；image 仅 `canvas_image`；video 仅 `canvas_video`/`video_*`（`:113-133`）。
- ❓ `ValidateType` 对 `video_` 前缀过宽（只要求非空），任意 `video_xxx` 都能入队，直到 `processTask` 才因 config 缺失失败。绿地是否收敛为 capability 枚举需确认。

## 3. 连接（谁用它 / 它用什么）

上游：`creation.go:102-105`、`application/input_rules.go:42`；下游：model、encoding/json。跨域边：无（纯规则）。

## 4. 反思（旧实现的反面教材或可复用内核）

做得好：input 归一放在进队列前，保证计费预留、密钥保护与真正执行看到同一对象；`UseNumber` 避免长 ID 丢精度；`CompactPersistedValue` 防内联媒体落 DB。问题：`WorkbenchKind` 依赖“受信 metadata”，但实际字段来自请求体，入口不校验就可伪造；type 白名单与 capability 允许表分处两处（TSK-03 的类型命名漂移来源之一）。

## 5. 绿地重写落点（What if rewriting）

落 `capability/task/intake/internal/validate.go`；`Type` 由 `TypeForCapability` 统一生成（TSK-03），客户端不再任意传 `video_xxx`；`Operation`/`capability`/`type` 的对应关系集中成表；metadata 只作非安全归档。最小测试：长 ID 精度、重复/尾随 JSON、内联 data URL 清空。

## 6. 证据

`backend/internal/task/input.go:29-41,45-75,78-110,113-157`；TSK-03 `PR13 docs/greenfield/04-slice2-w1bc-spec.md:102`。
