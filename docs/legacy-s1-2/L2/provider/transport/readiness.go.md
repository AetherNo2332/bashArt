# `transport/readiness.go`

> 域：provider · 角色：依赖就绪守卫（fail-closed） · 迁移判断：收敛合并 · 代码量：约 36 行

## 1. 角色（承担什么）

transport 三个装配对象的“是否可安全调用”检查：`ConfigResolver.Ready()`、`MediaHydrator.Ready()`、`StyleApplication.Ready()`。用反射辅助 `missing(value)` 判断 nil 指针/接口/map/slice 等，任一必需依赖缺失即返回 `generation.ErrExecutionUnavailable`。属于防御性装配检查（薄文件）。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：`missing(value)`：nil → true；`reflect.Kind` 为 Pointer/Interface/Func/Map/Slice/Chan 且 `IsNil()` → true；其他 false（`readiness.go:8-18`）。
- ✅ 沿用：`ConfigResolver.Ready()`：`s == nil` 或 Store 缺失 或 `Normalize == nil` → `generation.ErrExecutionUnavailable`（`:19-24`）。
- ✅ 沿用：`MediaHydrator.Ready()`：`s == nil` 或 Store 缺失 或 Source 缺失 → 不可用（`:25-30`）。
- ✅ 沿用：`StyleApplication.Ready()`：`s == nil` 或 Store 缺失 → 不可用（`:31-36`）。
- ✅ 沿用：三个 `Ready()` 都被业务方法当作前置门槛（`capability.go:12,59`、`generation_ports.go:41` 等），属于 fail-closed：半装配对象拒绝执行而不是空指针 panic 或静默跳过。

## 3. 连接（谁用它 / 它用什么）

- 上游：`ConfigResolver.ValidateImageCapability/ValidateVideoCapability`（`capability.go:12,59`）、`CapabilityValidator.ValidateCapabilityAndAssets`（`generation_ports.go:41`）及 transport 内部调用点。
- 下游：`generation.ErrExecutionUnavailable`、`reflect`。无 IO。
- 跨域边：`transport → generation`（错误哨兵）。绿地里“装配是否完整”应由 `assembly` 构造期校验 + 构造器返回 error，不再用运行期 `Ready()`。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例：用 `reflect` 做 nil 检查（含 map/slice/func）而非接口 nil 判断，说明依赖字段形态松散（可能是接口、指针、函数）；`missing` 把“零值 map/slice/func”也当缺失，可能误伤合法的空实现。这类检查是“半初始化对象”存在的症状。
- 反例：把装配校验做成运行期 `Ready()` 并靠每个业务方法手动调用（`if s.Ready() != nil`），漏调即可能 nil panic；绿地 `New(deps) (T, error)` 构造时即校验并冻结（ARCHITECTURE G4/约定），无需 `Ready()`。
- 可复用内核：**缺依赖必须 fail-closed 返回稳定错误（不可用），不能 panic 或静默放行**；三个对象必需依赖清单（Resolver: Store+Normalize；Hydrator: Store+Source；Style: Store）是装配约束的事实。

## 5. 绿地重写落点（What if rewriting）

- 落点：不保留独立 `readiness.go`。依赖完整性在 `assembly`/`module.New(deps)` 构造期校验并返回错误；若保留运行期守卫，归 `capability/provider/transport` 的构造器而非每个 handler。
- 保留：缺任何必需依赖 → `ErrExecutionUnavailable`（或构造错误）的 fail-closed 语义；三个对象各自的依赖清单。
- 改变：去掉 `reflect` 泛化 nil 检查，改为具体类型/接口 nil 判断或构造期必填；不提供 `Ready()` 这种可被漏调的方法。
- 最小测试点：缺 Store / 缺 Normalize / 缺 Source 时 `New` 报错或调用返回不可用；nil receiver 不 panic；正常装配可调用。

## 6. 证据

- `backend/internal/provider/transport/readiness.go:8-18` — `missing` 反射判定。
- `backend/internal/provider/transport/readiness.go:19-36` — 三个 `Ready()` 与依赖清单。
- `backend/internal/provider/transport/capability.go:11-14,58-61` — `Ready()` 的前置调用。
- `backend/internal/provider/transport/generation_ports.go:40-43` — `CapabilityValidator` 的 `Ready()` 检查。
- `D:\DevProjects\bashArt-greenfield\backend\ARCHITECTURE.md:13,42` — `module.New(deps)` 与 G4 装配纪律（绿地对照）。
