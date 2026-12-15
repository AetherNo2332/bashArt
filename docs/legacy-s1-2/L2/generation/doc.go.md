# `doc.go`

> 域：generation · 角色：包文档 · 迁移判断：收敛合并 · 代码量：约 3 行（非空）

## 1. 角色（承担什么）

只含包注释：本包是画布生成域，负责声明式协议执行、text/image/video/audio 上游调用与任务恢复/取消；并声明“本包不得 import internal/service”。

## 2. 业务逻辑（可验证的事实）

- 无独立业务规则；只有包职责声明（`doc.go:1-4`）。
- ❓ 注释写的职责（“上游调用与任务恢复”）在绿地已被拆分：上游调用归 `capability/provider`，任务恢复/排队归 `capability/task`；generation 只保留无状态规则（规格/参考/操作/冻结/轮询状态机）。

## 3. 连接（谁用它 / 它用什么）

- 无代码连接；经包级编译单元生效。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例：文件用“本包不得 import service”这种注释约束代替 import 图守卫；旧仓实际通过 `Host`/`deps` 回调反向接入 service 能力，禁止 import 名的意义有限。
- 可复用：明确的包职责声明值得保留，但应与真实边界一致。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/generation`（package doc，简述“无状态生成规则：能力匹配/参考/操作/冻结/轮询”）；不迁旧职责描述。
- 最小测试：无；由包注释与 `go doc` 可读性检查。

## 6. 证据

- `backend/internal/generation/doc.go:1-4` — 包注释。
