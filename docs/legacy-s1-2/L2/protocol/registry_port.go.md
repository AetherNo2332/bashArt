# `protocol/registry_port.go`

> 域：protocol · 角色：注册表快照端口（1 方法 interface） · 迁移判断：收敛合并 · 代码量：约 8 行

## 1. 角色（承担什么）

只有一个方法的端口：`ProtocolRegistryPort{ ProtocolRegistry() *Registry }`，让 `channeladmin` 等消费者“每次操作取当前运行时快照，并当作不可变来读”，所有者在插件安装/启停/卸载后发布替换快照（`registry_port.go:3-8`）。它是 pr10 相对 legacy-main 新增的唯一协议文件（legacy-main 无此文件）。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：端口语义是“按操作获取、按不可变消费、所有者发布替换”（`registry_port.go:3-5`）——这是旧仓里对“注册表会变”最接近正确的处理：不把 Registry 当永久单例，而是快照读。
- ❓ 端口返回裸 `*Registry`，未在类型层禁写；若调用方持有快照并调用 `Register`/`Unregister`，共享对象会被就地改写（`registry.go:25-55`）。“按不可变消费”只是注释约定，无编译期/运行期保障。

## 3. 连接（谁用它 / 它用什么）

- 上游：`cmd/server/bootstrap/channel_runtime.go:11` 接收 `protocol.ProtocolRegistryPort` 并交给 `channeladmin.NewRuntime`；`plugincenter.Runtime` 以 `ProtocolRegistry()` 方法满足该端口（`plugincenter/snapshot.go`、`plugincenter/registry.go:29-33`）。
- 下游：只引用同包 `Registry`；无 import。
- 跨域边：`assembly/bootstrap → protocol`（端口形状）；`plugincenter → protocol`（提供快照）；`channeladmin → protocol`（经端口读快照，而不是 import plugincenter）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用内核：“消费者按操作取快照 + 所有者发布替换”的方向正确，等于提前演练了 PR13“构造时冻结、只读消费”的纪律。
- 不足：快照类型本身仍带写方法，且端口是具体类型 `*Registry` 而非只读接口；真正的冻结只能靠纪律。绿地用 `module.New` 一次组装后只暴露 `Resolve/List/IsCapability`（`api.Registry`），不再需要这个端口。
- 说明性判断：此文件不是业务规则，删除它不会丢任何业务能力；它只是旧架构给“可变全局注册表”打的补丁。

## 5. 绿地重写落点（What if rewriting）

- 落点：并入 `capability/protocol/registry` + `api.Registry` 接口；不保留独立 `registry_port.go`。
- 保留：只读快照的消费纪律（G4 无全局状态、`module.New` 之后不可变）。
- 改变：调用方（`channeladmin`/`generation`）经 `api.Registry` 接口或由 `assembly` 注入的窄接口拿只读视图；插件替换由 `assembly` 重建 Module 或由上层持有新 `Registry` 值，不在协议包内提供“活表端口”。
- 最小测试点：构造后 `Resolve`/`List` 不再受外部 slice 修改影响（防共享底层数组）；`module.New` 返回的 Module 没有注册入口（G1 方法集检查）。

## 6. 证据

- `backend/internal/protocol/registry_port.go:3-8` — 端口定义与注释。
- `backend/internal/plugincenter/registry.go:29-33` — `RegistrySnapshot`/`ProtocolRegistry`.
- `backend/internal/plugincenter/snapshot.go:18` — reload 时 `c.registry = registry` 的替换语义。
- `backend/cmd/server/bootstrap/channel_runtime.go:11-25` — 端口注入 channeladmin。
- `backend/internal/generation/registry.go:15-37` — 另一条“context 传 Registry 快照”的旧做法（可对照）。
