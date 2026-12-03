# Gitee 与当前工作树：逐文件对照

静态快照：2026-12-02。本地 PR161 HEAD + 当前未提交节点选模闭环/128000 字节修改；Gitee 固定提交 `69d2bfa61a48cfa014fc18d323c59ffdbc2ee8e4`。
只统一 CRLF/LF 后比较内容；没有运行产品代码。排除比较报告自身与被 Git 忽略的缓存。行数为物理行数，不是架构守卫的运行结果。
“仅一侧有”只描述文件存在性，不能直接推断新增/删除功能；“双方均改”表示自共同祖先分别演进，也不等于文本冲突。业务结论见主报告同编号领域。

共 399 个差异文件；存在关系：{'同名内容不同': 274, '仅本地有': 56, '仅Gitee有': 69}；历史归因：{'本地侧改动': 188, '双方均改': 46, 'Gitee侧改动': 165}。

## 01 服务端读账本与新鲜度

| 序号 | 文件 | 存在关系 | 历史归因 | 本地未提交 | 本地/Gitee行数 |
| --- | --- | --- | --- | --- | --- |
| 40 | `backend/internal/app/agent_read_contract_test.go` | 同名内容不同 | Gitee侧改动 | 否 | 193/193 |
| 103 | `backend/internal/app/cloud_agent_director_preview.go` | 同名内容不同 | Gitee侧改动 | 否 | 171/169 |
| 104 | `backend/internal/app/cloud_agent_director_tool.go` | 同名内容不同 | Gitee侧改动 | 否 | 499/498 |
| 105 | `backend/internal/app/cloud_agent_director_tool_test.go` | 同名内容不同 | Gitee侧改动 | 否 | 946/953 |
| 116 | `backend/internal/app/cloud_agent_history_tools.go` | 同名内容不同 | Gitee侧改动 | 否 | 95/90 |
| 188 | `backend/internal/app/cloud_agent_read_cache.go` | 同名内容不同 | 本地侧改动 | 是 | 197/190 |
| 189 | `backend/internal/app/cloud_agent_read_ledger.go` | 仅Gitee有 | Gitee侧改动 | 否 | 0/456 |
| 190 | `backend/internal/app/cloud_agent_read_ledger_test.go` | 仅Gitee有 | Gitee侧改动 | 否 | 0/415 |
| 191 | `backend/internal/app/cloud_agent_read_set.go` | 仅Gitee有 | Gitee侧改动 | 否 | 0/558 |
| 192 | `backend/internal/app/cloud_agent_read_set_test.go` | 仅Gitee有 | Gitee侧改动 | 否 | 0/442 |
| 193 | `backend/internal/app/cloud_agent_read_tool.go` | 同名内容不同 | 双方均改 | 是 | 294/286 |
| 194 | `backend/internal/app/cloud_agent_read_views.go` | 同名内容不同 | 本地侧改动 | 是 | 95/92 |
| 208 | `backend/internal/app/cloud_agent_step_hash.go` | 同名内容不同 | Gitee侧改动 | 否 | 123/5 |
| 209 | `backend/internal/app/cloud_agent_step_hash_test.go` | 仅本地有 | Gitee侧改动 | 否 | 215/0 |
| 238 | `backend/internal/app/cloud_agent_write_policy.go` | 仅Gitee有 | Gitee侧改动 | 否 | 0/147 |

## 02 模型面去快照令牌

| 序号 | 文件 | 存在关系 | 历史归因 | 本地未提交 | 本地/Gitee行数 |
| --- | --- | --- | --- | --- | --- |
| 230 | `backend/internal/app/cloud_agent_tool_receipt.go` | 同名内容不同 | Gitee侧改动 | 否 | 349/627 |
| 231 | `backend/internal/app/cloud_agent_tool_result.go` | 同名内容不同 | Gitee侧改动 | 否 | 218/219 |

## 03 单引擎编排与执行恢复

| 序号 | 文件 | 存在关系 | 历史归因 | 本地未提交 | 本地/Gitee行数 |
| --- | --- | --- | --- | --- | --- |
| 72 | `backend/internal/app/cloud_agent_canvas_command_facade_adapter.go` | 仅Gitee有 | Gitee侧改动 | 否 | 0/501 |
| 75 | `backend/internal/app/cloud_agent_canvas_commandrun.go` | 仅Gitee有 | Gitee侧改动 | 否 | 0/231 |
| 85 | `backend/internal/app/cloud_agent_canvas_plan_state_test.go` | 仅Gitee有 | Gitee侧改动 | 否 | 0/86 |
| 89 | `backend/internal/app/cloud_agent_canvas_shell_bridge.go` | 仅Gitee有 | Gitee侧改动 | 否 | 0/153 |
| 255 | `backend/internal/canvascommand/execute/runner.go` | 仅Gitee有 | Gitee侧改动 | 否 | 0/243 |
| 256 | `backend/internal/canvascommand/execute/runner_test.go` | 仅Gitee有 | Gitee侧改动 | 否 | 0/142 |
| 257 | `backend/internal/canvascommand/facade/approval_test.go` | 仅Gitee有 | Gitee侧改动 | 否 | 0/203 |
| 258 | `backend/internal/canvascommand/facade/facade.go` | 仅Gitee有 | Gitee侧改动 | 否 | 0/364 |
| 259 | `backend/internal/canvascommand/facade/facade_test.go` | 仅Gitee有 | Gitee侧改动 | 否 | 0/190 |
| 260 | `backend/internal/canvascommand/gate/approval.go` | 仅Gitee有 | Gitee侧改动 | 否 | 0/105 |
| 261 | `backend/internal/canvascommand/gate/approval_test.go` | 仅Gitee有 | Gitee侧改动 | 否 | 0/60 |
| 262 | `backend/internal/canvascommand/gate/gate.go` | 仅Gitee有 | Gitee侧改动 | 否 | 0/98 |
| 263 | `backend/internal/canvascommand/gate/gate_test.go` | 仅Gitee有 | Gitee侧改动 | 否 | 0/103 |
| 264 | `backend/internal/canvascommand/plan/plan.go` | 仅Gitee有 | Gitee侧改动 | 否 | 0/168 |
| 265 | `backend/internal/canvascommand/plan/plan_test.go` | 仅Gitee有 | Gitee侧改动 | 否 | 0/65 |
| 266 | `backend/internal/canvascommand/ports.go` | 仅Gitee有 | Gitee侧改动 | 否 | 0/165 |

## 04 逐项审批与零写入接缝

| 序号 | 文件 | 存在关系 | 历史归因 | 本地未提交 | 本地/Gitee行数 |
| --- | --- | --- | --- | --- | --- |
| 58 | `backend/internal/app/cloud_agent_approval_preview.go` | 同名内容不同 | 双方均改 | 是 | 445/443 |
| 59 | `backend/internal/app/cloud_agent_approval_selection_edit_test.go` | 仅本地有 | 本地侧改动 | 否 | 378/0 |
| 82 | `backend/internal/app/cloud_agent_canvas_op_approval_test.go` | 仅Gitee有 | Gitee侧改动 | 否 | 0/93 |
| 198 | `backend/internal/app/cloud_agent_run_control.go` | 同名内容不同 | Gitee侧改动 | 否 | 263/325 |
| 237 | `backend/internal/app/cloud_agent_write_approval.go` | 同名内容不同 | 双方均改 | 是 | 277/284 |

## 05 Shell命令与字段读写

| 序号 | 文件 | 存在关系 | 历史归因 | 本地未提交 | 本地/Gitee行数 |
| --- | --- | --- | --- | --- | --- |
| 71 | `backend/internal/app/cloud_agent_canvas_command.go` | 同名内容不同 | 双方均改 | 是 | 421/483 |
| 73 | `backend/internal/app/cloud_agent_canvas_command_test.go` | 同名内容不同 | Gitee侧改动 | 否 | 471/527 |
| 74 | `backend/internal/app/cloud_agent_canvas_command_write.go` | 同名内容不同 | 双方均改 | 是 | 433/423 |
| 79 | `backend/internal/app/cloud_agent_canvas_field_write.go` | 同名内容不同 | 双方均改 | 是 | 598/692 |
| 83 | `backend/internal/app/cloud_agent_canvas_page.go` | 同名内容不同 | 本地侧改动 | 是 | 537/522 |
| 84 | `backend/internal/app/cloud_agent_canvas_path.go` | 同名内容不同 | 双方均改 | 是 | 555/542 |
| 86 | `backend/internal/app/cloud_agent_canvas_preset.go` | 仅Gitee有 | Gitee侧改动 | 否 | 0/209 |
| 88 | `backend/internal/app/cloud_agent_canvas_read.go` | 同名内容不同 | 双方均改 | 是 | 459/522 |
| 90 | `backend/internal/app/cloud_agent_canvas_u5_parity_test.go` | 仅Gitee有 | Gitee侧改动 | 否 | 0/133 |

