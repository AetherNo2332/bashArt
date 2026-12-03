# Replay 移植验收报告

## 当前状态

移植实现与本轮约定的 VM3 隔离验收已通过：统一门禁26项、完整Replay正式Compose/双Worker路径、真实浏览器14项及独立正式smoke均通过。结果针对当前工作树，提交后仍需按推送门禁重新检查。
上述结果为移植实施阶段的工作树验收。2026-12-03 用户随后授权推送 PR，实现已提交，正在补齐内部版本与最终干净提交的正式推送门禁；这不代表合并或生产部署。固定来源和逐文件处置见同目录执行记录与 disposition 附件。

## 环境与证据口径

- 工作区：`D:\open-ai-canvas\.worktrees\gitee-replay-integration`，分支 `codex/gitee-replay-integration`。
- 基线：PR161 `4291b577e7aaed266565882b6ace58775ca6f344` 加节点选模闭环及128000字节预算。
- 来源：Gitee `69d2bfa61a48cfa014fc18d323c59ffdbc2ee8e4`，没有用来源历史测试替代本轮验证。
- 执行：KVM guest `canvas-vm3`，独立目录 `/home/ubuntu/replay-integration-20261203`。
- 本机只编辑、静态阅读、Git、归档和传输；运行测试、构建、格式化及浏览器均在 VM3。
- 独立 PostgreSQL17、Redis7.4；本轮随机 Compose 烟测项目由脚本精确清理，原业务实例未切换。
- Go1.25、Node22.19.0、Bun1.3.9；ffmpeg/ffprobe7.0.2；Chromium headless。
- 原始失败日志保留。round71的四个app分片因ffprobe4.4不支持stream_side_data失败，以round76完整重跑结果替换；不修改原失败报告。

## 已完成核对

| 出口 | 结果 | 证据 |
| --- | --- | --- |
| 原399项逐文件裁决 | 139保留本地、160合并适配、74来源一致、10移除运行实现、16保留缺席；无未消费候选 | `2026-12-03-gitee-replay-disposition.md/.csv` |
| 统一门禁 | requireCompleteResults按原计划核对26/26；round94刷新Web、round96刷新smoke及脚本、round98刷新最终文档，其余采用未变更源码的已通过项，逐项记录来源；原失败不修改 | `.local/replay-logs/final-verification-round99.json` |
| 最新后端 | 7654项通过，0失败，12项明确跳过 | `.local/replay-logs/final-go-round80.jsonl` 与 summary |
| 强制依赖测试 | 18项全部实际run/pass，没有skip | `check-dependency-tests.py` 对最终Go JSONL检查 |
| 真实旧库升级与回退 | v113→v114、拒绝旧程序混跑、备份恢复后旧程序校验及历史比对7项通过 | `.local/replay-logs/migration-rollback-round73.json/.log` |
| 双Worker同画布 | 两容器真实租约；异字段都保留，同字段stale拒绝，最终完整路径复验通过 | `.local/replay-logs/replay-final-round95.json` |
| 页面基础与CLI | 最小API画布打开保存刷新；CLI实际提交、回执、历史和跨画布隔离通过 | `replay-final-round95-browser/browser-report.json` |
| 问询与逐项审批 | 问询刷新、结构化回答经真实队列与Worker完成续轮；批准前零写、逐项允许/跳过刷新恢复、仅允许项落库；浏览器14项通过，无uncaught error | `replay-final-round95-browser/browser-report.json` 及问询/审批截图 |
| 流式验收模型 | 页面根据服务端要求过滤非流式模型；隔离夹具补SSE，工具调用、文本和usage端点测试通过 | `.local/replay-logs/stub-sse-round78.log` |
| Worker与Web | Worker220/220；最新Web分组61+4+3731=3796通过，7跳过、0失败；类型、格式及lint通过，最新生产构建经正式Compose成功 | `agent-check.log`、`final-web-round94/result-final-web.json`、`replay-final-round95.json` |
| Chrome预演台 | 最新78项全部通过 | `.local/replay-logs/final-web-round94/web-e2e.log` |
| 正式部署与恢复smoke | 默认非流式模型正式smoke与流式Replay两条入口均通过；媒体新版本采用、Worker重建报价恢复、停用拒绝、重复恢复无重复任务/订单 | `final-smoke-round96/result-final-smoke.json`、`final-smoke-round96/report.json`、`replay-final-round95.json` |

收尾回归定位并修复两项真实产品缺陷：

- 云端同步直接写入API精简画布，绕过store的规范化；四个同步入口统一补齐缺省编辑器集合、畸形集合继续拒绝。提交准备错误现在可见，失败保留输入，恢复后可重试。round86反例失败，round88相关91项通过。
- 云端目录或运行恢复把默认技能混入用户选择，导致回答已入队但被安装权限检查拒绝。两入口仅从 `source=user` 恢复用户选择，默认技能继续由后端冻结；round91两反例失败，round92控制器25项通过。

round93已确认真实页面POST回答成功、问询标记清除、产生新运行；单驻留快捷诊断被另一张待审批卡占用，续轮等待容量。最终使用未放宽断言的正式Replay路径起双Worker，round95全链通过：41项部署/运行检查、14项真实浏览器检查。独立默认模型smoke round96也通过。临时React私有状态诊断已移除，保留HTTP及表单事件证据，原失败报告保留。

## 明确跳过及未覆盖

最终Go JSONL含12项skip，逐项名称及原因以 `final-go-round80-summary.json` 和原始JSONL为准：

- GPUStack压缩、DDCat付费图片、知识库live同步没有提供专用凭据或显式开启。
- 对象存储公网素材分支没有配置对象存储密钥。
- 节点producer验收两项及跨端资源身份runner没有设置专用环境。
- shortplay性能测量未开启；进程helper只在子进程运行；Linux外来二进制已有同平台替代断言。
- 旧多图配对用例已由单图合同替代；Profile只读工具跨表检查仍是源码明确TODO。

这些skip不包括18项强制PG/Redis依赖测试。当前没有真实付费模型、GPU推理、跨实例撤权传播或生产升级结论。

## 发布与回滚

v114保留历史表、migration checksum及mutation JSON/hash，但旧程序拒绝schema高版本。
回退必须停止新版本写入并恢复升级前备份，不能仅换回旧镜像。真实备份恢复演练已通过，生产仍需独立授权及备份计划。
本地保留本轮证据。后续按用户明确的推送 PR 授权完成版本提交、正式门禁和 PR 创建；合并与生产部署不在本次授权范围内。
