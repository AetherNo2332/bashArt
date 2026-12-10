# PR #9 Step 18：最终组合根与验收

起点为 `51b98a9aba60af9221dde4731e90fc56b663e5a8`，沿用原工作树，禁止 push。本文件记录施工事实；退出条件必须由最终提交在 VM3 的实际结果确认。

## 目标与责任

- 删除最后 34 个 cloud Agent app 实现以及 `service.go`、`service_exports.go`，生产文件清单由 36 收紧为 0。
- `internal/service` 保留直接 owner 别名，清除所有 app 依赖；handler Service 棘轮保持 0。
- 通用 Pi、上下文、预算、运行生命周期和恢复规则由 `internal/agent` 承担，业务授权及媒体投影由所属领域承担。通用 Agent 不导入业务域。
- `cmd/server/bootstrap` 负责真实宿主适配、仓储事务、配置及生命周期装配；HTTP 接线留在 server 主包。

## 装配与协议

生产入口和 handler 集成 fixture 共用 `bootstrap.Prepare`。该入口核对配置后的仓储与 dataDir，同一宿主可重复准备；缺失依赖拒绝执行。事务 factory 使用传入的事务仓储，不回退根仓储。

公开运行、事件、技能、审批与 canonical 边界使用强类型 DTO 或 Raw JSON；宿主保留唯一完整 checkpoint codec，局部视图只写其拥有字段。保留租约、revision CAS、计费与资源写入的事务关系，以及 sentinel 身份和 unwrap 链。

工具目录由 `bootstrap.ToolCatalog` 显式编译成不可变快照。离线 schema 导出不启动服务器、不打开仓储；HTTP 注入目录计数与工具名称，不依赖进程全局注册。

## 测试迁移

旧 app 测试迁至组合根测试包，保留断言。历史 fixture 中带有额外失败注入钩子的适配器保留并重命名，以免与生产适配器冲突；真实组合根与 handler 集成测试另行验证生产接线。Step 15 记录的裸构造 fixture 补齐实际领域准备，刻意构造缺失端口的测试保留原条件。

## 验收门禁

所有 Go 格式化、编译、vet 和测试仅在 VM3 隔离目录执行，包并发上限 4。不增加、迁移或放宽普通架构、协议 map、O3 和媒体边界额度。

最终本地提交后验证：改动文件 gofmt、architecture 与 check-architecture-baseline、跨版本基线、全仓 vet/build、handler/server/bootstrap/agent/canvas 与迁出核心域的业务回归。PostgreSQL、Redis、SIGTERM、真实 Provider 或浏览器验收按实际环境执行，未具备的外部条件明确登记，不能计为通过。

当前仍在集成，尚无 Step 18 最终提交或最终验收结论。
