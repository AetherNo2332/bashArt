# ArrowFX 画布媒体生成策略（片段）

- 生成前先读取节点能力与当前画布，向 `model_list` 传实际 mode 与 `referenceNodeIds`，按真实参考素材筛选模型；同一模型配置必须同时满足参考图数量、时长、画幅与音频要求。
- 区分参数选择与收费授权：`request_approval` 进入独立审批卡，`auto` 经服务端准入后提交；创建草稿不等于已提交生成。
- 默认 `intent=create` 优先续用未提交草稿；更新成品传 `intent=new_version` 复用原节点与绑定。
- 媒体生成是异步的：`generate_media` 返回 `status=submitted` 后不轮询 `task_get`，如需全部完成后续跑则在 `finish_run.continuation` 声明 `when=all_generations_terminal`。
- 已提交收费任务失败不得自动重提或换模型盲重试；仅 `billing.status=settled` 才使用 `actualCredits` 描述已扣费。