## 06 字段文件投影与参数能力

| 序号 | 文件 | 存在关系 | 历史归因 | 本地未提交 | 本地/Gitee行数 |
| --- | --- | --- | --- | --- | --- |
| 55 | `backend/internal/app/canvas_video_node_capability.go` | 仅Gitee有 | Gitee侧改动 | 否 | 0/562 |
| 77 | `backend/internal/app/cloud_agent_canvas_field_codec.go` | 仅Gitee有 | Gitee侧改动 | 否 | 0/115 |
| 78 | `backend/internal/app/cloud_agent_canvas_field_index.go` | 仅Gitee有 | Gitee侧改动 | 否 | 0/426 |
| 87 | `backend/internal/app/cloud_agent_canvas_projected_write.go` | 仅Gitee有 | Gitee侧改动 | 否 | 0/91 |
| 156 | `backend/internal/app/cloud_agent_node_field_capability.go` | 仅Gitee有 | Gitee侧改动 | 否 | 0/123 |
| 157 | `backend/internal/app/cloud_agent_node_field_image.go` | 仅Gitee有 | Gitee侧改动 | 否 | 0/443 |
| 158 | `backend/internal/app/cloud_agent_node_field_projection.go` | 仅Gitee有 | Gitee侧改动 | 否 | 0/176 |
| 159 | `backend/internal/app/cloud_agent_node_field_support_extra.go` | 仅Gitee有 | Gitee侧改动 | 否 | 0/82 |
| 160 | `backend/internal/app/cloud_agent_node_field_write.go` | 仅Gitee有 | Gitee侧改动 | 否 | 0/115 |
| 254 | `backend/internal/canvas/references/declarations_compat.go` | 仅Gitee有 | Gitee侧改动 | 否 | 0/36 |

## 07 新建节点回执

| 序号 | 文件 | 存在关系 | 历史归因 | 本地未提交 | 本地/Gitee行数 |
| --- | --- | --- | --- | --- | --- |
| 80 | `backend/internal/app/cloud_agent_canvas_new_receipt.go` | 仅Gitee有 | Gitee侧改动 | 否 | 0/94 |
| 81 | `backend/internal/app/cloud_agent_canvas_new_receipt_test.go` | 仅Gitee有 | Gitee侧改动 | 否 | 0/193 |

## 08 行表Agent入口退役

| 序号 | 文件 | 存在关系 | 历史归因 | 本地未提交 | 本地/Gitee行数 |
| --- | --- | --- | --- | --- | --- |
| 196 | `backend/internal/app/cloud_agent_row_table_retirement_test.go` | 仅Gitee有 | Gitee侧改动 | 否 | 0/96 |
| 251 | `backend/internal/canvas/capability/builtin.go` | 同名内容不同 | Gitee侧改动 | 否 | 221/229 |

## 09 子代理退役与历史兼容

| 序号 | 文件 | 存在关系 | 历史归因 | 本地未提交 | 本地/Gitee行数 |
| --- | --- | --- | --- | --- | --- |
| 44 | `backend/internal/app/agent_subagent.go` | 仅本地有 | Gitee侧改动 | 否 | 157/0 |
| 45 | `backend/internal/app/agent_subagent_lifecycle_test.go` | 仅本地有 | Gitee侧改动 | 否 | 364/0 |
| 46 | `backend/internal/app/agent_subagent_runtime.go` | 仅本地有 | Gitee侧改动 | 否 | 491/0 |
| 47 | `backend/internal/app/agent_subagent_runtime_test.go` | 仅本地有 | Gitee侧改动 | 否 | 39/0 |
| 48 | `backend/internal/app/agent_subagent_test.go` | 仅本地有 | Gitee侧改动 | 否 | 39/0 |
| 49 | `backend/internal/app/agent_subagent_write.go` | 仅本地有 | Gitee侧改动 | 否 | 217/0 |
| 221 | `backend/internal/app/cloud_agent_subagent_write_test.go` | 仅本地有 | Gitee侧改动 | 否 | 381/0 |
| 269 | `backend/internal/database/migrations_subagent_write.go` | 仅本地有 | Gitee侧改动 | 否 | 37/0 |
| 270 | `backend/internal/database/migrations_subagent_write_test.go` | 仅本地有 | Gitee侧改动 | 否 | 94/0 |
| 284 | `backend/internal/model/agent_subagent.go` | 仅本地有 | Gitee侧改动 | 否 | 54/0 |
| 303 | `backend/internal/repository/agent_subagent.go` | 仅本地有 | Gitee侧改动 | 否 | 226/0 |

## 10 扁平会话与既有会话系统

| 序号 | 文件 | 存在关系 | 历史归因 | 本地未提交 | 本地/Gitee行数 |
| --- | --- | --- | --- | --- | --- |
| 100 | `backend/internal/app/cloud_agent_conversation.go` | 仅Gitee有 | Gitee侧改动 | 否 | 0/753 |
| 101 | `backend/internal/app/cloud_agent_conversations.go` | 同名内容不同 | Gitee侧改动 | 否 | 233/233 |
| 102 | `backend/internal/app/cloud_agent_conversations_test.go` | 同名内容不同 | Gitee侧改动 | 否 | 209/204 |
| 306 | `backend/internal/repository/cloud_agent_conversations.go` | 同名内容不同 | Gitee侧改动 | 否 | 136/135 |
| 357 | `web/src/lib/agent/conversation-events.ts` | 同名内容不同 | Gitee侧改动 | 否 | 388/388 |
| 366 | `web/src/pages/create/creation-conversations.ts` | 同名内容不同 | 本地侧改动 | 否 | 273/259 |
| 383 | `web/src/services/cloud-agent-conversations.ts` | 同名内容不同 | Gitee侧改动 | 否 | 194/194 |

## 11 预执行与技能配方

| 序号 | 文件 | 存在关系 | 历史归因 | 本地未提交 | 本地/Gitee行数 |
| --- | --- | --- | --- | --- | --- |
| 183 | `backend/internal/app/cloud_agent_prewarm.go` | 仅Gitee有 | Gitee侧改动 | 否 | 0/697 |
| 184 | `backend/internal/app/cloud_agent_prewarm_failure.go` | 仅Gitee有 | Gitee侧改动 | 否 | 0/138 |
| 185 | `backend/internal/app/cloud_agent_prewarm_program.go` | 仅Gitee有 | Gitee侧改动 | 否 | 0/410 |
| 186 | `backend/internal/app/cloud_agent_prewarm_support.go` | 仅Gitee有 | Gitee侧改动 | 否 | 0/18 |
| 206 | `backend/internal/app/cloud_agent_skill_preset.go` | 仅Gitee有 | Gitee侧改动 | 否 | 0/881 |

## 12 结构化问询

| 序号 | 文件 | 存在关系 | 历史归因 | 本地未提交 | 本地/Gitee行数 |
| --- | --- | --- | --- | --- | --- |
| 60 | `backend/internal/app/cloud_agent_ask_user_form_test.go` | 仅Gitee有 | Gitee侧改动 | 否 | 0/110 |
| 177 | `backend/internal/app/cloud_agent_plan.go` | 同名内容不同 | Gitee侧改动 | 否 | 197/396 |
| 178 | `backend/internal/app/cloud_agent_plan_test.go` | 同名内容不同 | Gitee侧改动 | 否 | 138/138 |

## 13 诊断头部脱敏

| 序号 | 文件 | 存在关系 | 历史归因 | 本地未提交 | 本地/Gitee行数 |
| --- | --- | --- | --- | --- | --- |
| 239 | `backend/internal/app/diagnostics_headers.go` | 同名内容不同 | Gitee侧改动 | 否 | 37/72 |
| 240 | `backend/internal/app/diagnostics_redaction_test.go` | 仅Gitee有 | Gitee侧改动 | 否 | 0/148 |

