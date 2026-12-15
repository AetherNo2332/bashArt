# `progress.go`

> 域：generation · 角色：从上游响应提取并同步生成进度百分比 · 迁移判断：保留并重写 · 代码量：约 103 行（非空）

## 1. 角色（承担什么）

`ProgressFromResponse` 从任意上游 JSON 中找进度值并归一为 0–100 整数；`SyncProgress` 若有进度则经 `TaskProgress` 端口写入任务/日志。它是 provider 观测结果 → task 进度的桥。

## 2. 业务逻辑（可验证的事实）

- ✅ 进度键（大小写/`_-.空格` 归一后比较）：`progress/progresspercent/progresspercentage/percent/percentage/completion/completionpercent`；容器键：`data/result/task/output/operation/response/meta/metadata`；递归深度最多 8（`progress.go:10-12,37-78,110-112`）。
- ✅ 值：数字或字符串（可带 `%`）；NaN/Inf/负值/>100 视为无效；**非显式百分比**且 `0 < value < 1` 时 ×100（`:80-108`）。
- ✅ 结果 `math.Round` 取整；任一无效则返回 `(0,false)`（`:101-108`）。
- ✅ `SyncProgress`：taskID 为空、无 Progress 端口或响应无有效进度→不调用端口（`:26-35`）。
- ❓ `findProgressInMap` 先按进度键顺序扫描当前层所有键（无序 map 遍历，但按 wantedKey 外层循环，结果确定），再按容器顺序下钻；同一层既有 `progress` 又有 `percent` 时取 `progress`（`:56-78`）。
- ❓ 值 `1` 在非百分比时按 1% 还是 100%？代码仅 `<1` 才 ×100，所以 `1` 当 1%；`1.0` 来自上游可能意为 100%——旧语义如此，绿地如保留需明确文档或切换为显式 percent 字段。

## 3. 连接（谁用它 / 它用什么）

- 上游：`cmd/server/bootstrap/provider_transport_effects.go:58`（`engine.SyncProgress(metadata.TaskID, observation.Body)`）；`task/application/generation_ports.go:29`（`GenerationProgress.SyncProviderTaskProgress` 调 `ProgressFromResponse` 后 `Update(taskID, progress)`）；`bootstrap` 测试 `legacy_step16_provider_effects_test.go:91`。
- 下游：`TaskProgress` 端口（`deps.go:17-21`）；仅在 `Engine.SyncProgress` 里使用。
- 跨域边：**provider transport 观测 → generation progress → task 进度落库**；历史任务进度列表读取它。绿地：进度提取可归 `capability/provider/transport`（响应观测）或 `capability/task`（投影），不必在 generation 不变量内。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：多键名兼容、0–1 分数→百分比、字符串 `%`、深度/范围防呆、无效即忽略（不把 0 写回覆盖真实进度）。
- 反例：进度提取靠“猜键名 + 深度递归遍历任意响应”，无协议声明；上游返回 `progress: 1` 会被当 1% 的歧义就是代价；绿地应由 provider 的 poll 解析明确产出 `Progress *int`。
- 反例：放在 generation 核心且只被 transport 调用，属于职责错位；绿地归 provider 观测或 task。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/provider`（poll/response 解析给 `Progress`）+ `capability/task`（进度写入与投影）；若保留通用提取，放 `capability/generation/polling` 的 observation 可选字段。
- 保留：百分比/分数归一、非法值忽略、范围 0–100。
- 改变：不深度猜键；由 adapter 声明进度字段；明确 `1` 的语义（建议配合 provider 明确 percent 0–100）。
- 最小测试：`{"data":{"progress":0.5}}→50`；`"42%"→42`；`1.2→1`（round）；超 100/负值无效；嵌套深度 9 不读。

## 6. 证据

- `backend/internal/generation/progress.go:10-112` — 键/容器、递归、归一。
- 调用：`backend/cmd/server/bootstrap/provider_transport_effects.go:58`、`backend/internal/task/application/generation_ports.go:29`。
- 相关测试：`backend/internal/generation/errors_progress_test.go`。
