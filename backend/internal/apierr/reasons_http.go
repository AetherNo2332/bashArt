package apierr

func init() {
	register(SurfaceHTTP,
		sharedSpec("invalid_argument", "kernel", true, "请求参数无效", SurfaceCanvas),
		sharedSpec("permission_denied", "canvas", true, "没有画布权限", SurfaceCanvas),
		spec("unauthorized", "kernel", true, "未认证"),
		spec("forbidden", "kernel", true, "无权限"),
		spec("not_found", "kernel", true, "对象不存在"),
		spec("conflict", "kernel", true, "通用并发冲突"),
		spec("project_name_conflict", "kernel", true, "项目名称冲突"),
		spec("skill_version_conflict", "kernel", true, "技能版本冲突"),
		sharedSpec("canvas_history_resources_missing", "kernel", true, "画布历史引用的资源缺失", SurfaceCanvas),
		spec("feature_unknown", "platform", true, "未知功能开放配置"),
		spec("feature_disabled", "platform", true, "功能未开放"),
		spec("failed_precondition", "kernel", true, "前置条件不满足"),
		spec("quota_exceeded", "kernel", true, "额度不足"),
		spec("storage_capacity_exceeded", "kernel", true, "存储容量不足"),
		spec("storage_read_only", "kernel", true, "存储只读"),
		spec("drama_budget_exhausted", "kernel", true, "短剧预算用尽"),
		spec("drama_segment_changed", "kernel", true, "剧情段版本已变化"),
		spec("drama_episode_confirm_required", "kernel", true, "需要确认剧集"),
		sharedSpec("agent_interjection_run_finished", "kernel", true, "插话时本轮已结束", SurfaceAgent),
		sharedSpec("agent_interjection_already_delivered", "kernel", true, "插话已送达", SurfaceAgent),
		sharedSpec("agent_run_state_busy", "kernel", true, "Agent 运行状态繁忙", SurfaceAgent),
		spec("account_not_registered", "kernel", true, "账号未注册"),
		spec("rate_limited", "kernel", true, "限流"),
		spec("unavailable", "kernel", true, "服务不可用"),
		spec("timeout", "kernel", true, "请求超时"),
		spec("internal", "kernel", true, "内部错误"),
		spec("bad_gateway", "kernel", true, "上游网关错误"),
		spec("upstream_dns_failed", "kernel", true, "上游域名解析失败"),
		spec("model_capability_not_supported", "app", true, "模型能力不支持"),
		spec("model_price_not_configured", "app", true, "模型价格未配置"),
		spec("model_route_unavailable", "app", true, "模型线路不可用"),
		spec("provider_request_failed", "app", true, "供应商请求失败"),
		spec("model_catalog_mismatch", "app", true, "模型目录已变化"),
		spec("invalid_model_selection", "app", true, "模型选择无效"),
		sharedSpec("agent_lease_lost", "kernel", false, "Agent 租约丢失", SurfaceAgent),
		sharedSpec("agent_skill_budget_exceeded", "kernel", false, "Agent 技能预算超限", SurfaceAgent),
		sharedSpec("agent_skill_defaults_revision_conflict", "kernel", false, "Agent 默认技能 revision 冲突", SurfaceAgent),
		sharedSpec("agent_skill_defaults_invalid", "kernel", false, "Agent 默认技能无效", SurfaceAgent),
		sharedSpec("agent_workspace_revision_conflict", "kernel", false, "Agent Workspace revision 冲突", SurfaceAgent),
		sharedSpec("agent_undo_conflict", "kernel", false, "Agent 撤销冲突", SurfaceAgent),
		sharedSpec("agent_run_finished", "kernel", false, "Agent 运行已结束", SurfaceAgent),
		sharedSpec("agent_approval_not_permitted", "kernel", false, "Agent 审批不被当前权限允许", SurfaceAgent),
		sharedSpec("director_preview_not_found", "app", false, "导演台预演请求不存在", SurfaceAgent),
		sharedSpec("agent_scope_invalid", "app", false, "Agent 作用域无效", SurfaceAgent),
		sharedSpec("agent_conversation_stale_parent", "app", false, "Agent 对话父轮已过期", SurfaceAgent),
		sharedSpec("agent_protocol_mismatch", "handler", false, "Agent Worker 协议不匹配", SurfaceAgent),
		// 创作平台合同错误码：经 failPlatform 投影到 HTTP 信封，reason 保持平台字面量。
		spec("invalid_request", "creationplatform", true, "平台请求无效"),
		spec("model_unavailable", "creationplatform", true, "平台模型不可用"),
		spec("model_not_supported", "creationplatform", true, "平台模型不支持该能力"),
		spec("reference_unavailable", "creationplatform", true, "平台引用不可用"),
		spec("insufficient_credits", "creationplatform", true, "平台积分不足"),
		spec("cost_limit_exceeded", "creationplatform", true, "平台费用超限"),
		spec("quote_expired", "creationplatform", true, "平台报价已过期"),
		spec("idempotency_conflict", "creationplatform", true, "平台幂等冲突"),
		spec("active_task_limit", "creationplatform", true, "平台活动任务超限"),
		spec("action_not_allowed", "creationplatform", true, "平台动作不被允许"),
		spec("billing_pending_review", "creationplatform", true, "平台账单待审核"),
		spec("media_delivery_failed", "creationplatform", true, "平台媒体交付失败"),
	)
}

func spec(value, owner string, openAPI bool, description string) ReasonSpec {
	return ReasonSpec{Value: value, Owner: owner, OpenAPI: openAPI, Description: description}
}

func sharedSpec(value, owner string, openAPI bool, description string, surfaces ...Surface) ReasonSpec {
	out := spec(value, owner, openAPI, description)
	out.SharedWith = surfaces
	return out
}