## 14 调试终端

| 序号 | 文件 | 存在关系 | 历史归因 | 本地未提交 | 本地/Gitee行数 |
| --- | --- | --- | --- | --- | --- |
| 68 | `backend/internal/app/cloud_agent_canvas_cli.go` | 仅Gitee有 | Gitee侧改动 | 否 | 0/248 |
| 69 | `backend/internal/app/cloud_agent_canvas_cli_test.go` | 仅Gitee有 | Gitee侧改动 | 否 | 0/183 |
| 70 | `backend/internal/app/cloud_agent_canvas_cli_tool.go` | 仅Gitee有 | Gitee侧改动 | 否 | 0/196 |
| 273 | `backend/internal/handler/agent_cli.go` | 仅Gitee有 | Gitee侧改动 | 否 | 0/48 |
| 347 | `web/src/components/canvas/canvas-cli-terminal-panel.css` | 仅Gitee有 | Gitee侧改动 | 否 | 0/159 |
| 348 | `web/src/components/canvas/canvas-cli-terminal-panel.tsx` | 仅Gitee有 | Gitee侧改动 | 否 | 0/151 |
| 355 | `web/src/layouts/user-layout.tsx` | 同名内容不同 | Gitee侧改动 | 否 | 95/101 |
| 389 | `web/src/stores/use-cli-terminal-store.ts` | 仅Gitee有 | Gitee侧改动 | 否 | 0/89 |

## 15 两态权限、Profile与工具注册

| 序号 | 文件 | 存在关系 | 历史归因 | 本地未提交 | 本地/Gitee行数 |
| --- | --- | --- | --- | --- | --- |
| 21 | `backend/internal/agentprofiles/agentprofiles_test.go` | 同名内容不同 | Gitee侧改动 | 否 | 290/290 |
| 22 | `backend/internal/agentprofiles/fragments/core-runtime.md` | 同名内容不同 | Gitee侧改动 | 否 | 10/10 |
| 23 | `backend/internal/agentprofiles/profiles/canvas.default.yaml` | 同名内容不同 | Gitee侧改动 | 否 | 135/126 |
| 24 | `backend/internal/agentprofiles/profiles/drama.analysis.yaml` | 同名内容不同 | Gitee侧改动 | 否 | 96/93 |
| 25 | `backend/internal/agentprofiles/profiles/platform.default.yaml` | 同名内容不同 | Gitee侧改动 | 否 | 90/87 |
| 26 | `backend/internal/agentprofiles/validate.go` | 同名内容不同 | Gitee侧改动 | 否 | 295/294 |
| 28 | `backend/internal/app/agent_capabilities_view.go` | 同名内容不同 | Gitee侧改动 | 否 | 419/393 |
| 31 | `backend/internal/app/agent_definition_registry.go` | 同名内容不同 | Gitee侧改动 | 否 | 176/176 |
| 50 | `backend/internal/app/agent_tool_catalog.go` | 同名内容不同 | 双方均改 | 否 | 151/139 |
| 51 | `backend/internal/app/agent_tool_registry.go` | 同名内容不同 | Gitee侧改动 | 否 | 306/314 |
| 167 | `backend/internal/app/cloud_agent_permission.go` | 同名内容不同 | Gitee侧改动 | 否 | 185/176 |
| 168 | `backend/internal/app/cloud_agent_permission_test.go` | 同名内容不同 | 双方均改 | 否 | 418/436 |
| 276 | `backend/internal/handler/agent_scope_features.go` | 同名内容不同 | Gitee侧改动 | 否 | 110/100 |
| 301 | `backend/internal/repository/agent_profile.go` | 仅Gitee有 | 本地侧改动 | 否 | 0/48 |
| 359 | `web/src/lib/canvas/agent-permission-switch.test.ts` | 同名内容不同 | Gitee侧改动 | 否 | 59/59 |
| 360 | `web/src/lib/canvas/agent-permission-switch.ts` | 同名内容不同 | Gitee侧改动 | 否 | 47/47 |
| 376 | `web/src/sdk/agent/contract.ts` | 同名内容不同 | Gitee侧改动 | 否 | 288/288 |
| 377 | `web/src/services/agent/adapters/drama.ts` | 同名内容不同 | Gitee侧改动 | 否 | 25/25 |
| 378 | `web/src/services/agent/adapters/platform.ts` | 同名内容不同 | Gitee侧改动 | 否 | 20/20 |

## 16 工具Schema、Prompt与生成制品

| 序号 | 文件 | 存在关系 | 历史归因 | 本地未提交 | 本地/Gitee行数 |
| --- | --- | --- | --- | --- | --- |
| 3 | `agent/harness/MEDIA_POLICY.md` | 同名内容不同 | 本地侧改动 | 是 | 15/13 |
| 5 | `agent/harness/SOURCE.json` | 同名内容不同 | 本地侧改动 | 是 | 23/23 |
| 7 | `agent/harness/TOOL_DESCRIPTIONS.md` | 同名内容不同 | 双方均改 | 是 | 430/424 |
| 8 | `agent/harness/TOOL_SCHEMA.json` | 同名内容不同 | 双方均改 | 是 | 4809/4769 |
| 15 | `agent/test/tool-contracts.test.ts` | 同名内容不同 | 双方均改 | 否 | 131/131 |
| 17 | `backend/builtin/canvas-tools-guide/SKILL.md` | 同名内容不同 | 双方均改 | 否 | 56/56 |
| 18 | `backend/builtin/previs-world-guide/SKILL.md` | 同名内容不同 | Gitee侧改动 | 否 | 51/51 |
| 27 | `backend/internal/app/agent-tool-descriptions.md` | 同名内容不同 | 双方均改 | 是 | 430/426 |
| 65 | `backend/internal/app/cloud_agent_batch_tool_compile.go` | 同名内容不同 | 双方均改 | 否 | 56/53 |
| 179 | `backend/internal/app/cloud_agent_policy.go` | 同名内容不同 | 双方均改 | 否 | 225/256 |
| 226 | `backend/internal/app/cloud_agent_tool_compile.go` | 同名内容不同 | 双方均改 | 否 | 339/339 |
| 288 | `backend/internal/prompts/agent-general-policy.md` | 同名内容不同 | Gitee侧改动 | 否 | 53/53 |
| 289 | `backend/internal/prompts/agent-media-policy.md` | 同名内容不同 | 本地侧改动 | 是 | 20/18 |
| 290 | `backend/internal/prompts/agent-system-policy.md` | 同名内容不同 | 双方均改 | 否 | 109/108 |
| 291 | `backend/internal/prompts/agent_policy_test.go` | 同名内容不同 | 双方均改 | 是 | 160/160 |
| 311 | `docs/content/docs/backend/agent-tools.mdx` | 同名内容不同 | 双方均改 | 否 | 55/49 |

## 17 运行创建与跨功能接线

| 序号 | 文件 | 存在关系 | 历史归因 | 本地未提交 | 本地/Gitee行数 |
| --- | --- | --- | --- | --- | --- |
| 56 | `backend/internal/app/cloud_agent.go` | 同名内容不同 | Gitee侧改动 | 否 | 599/619 |
| 67 | `backend/internal/app/cloud_agent_business.go` | 同名内容不同 | Gitee侧改动 | 否 | 72/71 |
| 195 | `backend/internal/app/cloud_agent_request_validate.go` | 同名内容不同 | Gitee侧改动 | 否 | 159/156 |
| 199 | `backend/internal/app/cloud_agent_run_create.go` | 同名内容不同 | 双方均改 | 否 | 572/561 |
| 200 | `backend/internal/app/cloud_agent_run_output.go` | 同名内容不同 | 本地侧改动 | 否 | 217/217 |
| 201 | `backend/internal/app/cloud_agent_runtime.go` | 同名内容不同 | 双方均改 | 否 | 559/567 |
| 202 | `backend/internal/app/cloud_agent_runtime_validate.go` | 同名内容不同 | 本地侧改动 | 否 | 363/386 |
| 285 | `backend/internal/model/cloud_agent.go` | 同名内容不同 | Gitee侧改动 | 否 | 106/105 |

