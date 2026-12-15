# `capability_screen_apply.go`

> 域：generation · 角色：AutoDL 固定画面规格的请求修正 · 迁移判断：改判修订 · 代码量：约 22 行（非空）

## 1. 角色（承担什么）

在视频任务校验前，对 AutoDL（`fixedScreenSpec` 非空）应用固定画面规格：清空比例（工作流不声明独立宽高比），把 `VQuality` 归一到插件清单允许的标签；自动/默认值回落到 profile 默认分辨率；`IsAutomaticVideoResolution` 定义“自动”集合（`capability_screen_apply.go:1-24`）。

## 2. 业务逻辑（可验证的事实）

- ✅ 仅当 `profile.FixedScreenSpec != nil`：`input.Config.Size=""`；`VQuality` 能匹配声明值→替换为声明写法；否则若为自动值（`""/auto/default/medium/high`）→ `DefaultResolution`（`:5-24`）。
- ✅ 如果既非自动又不在声明值内，函数不改，后续 `ValidateVideoTask` 的 `VideoResolutionNameRequest` 会报“输出分辨率不在当前模型支持范围”（`task_capability_video.go:147-151`）。
- ✅ 清空比例意味着 AutoDL 不会因为视频比例校验被拒（`task_capability_video.go:141-145` 要求 `Size != ""` 才校验）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`task_capability.go:328,538`（管理/自定义视频校验前）。
- 下游：本包 `VideoResolutionNameRequest`（`types.go:443-466`）、`VideoCapabilityConfig.FixedScreenSpec`。
- 跨域边：AutoDL 工作流规格（provider 插件 manifest）→ 视频 profile → 请求归一；绿地属 provider/workflow 适配，不进 generation 核心。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：“自动值回落默认；显式非法值不替换而交给校验拒绝”是安全模式。
- 反例：清空 `Size` 的副作用藏在独立函数，调用顺序敏感（必须在校验前、且仅 AutoDL）；这类协议特例不应散落 generation 引擎。
- 反例：自动集合与 `VideoResolutionNameRequest` 里的 `auto/default/medium/high` 重复维护，易漂移。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/provider` 的 AutoDL 适配（或 workflow 适配层）+ `capability/generation/submission` 的通用“自动值→默认”规则；不放进 generation 核心校验。
- 保留：自动/默认回落、显式非法值交校验拒绝。
- 改变：协议特例不写 generation；`FixedScreenSpec` 作为 profile 声明数据传入。
- 最小测试：自动值→默认；声明值大小写归一；非法值不被替换；非 AutoDL 不触发清空比例。

## 6. 证据

- `backend/internal/generation/capability_screen_apply.go:5-24` — 全部逻辑。
- 调用点：`backend/internal/generation/task_capability.go:328,538`。
