# 造境线上源码整理记录

本次将 2026 年 11 月 30 日核对的线上发布源码整理到 `codex/zaojing-online-source-20261130`，供 `Chen-Dong-Yue123/open-ai-canvas4AI` 审阅。

## 版本对应

| 单元 | 核对到的线上镜像 |
| --- | --- |
| Web | `yingce/world-model-web:provider-balances-20261130` |
| Backend | `yingce/world-model-backend:provider-balances-20261130` |
| Agent | `yingce/world-model-agent:studio-assistant-20261126` |
| Docs | `yingce/world-model-docs:v1.8.3-64bf5a05b-zaojing-docs` |

线上后端与 Web 发布记录的源码标识为 `869b296a79db6f7c137052dabeb178d262836a40+provider-balances-20261130`，数据库主账本版本为 129，独立素材账本版本为 4。

候选分支从 `869b296a79db6f7c137052dabeb178d262836a40` 出发。该提交在 `c513737938b216bd903d92b6467ea9ea2abf45ce` 上增加自定义充值。目标仓库核对时的 `main` 为 `422232409e1f30eb45e213c20c8a02d4c2efee67`，位于候选分支历史中。

## 源码恢复

依次合入服务器发布目录保留的 `Studio-UI-source-changes.zip`、`Studio-loading-source.zip`、`Studio-mascot-source.zip`、`Studio-token-source.zip`、`Studio-provider-balances-source.zip` 中的产品源码及资源。

恢复内容覆盖 Studio 创作首页、画布 Agent 界面、加载页、吉祥物、平台 Token 展示和后台上游余额监控。保留充值提交的金额输入、服务端校验及支付订单逻辑，补齐余额页面的前端路由、后台导航和 Nginx 白名单。

同步运行中的 `AGENTS.md`、`SOUL.md` 和 `TOOLS.md` 到 `agent/harness/`。前端品牌使用“造境studio”，文档站使用“造境文档”。站点外观、渠道配置和插件安装等生产状态仍通过相应配置与管理入口维护。

本次采用生产 schema 129 的已发布内容。Agent continuation 与 schema 130 的本地开发工作独立保留。

## 已取得的验证结果

- 前端类型检查与完整构建通过。
- 自定义充值、Token 展示、吉祥物和工作区加载的 6 个专项文件共 24 项测试通过。
- Agent 测试通过 205 项，跳过 1 项。
- 统一检查中的 Go 格式、vet、工具合同和 OpenAPI 路由合同通过，余额与自定义充值相关后端测试通过。
- 文档类型、元数据与部署配置检查通过。

## 待解决的验证问题

统一推送前检查共选中 26 项，其中 14 项成功、11 项失败、1 项因前置任务失败而阻断。

检查发现既存架构守卫违规、Windows 下密钥文件权限测试失败，以及 Agent SDK 跨进程测试中的 SQLite 锁冲突。本机 lint 工具与 Go 导出数据版本不兼容，Docker daemon 未运行，相关容器检查失败。文档构建还受到共享依赖目录越过 Turbopack 工作区边界的限制。

前端完整测试的普通集合通过 3559 项、失败 18 项、跳过 7 项，另有 1 个测试间错误。失败涉及品牌与样式断言、模型价格展示、用户 scope 错误提示和超时。跨目标分支的格式检查还报告预演、素材及页面文件存在格式问题。浏览器 E2E 因前置测试失败而阻断。

本次前端构建已完成，重建站点与线上界面的浏览器逐项对照仍待执行。真实微信支付流程也待验收。完整检查日志和 `result-local.json` 保留在本地 `.local/cache/verify/`。仓库推送规则要求选中的检查通过，当前结果尚未满足推送条件。