## 18 前端面板、设置与复用

| 序号 | 文件 | 存在关系 | 历史归因 | 本地未提交 | 本地/Gitee行数 |
| --- | --- | --- | --- | --- | --- |
| 340 | `web/src/components/agent/agent-panel-controls.tsx` | 同名内容不同 | 双方均改 | 否 | 415/404 |
| 341 | `web/src/components/agent/agent-panel.tsx` | 同名内容不同 | 双方均改 | 否 | 1176/1244 |
| 343 | `web/src/components/canvas/agent/canvas-agent-adapter.tsx` | 同名内容不同 | 双方均改 | 否 | 263/262 |
| 346 | `web/src/components/canvas/canvas-agent-workspace-settings.tsx` | 同名内容不同 | 本地侧改动 | 否 | 120/120 |
| 349 | `web/src/i18n/messages/areas/canvasA/de-DE.ts` | 同名内容不同 | Gitee侧改动 | 否 | 729/734 |
| 350 | `web/src/i18n/messages/areas/canvasA/en-US.ts` | 同名内容不同 | Gitee侧改动 | 否 | 729/734 |
| 351 | `web/src/i18n/messages/areas/canvasA/fr-FR.ts` | 同名内容不同 | Gitee侧改动 | 否 | 729/734 |
| 352 | `web/src/i18n/messages/areas/canvasA/ja-JP.ts` | 同名内容不同 | Gitee侧改动 | 否 | 729/734 |
| 353 | `web/src/i18n/messages/areas/canvasA/ko-KR.ts` | 同名内容不同 | Gitee侧改动 | 否 | 729/734 |
| 354 | `web/src/i18n/messages/areas/canvasA/zh-CN.ts` | 同名内容不同 | Gitee侧改动 | 否 | 728/733 |
| 392 | `web/test/agent-panel-presentation.test.tsx` | 同名内容不同 | 本地侧改动 | 否 | 129/114 |
| 394 | `web/test/agent-workspace-settings.test.tsx` | 同名内容不同 | 本地侧改动 | 否 | 46/46 |

## 20 模型查询、选模、报价与恢复

| 序号 | 文件 | 存在关系 | 历史归因 | 本地未提交 | 本地/Gitee行数 |
| --- | --- | --- | --- | --- | --- |
| 62 | `backend/internal/app/cloud_agent_audio_reservation_test.go` | 仅本地有 | 本地侧改动 | 否 | 201/0 |
| 118 | `backend/internal/app/cloud_agent_internal_selection.go` | 仅本地有 | 本地侧改动 | 否 | 116/0 |
| 119 | `backend/internal/app/cloud_agent_internal_selection_test.go` | 仅本地有 | 本地侧改动 | 否 | 285/0 |
| 134 | `backend/internal/app/cloud_agent_media_preparation.go` | 仅本地有 | 本地侧改动 | 否 | 207/0 |
| 139 | `backend/internal/app/cloud_agent_model_catalog_view.go` | 仅本地有 | 本地侧改动 | 否 | 346/0 |
| 140 | `backend/internal/app/cloud_agent_model_intent.go` | 同名内容不同 | 本地侧改动 | 否 | 240/118 |
| 142 | `backend/internal/app/cloud_agent_model_query.go` | 仅本地有 | 本地侧改动 | 否 | 336/0 |
| 143 | `backend/internal/app/cloud_agent_model_query_active_limit_test.go` | 仅本地有 | 本地侧改动 | 否 | 158/0 |
| 144 | `backend/internal/app/cloud_agent_model_query_billing_roundtrip_test.go` | 仅本地有 | 本地侧改动 | 否 | 149/0 |
| 145 | `backend/internal/app/cloud_agent_model_query_contract_test.go` | 仅本地有 | 本地侧改动 | 否 | 1114/0 |
| 146 | `backend/internal/app/cloud_agent_model_query_revocation_matrix_test.go` | 仅本地有 | 本地侧改动 | 否 | 226/0 |
| 147 | `backend/internal/app/cloud_agent_model_query_revocation_test.go` | 仅本地有 | 本地侧改动 | 否 | 96/0 |
| 148 | `backend/internal/app/cloud_agent_model_selection.go` | 同名内容不同 | 本地侧改动 | 否 | 265/226 |
| 149 | `backend/internal/app/cloud_agent_model_selection_boundary_test.go` | 仅本地有 | 本地侧改动 | 否 | 100/0 |
| 150 | `backend/internal/app/cloud_agent_model_selection_compaction_test.go` | 仅本地有 | 本地侧改动 | 否 | 154/0 |
| 151 | `backend/internal/app/cloud_agent_model_selection_recovery_test.go` | 仅本地有 | 本地侧改动 | 否 | 324/0 |
| 152 | `backend/internal/app/cloud_agent_model_selection_test.go` | 同名内容不同 | 本地侧改动 | 否 | 235/209 |
| 153 | `backend/internal/app/cloud_agent_model_selection_token.go` | 同名内容不同 | 本地侧改动 | 是 | 159/91 |
| 154 | `backend/internal/app/cloud_agent_model_selection_token_test.go` | 同名内容不同 | 本地侧改动 | 否 | 234/144 |
| 161 | `backend/internal/app/cloud_agent_node_model.go` | 仅本地有 | 本地侧改动 | 是 | 163/0 |
| 162 | `backend/internal/app/cloud_agent_node_model_contract_test.go` | 仅本地有 | 本地侧改动 | 是 | 154/0 |
| 163 | `backend/internal/app/cloud_agent_node_model_preview.go` | 仅本地有 | 本地侧改动 | 是 | 60/0 |
| 164 | `backend/internal/app/cloud_agent_node_model_read.go` | 仅本地有 | 本地侧改动 | 是 | 129/0 |
| 165 | `backend/internal/app/cloud_agent_node_model_test.go` | 仅本地有 | 本地侧改动 | 是 | 424/0 |
| 181 | `backend/internal/app/cloud_agent_prepared_media.go` | 同名内容不同 | 本地侧改动 | 否 | 293/290 |
| 205 | `backend/internal/app/cloud_agent_selection_access.go` | 仅本地有 | 本地侧改动 | 是 | 38/0 |
| 207 | `backend/internal/app/cloud_agent_split_model_selection_test.go` | 同名内容不同 | 本地侧改动 | 否 | 190/184 |
| 214 | `backend/internal/app/cloud_agent_storyboard_models.go` | 同名内容不同 | 本地侧改动 | 否 | 199/84 |
| 217 | `backend/internal/app/cloud_agent_storyboard_reservation_test.go` | 仅本地有 | 本地侧改动 | 否 | 238/0 |
| 242 | `backend/internal/app/logical_model_quote.go` | 同名内容不同 | 本地侧改动 | 否 | 277/232 |
| 243 | `backend/internal/app/model_catalog.go` | 同名内容不同 | 本地侧改动 | 否 | 452/444 |
| 249 | `backend/internal/app/testdata/model-selection-v1-tools.json` | 仅本地有 | 本地侧改动 | 否 | 323/0 |
| 252 | `backend/internal/canvas/capability/generation_model_guard_test.go` | 仅本地有 | 本地侧改动 | 是 | 33/0 |
| 362 | `web/src/lib/model-selection.ts` | 同名内容不同 | 本地侧改动 | 否 | 481/481 |

## 21 工具目录128000字节预算

| 序号 | 文件 | 存在关系 | 历史归因 | 本地未提交 | 本地/Gitee行数 |
| --- | --- | --- | --- | --- | --- |
| 91 | `backend/internal/app/cloud_agent_capability_budget.go` | 同名内容不同 | 本地侧改动 | 是 | 99/99 |
| 92 | `backend/internal/app/cloud_agent_capability_budget_test.go` | 同名内容不同 | 双方均改 | 是 | 291/291 |
| 106 | `backend/internal/app/cloud_agent_directory_boundary_test.go` | 仅本地有 | 本地侧改动 | 是 | 44/0 |

## 22 媒体、分镜与生成合同

