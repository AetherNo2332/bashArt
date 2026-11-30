// 画布侧曾维护一份复制版队列组件；保留这个入口只为兼容既有引用，
// 实际渲染统一走公共 Agent 面板实现，避免两处文案与控件漂移。
export { AgentMessageQueueList, AgentSendModeButton } from "@/components/agent/agent-message-queue";
