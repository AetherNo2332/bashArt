# `protocol/manifest_values.go`

> 域：protocol · 角色：manifest 路径/值/标识符校验小工具 · 迁移判断：保留并重写 · 代码量：约 64 行

## 1. 角色（承担什么）

四个纯函数：`firstPathJSONValue`（字符串或对象→JSON 文本的取值）、`setMapPath`（按点路径写嵌套 map）、`isRelativePath`（相对根路径校验）、`validManifestIdentifier`（插件/provider/参数 ID 校验）。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：`firstPathJSONValue`：依次取路径；string 且 trim 非空返回 trim 值；nil 跳过；其他类型（对象/数组/数字）`json.Marshal` 为文本返回（保证工具参数永远是 JSON 文本）（`manifest_values.go:9-27`）。
- ✅ 沿用：`setMapPath(target, "a.b.c", v)`：按 `.` 切分（去首尾 `.`），逐层不存在则建 `map[string]any`，最后写叶子；中间层若已是非 map 值会被覆盖为新 map（`manifest_values.go:29-43`）。
- ✅ 沿用：`isRelativePath`：`url.Parse` 后要求 `Path != ""`、以 `/` 开头、不以 `//` 开头、`Host==""`、`User==nil`、`Scheme==""`（`manifest_values.go:45-48`）。实测允许 query 字符存在？`url.Parse("/v1/x?y=1")` 有 Path `/v1/x`，Query 非空但 Host 空——返回 true，即带 query 的 path 会被接受，之后由宿主 `ProtocolRequestURL` 再与 spec.Query 合并（可能覆盖/重复）；旧 manifests 可能依赖 path 内联 query。
- ✅ 沿用：`validManifestIdentifier`：长度 1..96；字符只允许 `a-z`、`0-9`、`-`、`_`、`.`；首字符不能是 `-_.`；**不允许大写**（`manifest_values.go:50-64`）。被 provider ID、参数名（另有正则）、payment method（更严格）等复用。

## 3. 连接（谁用它 / 它用什么）

- 上游：`expression.go:516-536`（`manifestPathValue` 是 pathValue 的实际实现）、`manifest_request.go:511-528`、`manifest_adapter.go:100-108`（tool args）、`manifest.go`（校验）、`image_parameters.go:184`（绑定命名空间）。`manifestPathValue` 定义在 `expression.go`，而被多处调用；本文件 `pathValue` 只是转发（`manifest_request.go:511-513`）——路径解析的真实实现在 `expression.go`。
- 下游：`encoding/json`、`net/url`、`strings`。
- 跨域边：纯内部 helper；随 manifest/registry 校验保留在 `capability/protocol/manifest/internal`。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：`firstPathJSONValue` 的“对象→JSON 文本”对工具调用参数是必要兼容；`validManifestIdentifier` 的小写白名单防止路径/命名空间注入；`isRelativePath` 拒绝 scheme/host/userinfo/`//`。
- 不足：`isRelativePath` 不拒绝 `.`/`..` 段与内联 query；`setMapPath` 对中间层类型冲突静默覆盖；路径解析分散在三处（`manifestPathValue`、`pathValue`、`setMapPath`），读代码要来回跳。
- 命名：`isRelativePath` 实为“根相对 URL path”，且要求前导 `/`；建议改名 `isRootRelativePath` 并加 `..` 段校验。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/protocol/manifest/internal`（纯 helper）或 `capability/protocol/api` 之外的内部包；也可给 provider 共用。
- 保留：`firstPathJSONValue` 的 JSON 文本化；`setMapPath` 嵌套写；`validManifestIdentifier` 字符白名单与长度；`isRelativePath` 的 scheme/host/userinfo/`//` 拒绝。
- 改变：增加 `..` 段与内联 query 的显式策略；`setMapPath` 冲突报错；路径解析统一一个函数；`validManifestIdentifier` 与参数名正则、payment method 规则分别命名，避免复用时边界不一致。
- 最小测试点：`firstPathJSONValue`（string/对象/数组/nil/空串）；`setMapPath` 新键/覆盖/中间值冲突；`isRelativePath` 各类非法（`http://x`、`//x`、`/a/../b`、空、`a`）；identifier 首字符/大写/长度/非法字符。

## 6. 证据

- `backend/internal/protocol/manifest_values.go:9-64` — 四个 helper。
- `backend/internal/protocol/expression.go:516-536` — `manifestPathValue` 真实路径解析。
- `backend/internal/protocol/manifest_request.go:511-528` — `pathValue`/`firstPathValue` 转发。
- `backend/internal/protocol/manifest_adapter.go:100-123` — tool args JSON 文本取值。
- `backend/internal/protocol/manifest.go:286-291, 303-308` — ID 校验调用。