| 序号 | 文件 | 存在关系 | 历史归因 | 本地未提交 | 本地/Gitee行数 |
| --- | --- | --- | --- | --- | --- |
| 32 | `backend/internal/app/agent_generation_continuation_restart_test.go` | 同名内容不同 | 本地侧改动 | 否 | 110/110 |
| 33 | `backend/internal/app/agent_generation_continuation_review_test.go` | 同名内容不同 | 本地侧改动 | 否 | 575/575 |
| 34 | `backend/internal/app/agent_generation_continuation_test.go` | 同名内容不同 | 本地侧改动 | 否 | 127/124 |
| 61 | `backend/internal/app/cloud_agent_asset_binding.go` | 同名内容不同 | Gitee侧改动 | 否 | 230/231 |
| 93 | `backend/internal/app/cloud_agent_character_create.go` | 同名内容不同 | Gitee侧改动 | 否 | 314/314 |
| 94 | `backend/internal/app/cloud_agent_character_test.go` | 同名内容不同 | 本地侧改动 | 否 | 246/246 |
| 108 | `backend/internal/app/cloud_agent_drawing.go` | 同名内容不同 | Gitee侧改动 | 否 | 337/338 |
| 112 | `backend/internal/app/cloud_agent_generation_batch_test.go` | 同名内容不同 | 本地侧改动 | 否 | 157/157 |
| 113 | `backend/internal/app/cloud_agent_generation_prompt_contract_test.go` | 同名内容不同 | 本地侧改动 | 否 | 118/118 |
| 114 | `backend/internal/app/cloud_agent_generations_test.go` | 同名内容不同 | 本地侧改动 | 否 | 138/138 |
| 123 | `backend/internal/app/cloud_agent_media.go` | 同名内容不同 | 双方均改 | 否 | 694/877 |
| 124 | `backend/internal/app/cloud_agent_media_approval.go` | 同名内容不同 | 本地侧改动 | 否 | 384/347 |
| 125 | `backend/internal/app/cloud_agent_media_batch.go` | 同名内容不同 | 本地侧改动 | 否 | 419/416 |
| 126 | `backend/internal/app/cloud_agent_media_batch_approval.go` | 同名内容不同 | 本地侧改动 | 否 | 259/259 |
| 127 | `backend/internal/app/cloud_agent_media_batch_control.go` | 同名内容不同 | Gitee侧改动 | 否 | 272/272 |
| 128 | `backend/internal/app/cloud_agent_media_batch_control_test.go` | 同名内容不同 | 本地侧改动 | 否 | 114/108 |
| 129 | `backend/internal/app/cloud_agent_media_batch_runner.go` | 同名内容不同 | 本地侧改动 | 否 | 227/222 |
| 130 | `backend/internal/app/cloud_agent_media_batch_submission.go` | 同名内容不同 | 本地侧改动 | 否 | 213/213 |
| 131 | `backend/internal/app/cloud_agent_media_batch_test.go` | 同名内容不同 | 本地侧改动 | 否 | 586/571 |
| 132 | `backend/internal/app/cloud_agent_media_catalog.go` | 同名内容不同 | 本地侧改动 | 否 | 41/80 |
| 135 | `backend/internal/app/cloud_agent_media_test.go` | 同名内容不同 | 双方均改 | 是 | 1054/1032 |
| 136 | `backend/internal/app/cloud_agent_media_versions_test.go` | 同名内容不同 | 本地侧改动 | 否 | 216/216 |
| 137 | `backend/internal/app/cloud_agent_media_writeback_test.go` | 同名内容不同 | 本地侧改动 | 否 | 266/266 |
| 210 | `backend/internal/app/cloud_agent_storyboard.go` | 同名内容不同 | Gitee侧改动 | 否 | 595/596 |
| 211 | `backend/internal/app/cloud_agent_storyboard_contract.go` | 同名内容不同 | 双方均改 | 否 | 113/115 |
| 212 | `backend/internal/app/cloud_agent_storyboard_generation.go` | 同名内容不同 | 本地侧改动 | 否 | 420/417 |
| 213 | `backend/internal/app/cloud_agent_storyboard_generation_test.go` | 同名内容不同 | 本地侧改动 | 否 | 205/202 |
| 215 | `backend/internal/app/cloud_agent_storyboard_plot_test.go` | 同名内容不同 | 本地侧改动 | 否 | 94/94 |
| 216 | `backend/internal/app/cloud_agent_storyboard_recovery_test.go` | 同名内容不同 | Gitee侧改动 | 否 | 201/197 |
| 218 | `backend/internal/app/cloud_agent_storyboard_split.go` | 同名内容不同 | 双方均改 | 否 | 398/398 |
| 219 | `backend/internal/app/cloud_agent_storyboard_split_test.go` | 同名内容不同 | 本地侧改动 | 否 | 295/277 |
| 220 | `backend/internal/app/cloud_agent_storyboard_workflow_test.go` | 同名内容不同 | Gitee侧改动 | 否 | 311/312 |
| 236 | `backend/internal/app/cloud_agent_wait_generations_removal_test.go` | 同名内容不同 | 本地侧改动 | 否 | 117/117 |
| 253 | `backend/internal/canvas/capability/generation_sync.go` | 同名内容不同 | 本地侧改动 | 是 | 145/114 |
| 275 | `backend/internal/handler/agent_generation_continuation_e2e_test.go` | 同名内容不同 | 本地侧改动 | 否 | 482/410 |

## 24 上下文分层、Pi协议与计量

| 序号 | 文件 | 存在关系 | 历史归因 | 本地未提交 | 本地/Gitee行数 |
| --- | --- | --- | --- | --- | --- |
| 4 | `agent/harness/PI_WIRE_IDENTITY.json` | 同名内容不同 | 本地侧改动 | 否 | 5/5 |
| 6 | `agent/harness/SYSTEM_POLICY.md` | 同名内容不同 | 双方均改 | 否 | 104/104 |
| 9 | `agent/src/bridge.ts` | 同名内容不同 | 本地侧改动 | 否 | 626/608 |
| 10 | `agent/src/runner.ts` | 同名内容不同 | 本地侧改动 | 否 | 1327/1313 |
| 11 | `agent/src/user-instructions.ts` | 仅本地有 | 本地侧改动 | 否 | 97/0 |
| 16 | `agent/test/user-instructions.test.ts` | 仅本地有 | 本地侧改动 | 否 | 78/0 |
| 29 | `backend/internal/app/agent_context_policy.go` | 同名内容不同 | 本地侧改动 | 否 | 75/75 |
| 30 | `backend/internal/app/agent_context_policy_test.go` | 同名内容不同 | 本地侧改动 | 否 | 225/211 |
| 41 | `backend/internal/app/agent_run_context.go` | 仅本地有 | 本地侧改动 | 否 | 345/0 |
| 42 | `backend/internal/app/agent_run_context_test.go` | 仅本地有 | 本地侧改动 | 否 | 241/0 |
| 95 | `backend/internal/app/cloud_agent_compaction_history.go` | 同名内容不同 | 本地侧改动 | 否 | 77/77 |
| 97 | `backend/internal/app/cloud_agent_context_compaction.go` | 同名内容不同 | 本地侧改动 | 否 | 550/547 |
| 98 | `backend/internal/app/cloud_agent_context_pressure.go` | 同名内容不同 | 本地侧改动 | 否 | 457/396 |
| 169 | `backend/internal/app/cloud_agent_pi_bridge.go` | 同名内容不同 | 双方均改 | 否 | 593/663 |
| 170 | `backend/internal/app/cloud_agent_pi_compaction_source.go` | 同名内容不同 | 本地侧改动 | 否 | 463/462 |
| 171 | `backend/internal/app/cloud_agent_pi_model_step.go` | 同名内容不同 | 本地侧改动 | 否 | 448/426 |
| 187 | `backend/internal/app/cloud_agent_prompt_context_test.go` | 同名内容不同 | 本地侧改动 | 否 | 284/280 |
| 197 | `backend/internal/app/cloud_agent_rules_test.go` | 同名内容不同 | 本地侧改动 | 否 | 108/101 |
| 274 | `backend/internal/handler/agent_context_acceptance_test.go` | 仅本地有 | 本地侧改动 | 否 | 418/0 |
| 308 | `docs/content/docs/backend/agent-context-compaction.mdx` | 同名内容不同 | 本地侧改动 | 否 | 52/52 |
| 317 | `docs/superpowers/plans/2026-11-30-4ai-agent-context-layers.md` | 仅本地有 | 本地侧改动 | 否 | 159/0 |
| 321 | `docs/superpowers/specs/2026-11-30-4ai-agent-context-layers.md` | 仅本地有 | 本地侧改动 | 否 | 70/0 |
| 345 | `web/src/components/canvas/canvas-agent-rules-settings.tsx` | 同名内容不同 | 本地侧改动 | 否 | 13/22 |
| 356 | `web/src/lib/agent/context-usage.ts` | 同名内容不同 | 本地侧改动 | 否 | 216/199 |
| 358 | `web/src/lib/canvas/agent-context-usage.ts` | 同名内容不同 | 本地侧改动 | 否 | 3/214 |
| 374 | `web/src/pages/settings/agent-shared-preferences-pane.tsx` | 同名内容不同 | 本地侧改动 | 否 | 79/79 |
| 390 | `web/test/agent-context-usage.test.ts` | 同名内容不同 | 本地侧改动 | 否 | 217/197 |

## 25 旧账户system设置与指令分层

| 序号 | 文件 | 存在关系 | 历史归因 | 本地未提交 | 本地/Gitee行数 |
| --- | --- | --- | --- | --- | --- |
| 222 | `backend/internal/app/cloud_agent_system_prompt.go` | 仅Gitee有 | 本地侧改动 | 否 | 0/79 |
| 223 | `backend/internal/app/cloud_agent_system_prompt_test.go` | 仅Gitee有 | 本地侧改动 | 否 | 0/100 |
| 279 | `backend/internal/handler/agent_system_prompt_test.go` | 仅Gitee有 | 本地侧改动 | 否 | 0/49 |
| 342 | `web/src/components/agent/agent-system-prompt-settings.tsx` | 仅Gitee有 | 本地侧改动 | 否 | 0/127 |
| 393 | `web/test/agent-system-prompt.test.tsx` | 仅Gitee有 | 本地侧改动 | 否 | 0/21 |

## 26 队列、恢复与错误展示

| 序号 | 文件 | 存在关系 | 历史归因 | 本地未提交 | 本地/Gitee行数 |
| --- | --- | --- | --- | --- | --- |
| 35 | `backend/internal/app/agent_message_dispatch.go` | 同名内容不同 | 本地侧改动 | 否 | 239/230 |
| 36 | `backend/internal/app/agent_message_queue.go` | 同名内容不同 | 双方均改 | 否 | 531/521 |
| 37 | `backend/internal/app/agent_message_queue_test.go` | 同名内容不同 | 本地侧改动 | 否 | 858/662 |
| 43 | `backend/internal/app/agent_scheduler.go` | 同名内容不同 | Gitee侧改动 | 否 | 388/384 |
| 52 | `backend/internal/app/agent_watchdog.go` | 同名内容不同 | Gitee侧改动 | 否 | 60/61 |
| 117 | `backend/internal/app/cloud_agent_interjection.go` | 同名内容不同 | Gitee侧改动 | 否 | 250/244 |
| 299 | `backend/internal/repository/agent_message_queue.go` | 同名内容不同 | 双方均改 | 否 | 552/460 |
| 300 | `backend/internal/repository/agent_message_queue_test.go` | 同名内容不同 | 本地侧改动 | 否 | 248/139 |
| 302 | `backend/internal/repository/agent_scheduler.go` | 同名内容不同 | Gitee侧改动 | 否 | 201/201 |
| 304 | `backend/internal/repository/agent_worker_recovery.go` | 同名内容不同 | Gitee侧改动 | 否 | 129/129 |
| 339 | `web/src/components/agent/agent-message-queue.tsx` | 同名内容不同 | 本地侧改动 | 否 | 127/123 |
| 344 | `web/src/components/canvas/canvas-agent-message-queue.tsx` | 同名内容不同 | 本地侧改动 | 否 | 3/123 |
| 379 | `web/src/services/agent/conversation-controller.ts` | 同名内容不同 | 双方均改 | 否 | 1000/904 |
| 391 | `web/test/agent-conversation-controller.test.ts` | 同名内容不同 | 本地侧改动 | 否 | 877/709 |

## 27 HTTP兼容与画布完整性

| 序号 | 文件 | 存在关系 | 历史归因 | 本地未提交 | 本地/Gitee行数 |
| --- | --- | --- | --- | --- | --- |
| 361 | `web/src/lib/canvas/canvas-project-generation.ts` | 同名内容不同 | 本地侧改动 | 否 | 633/633 |
| 363 | `web/src/lib/sha256.ts` | 仅本地有 | 本地侧改动 | 否 | 88/0 |
| 365 | `web/src/pages/canvas/use-canvas-operation-history.ts` | 同名内容不同 | 本地侧改动 | 否 | 381/381 |
| 384 | `web/src/services/generation-asset-repository.ts` | 同名内容不同 | 本地侧改动 | 否 | 141/144 |
| 385 | `web/src/services/provider-neutral-generation-effects.ts` | 同名内容不同 | 本地侧改动 | 否 | 267/267 |
| 386 | `web/src/services/user-data-sync-media.ts` | 同名内容不同 | 本地侧改动 | 否 | 169/169 |
| 387 | `web/src/stores/canvas/use-canvas-store.ts` | 同名内容不同 | 本地侧改动 | 否 | 813/814 |
| 388 | `web/src/stores/use-asset-store.ts` | 同名内容不同 | 本地侧改动 | 否 | 497/496 |
| 395 | `web/test/canvas-sync-progress.test.ts` | 同名内容不同 | 本地侧改动 | 否 | 1339/1338 |
| 396 | `web/test/generation-asset-repository.node.test.ts` | 同名内容不同 | 本地侧改动 | 否 | 425/415 |
| 397 | `web/test/provider-neutral-generation-effects.test.ts` | 同名内容不同 | 本地侧改动 | 否 | 157/153 |

## 28 创作工作流与短剧提取

| 序号 | 文件 | 存在关系 | 历史归因 | 本地未提交 | 本地/Gitee行数 |
| --- | --- | --- | --- | --- | --- |
| 246 | `backend/internal/app/shortplay_extract_worker.go` | 同名内容不同 | 本地侧改动 | 否 | 393/386 |
| 247 | `backend/internal/app/shortplay_extract_worker_test.go` | 同名内容不同 | 本地侧改动 | 否 | 394/365 |
| 287 | `backend/internal/production/prompts.go` | 同名内容不同 | 本地侧改动 | 否 | 346/316 |
| 367 | `web/src/pages/create/creation-generation-config.ts` | 同名内容不同 | 本地侧改动 | 否 | 32/31 |
| 368 | `web/src/pages/create/creation-workspace-messages.tsx` | 同名内容不同 | 本地侧改动 | 否 | 790/789 |
| 369 | `web/src/pages/create/creation-workspace.tsx` | 同名内容不同 | 本地侧改动 | 否 | 975/975 |
| 370 | `web/src/pages/create/index.tsx` | 同名内容不同 | 本地侧改动 | 否 | 1646/1645 |
| 371 | `web/src/pages/projects/create.tsx` | 同名内容不同 | 本地侧改动 | 否 | 761/762 |
| 372 | `web/src/pages/projects/drama-shared.tsx` | 同名内容不同 | 本地侧改动 | 否 | 284/278 |
| 373 | `web/src/pages/projects/studio/panels.tsx` | 同名内容不同 | 本地侧改动 | 否 | 984/975 |

## 29 图片分辨率与视频供应商能力

| 序号 | 文件 | 存在关系 | 历史归因 | 本地未提交 | 本地/Gitee行数 |
| --- | --- | --- | --- | --- | --- |
| 241 | `backend/internal/app/image_size_presets_test.go` | 同名内容不同 | 本地侧改动 | 否 | 335/312 |
| 244 | `backend/internal/app/provider_image.go` | 同名内容不同 | 本地侧改动 | 否 | 556/556 |
| 245 | `backend/internal/app/provider_video_options.go` | 同名内容不同 | 本地侧改动 | 否 | 346/318 |
| 297 | `backend/internal/provider/bailian/discovery.go` | 同名内容不同 | 本地侧改动 | 否 | 396/359 |
| 364 | `web/src/lib/video-generation-options.ts` | 同名内容不同 | 本地侧改动 | 否 | 97/86 |
| 375 | `web/src/pages/workbench/image-workbench-page.tsx` | 同名内容不同 | 本地侧改动 | 否 | 1662/1661 |
| 382 | `web/src/services/api/video-validation.ts` | 同名内容不同 | 本地侧改动 | 否 | 71/67 |
| 398 | `web/test/video-api-contracts.test.ts` | 同名内容不同 | 本地侧改动 | 否 | 209/207 |
| 399 | `web/test/video-generation-options.test.ts` | 同名内容不同 | 本地侧改动 | 否 | 54/42 |

## 30 ComfyUI本地插件

| 序号 | 文件 | 存在关系 | 历史归因 | 本地未提交 | 本地/Gitee行数 |
| --- | --- | --- | --- | --- | --- |
| 292 | `backend/internal/protocol/comfyui_local_plugin_artifact_test.go` | 仅本地有 | 本地侧改动 | 否 | 288/0 |
| 322 | `plugin-packages/comfyui-local.yingce-plugin` | 仅本地有 | 本地侧改动 | 否 | 161/0 |
| 323 | `plugin-packages/comfyui-local/README.md` | 仅本地有 | 本地侧改动 | 否 | 22/0 |
| 324 | `plugin-packages/comfyui-local/docs/interface.md` | 仅本地有 | 本地侧改动 | 否 | 1778/0 |
| 325 | `plugin-packages/comfyui-local/manifest.json` | 仅本地有 | 本地侧改动 | 否 | 845/0 |

## 31 协议表达式

| 序号 | 文件 | 存在关系 | 历史归因 | 本地未提交 | 本地/Gitee行数 |
| --- | --- | --- | --- | --- | --- |
| 293 | `backend/internal/protocol/expression.go` | 同名内容不同 | 本地侧改动 | 否 | 661/665 |
| 294 | `backend/internal/protocol/expression_operators.go` | 仅本地有 | 本地侧改动 | 否 | 67/0 |
| 295 | `backend/internal/protocol/expression_test.go` | 同名内容不同 | 本地侧改动 | 否 | 143/92 |

## 32 架构与移植守卫

| 序号 | 文件 | 存在关系 | 历史归因 | 本地未提交 | 本地/Gitee行数 |
| --- | --- | --- | --- | --- | --- |
| 110 | `backend/internal/app/cloud_agent_feature_guard_test.go` | 仅Gitee有 | Gitee侧改动 | 否 | 0/420 |
| 250 | `backend/internal/architecture/baseline.json` | 同名内容不同 | 本地侧改动 | 否 | 445/448 |

## 33 迁移与旧设置兼容

| 序号 | 文件 | 存在关系 | 历史归因 | 本地未提交 | 本地/Gitee行数 |
| --- | --- | --- | --- | --- | --- |
| 19 | `backend/cmd/migrate-sqlite-postgres/main.go` | 同名内容不同 | Gitee侧改动 | 否 | 549/546 |
| 133 | `backend/internal/app/cloud_agent_media_migration_test.go` | 同名内容不同 | 本地侧改动 | 否 | 40/40 |
| 267 | `backend/internal/database/migrations.go` | 同名内容不同 | Gitee侧改动 | 否 | 964/963 |
| 268 | `backend/internal/database/migrations_agent.go` | 同名内容不同 | Gitee侧改动 | 否 | 114/113 |
| 271 | `backend/internal/database/migrations_test.go` | 同名内容不同 | Gitee侧改动 | 否 | 950/950 |
| 278 | `backend/internal/handler/agent_settings.go` | 同名内容不同 | 本地侧改动 | 否 | 84/121 |

## 34 专项测试与验收脚本

| 序号 | 文件 | 存在关系 | 历史归因 | 本地未提交 | 本地/Gitee行数 |
| --- | --- | --- | --- | --- | --- |
| 12 | `agent/test/bridge-wire-contract.test.ts` | 同名内容不同 | 本地侧改动 | 否 | 451/437 |
| 13 | `agent/test/fixtures/model-stub.mjs` | 同名内容不同 | Gitee侧改动 | 否 | 61/62 |
| 14 | `agent/test/runner.test.ts` | 同名内容不同 | 本地侧改动 | 否 | 1463/1459 |
| 20 | `backend/cmd/server/stream_drain_test.go` | 同名内容不同 | 本地侧改动 | 否 | 534/534 |
| 38 | `backend/internal/app/agent_platform_scope_test.go` | 同名内容不同 | Gitee侧改动 | 否 | 194/194 |
| 39 | `backend/internal/app/agent_profiles_wiring_test.go` | 同名内容不同 | Gitee侧改动 | 否 | 82/86 |
| 53 | `backend/internal/app/agent_web_search_test.go` | 同名内容不同 | Gitee侧改动 | 否 | 167/167 |
| 54 | `backend/internal/app/agent_workspace_test.go` | 同名内容不同 | 本地侧改动 | 否 | 174/174 |
| 57 | `backend/internal/app/cloud_agent_admission_idempotency_test.go` | 同名内容不同 | 本地侧改动 | 否 | 68/68 |
| 63 | `backend/internal/app/cloud_agent_auto_correction_test.go` | 同名内容不同 | 本地侧改动 | 否 | 136/136 |
| 76 | `backend/internal/app/cloud_agent_canvas_events_test.go` | 同名内容不同 | 本地侧改动 | 否 | 316/316 |
| 99 | `backend/internal/app/cloud_agent_contract_test.go` | 同名内容不同 | 双方均改 | 否 | 456/467 |
| 107 | `backend/internal/app/cloud_agent_drama_read_test.go` | 同名内容不同 | Gitee侧改动 | 否 | 278/278 |
| 111 | `backend/internal/app/cloud_agent_finish_continuation_test.go` | 同名内容不同 | 本地侧改动 | 否 | 114/114 |
| 115 | `backend/internal/app/cloud_agent_history_multistep_test.go` | 同名内容不同 | Gitee侧改动 | 否 | 167/167 |
| 138 | `backend/internal/app/cloud_agent_memory_tool_test.go` | 同名内容不同 | Gitee侧改动 | 否 | 329/331 |
| 141 | `backend/internal/app/cloud_agent_model_list_legacy_test.go` | 仅本地有 | 本地侧改动 | 否 | 120/0 |
| 166 | `backend/internal/app/cloud_agent_patch_schema_test.go` | 同名内容不同 | 本地侧改动 | 是 | 141/135 |
| 172 | `backend/internal/app/cloud_agent_pi_repair_scope_parity_test.go` | 同名内容不同 | Gitee侧改动 | 否 | 67/67 |
| 173 | `backend/internal/app/cloud_agent_pi_test_worker_test.go` | 同名内容不同 | 本地侧改动 | 否 | 314/309 |
| 175 | `backend/internal/app/cloud_agent_pi_vision_tail_test.go` | 同名内容不同 | 本地侧改动 | 否 | 170/165 |
| 176 | `backend/internal/app/cloud_agent_pinned_route_test.go` | 同名内容不同 | 本地侧改动 | 否 | 395/394 |
| 182 | `backend/internal/app/cloud_agent_previs_mutation_test.go` | 同名内容不同 | Gitee侧改动 | 否 | 578/579 |
| 204 | `backend/internal/app/cloud_agent_sdk_test.go` | 同名内容不同 | 本地侧改动 | 否 | 220/220 |
| 224 | `backend/internal/app/cloud_agent_test.go` | 同名内容不同 | 双方均改 | 否 | 758/746 |
| 225 | `backend/internal/app/cloud_agent_tool_categories_test.go` | 同名内容不同 | Gitee侧改动 | 否 | 178/178 |
| 228 | `backend/internal/app/cloud_agent_tool_dispatch_test.go` | 同名内容不同 | Gitee侧改动 | 否 | 306/306 |
| 229 | `backend/internal/app/cloud_agent_tool_preflight_test.go` | 同名内容不同 | 本地侧改动 | 否 | 333/333 |
| 235 | `backend/internal/app/cloud_agent_v6_upgrade_test.go` | 仅Gitee有 | 本地侧改动 | 否 | 0/88 |
| 248 | `backend/internal/app/task_execution_contract_test.go` | 同名内容不同 | 本地侧改动 | 否 | 300/300 |
| 277 | `backend/internal/handler/agent_sdk_e2e_test.go` | 同名内容不同 | 本地侧改动 | 否 | 540/469 |
| 280 | `backend/internal/handler/agent_undo_conflict_test.go` | 同名内容不同 | Gitee侧改动 | 否 | 65/65 |
| 286 | `backend/internal/production/production_test.go` | 同名内容不同 | 本地侧改动 | 否 | 425/411 |
| 305 | `backend/internal/repository/cloud_agent_canvas_mutation_order_test.go` | 同名内容不同 | Gitee侧改动 | 否 | 91/91 |
| 335 | `scripts/test_production_agent_smoke.py` | 同名内容不同 | 本地侧改动 | 否 | 438/416 |
| 336 | `scripts/verify-production-agent-smoke.py` | 同名内容不同 | 本地侧改动 | 否 | 611/536 |
| 337 | `tools/agent-parity-model-stub.mjs` | 同名内容不同 | 本地侧改动 | 否 | 107/83 |
| 338 | `tools/agent-parity-model-stub.test.mjs` | 仅本地有 | 本地侧改动 | 否 | 62/0 |

## 35 共享工具分派与相邻接缝

| 序号 | 文件 | 存在关系 | 历史归因 | 本地未提交 | 本地/Gitee行数 |
| --- | --- | --- | --- | --- | --- |
| 64 | `backend/internal/app/cloud_agent_batch_table.go` | 同名内容不同 | Gitee侧改动 | 否 | 493/494 |
| 66 | `backend/internal/app/cloud_agent_board.go` | 同名内容不同 | Gitee侧改动 | 否 | 565/565 |
| 96 | `backend/internal/app/cloud_agent_completion.go` | 同名内容不同 | Gitee侧改动 | 否 | 389/383 |
| 109 | `backend/internal/app/cloud_agent_edit_lease.go` | 同名内容不同 | Gitee侧改动 | 否 | 56/55 |
| 120 | `backend/internal/app/cloud_agent_json.go` | 同名内容不同 | Gitee侧改动 | 否 | 187/182 |
| 121 | `backend/internal/app/cloud_agent_layout.go` | 同名内容不同 | Gitee侧改动 | 否 | 349/349 |
| 122 | `backend/internal/app/cloud_agent_legacy_history.go` | 同名内容不同 | 本地侧改动 | 否 | 42/34 |
| 155 | `backend/internal/app/cloud_agent_mutation.go` | 同名内容不同 | Gitee侧改动 | 否 | 69/67 |
| 174 | `backend/internal/app/cloud_agent_pi_tool_batch.go` | 同名内容不同 | 双方均改 | 否 | 353/349 |
| 180 | `backend/internal/app/cloud_agent_preflight.go` | 同名内容不同 | 本地侧改动 | 否 | 258/258 |
| 203 | `backend/internal/app/cloud_agent_sdk.go` | 同名内容不同 | Gitee侧改动 | 否 | 101/104 |
| 227 | `backend/internal/app/cloud_agent_tool_dispatch.go` | 同名内容不同 | 双方均改 | 是 | 590/581 |
| 232 | `backend/internal/app/cloud_agent_tools.go` | 同名内容不同 | 双方均改 | 是 | 552/552 |
| 233 | `backend/internal/app/cloud_agent_tools_memory.go` | 同名内容不同 | Gitee侧改动 | 否 | 128/128 |
| 234 | `backend/internal/app/cloud_agent_undo.go` | 同名内容不同 | Gitee侧改动 | 否 | 414/410 |
| 272 | `backend/internal/handler/agent.go` | 同名内容不同 | Gitee侧改动 | 否 | 571/523 |
| 281 | `backend/internal/handler/api.go` | 同名内容不同 | Gitee侧改动 | 否 | 80/81 |
| 282 | `backend/internal/handler/internal_agent.go` | 同名内容不同 | 本地侧改动 | 否 | 473/473 |
| 283 | `backend/internal/handler/openapi.yaml` | 同名内容不同 | 双方均改 | 否 | 7207/7280 |
| 296 | `backend/internal/protocol/manifest_adapter.go` | 同名内容不同 | 本地侧改动 | 否 | 588/585 |
| 298 | `backend/internal/repository/agent_admission.go` | 同名内容不同 | Gitee侧改动 | 否 | 227/218 |
| 307 | `backend/internal/service/aliases_agent.go` | 同名内容不同 | 本地侧改动 | 否 | 41/42 |
| 380 | `web/src/services/api/agent.ts` | 同名内容不同 | 双方均改 | 否 | 379/403 |
| 381 | `web/src/services/api/drama-agent.ts` | 同名内容不同 | Gitee侧改动 | 否 | 25/25 |

## 39 版本、API文档与计划

| 序号 | 文件 | 存在关系 | 历史归因 | 本地未提交 | 本地/Gitee行数 |
| --- | --- | --- | --- | --- | --- |
| 1 | `CHANGELOG.md` | 同名内容不同 | 本地侧改动 | 否 | 1552/1540 |
| 2 | `VERSION` | 同名内容不同 | 本地侧改动 | 否 | 1/1 |
| 309 | `docs/content/docs/backend/agent-prompt-policy.mdx` | 同名内容不同 | 双方均改 | 否 | 117/109 |
| 310 | `docs/content/docs/backend/agent-sdk.mdx` | 同名内容不同 | 双方均改 | 是 | 218/217 |
| 312 | `docs/content/docs/backend/backend-database.mdx` | 同名内容不同 | 本地侧改动 | 否 | 737/737 |
| 313 | `docs/content/docs/backend/code-map.mdx` | 同名内容不同 | 本地侧改动 | 是 | 403/400 |
| 314 | `docs/content/docs/backend/http-api.mdx` | 同名内容不同 | 双方均改 | 否 | 1222/1222 |
| 315 | `docs/content/docs/overview/features.mdx` | 同名内容不同 | 本地侧改动 | 否 | 776/775 |
| 316 | `docs/content/docs/progress/pending-test.mdx` | 同名内容不同 | 本地侧改动 | 是 | 5824/5778 |
| 318 | `docs/superpowers/plans/2026-12-01-agent-model-query-contract.md` | 仅本地有 | 本地侧改动 | 否 | 283/0 |
| 319 | `docs/superpowers/plans/2026-12-02-agent-node-model-roundtrip.md` | 仅本地有 | 本地侧改动 | 是 | 35/0 |
| 320 | `docs/superpowers/plans/2026-12-02-gitee-replay-port.md` | 仅本地有 | 本地侧改动 | 是 | 75/0 |

## 40 侦察记录与移植证据

| 序号 | 文件 | 存在关系 | 历史归因 | 本地未提交 | 本地/Gitee行数 |
| --- | --- | --- | --- | --- | --- |
| 326 | `request-logs/2026-12-01/engine-replay/11-shell-orchestration-replant.md` | 仅Gitee有 | Gitee侧改动 | 否 | 0/246 |
| 327 | `request-logs/2026-12-01/engine-replay/13-agent-snapshot-surface-retirement.md` | 仅Gitee有 | Gitee侧改动 | 否 | 0/61 |
| 328 | `request-logs/2026-12-01/engine-replay/15-a2-approval-replant.md` | 仅Gitee有 | Gitee侧改动 | 否 | 0/126 |
| 329 | `request-logs/2026-12-01/engine-replay/16-media-waiter-4ai-verdict.md` | 仅Gitee有 | Gitee侧改动 | 否 | 0/174 |
| 330 | `request-logs/2026-12-01/engine-replay/17-u3-node-shape-retirement.md` | 仅Gitee有 | Gitee侧改动 | 否 | 0/105 |
| 331 | `request-logs/2026-12-01/engine-replay/18-u5-shell-parity.md` | 仅Gitee有 | Gitee侧改动 | 否 | 0/112 |
| 332 | `request-logs/2026-12-01/engine-replay/23-a7-new-receipt-replant.md` | 仅Gitee有 | Gitee侧改动 | 否 | 0/71 |
| 333 | `request-logs/2026-12-01/engine-replay/24-a9-canvas-cli-replant.md` | 仅Gitee有 | Gitee侧改动 | 否 | 0/55 |
| 334 | `request-logs/2026-12-01/engine-replay/25-u9-readonly-simplification.md` | 仅Gitee有 | Gitee侧改动 | 否 | 0/163 |
