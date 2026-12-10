import type { AgentReference } from "@/lib/agent/reference";
import type { CloudAgentMediaBatchProgress } from "@/lib/agent/cloud-agent-media-batch";
import type { AgentAttachmentStatus } from "@/lib/agent/agent-attachments";

export type AgentPlanItem = { id: string; title: string; status: "pending" | "doing" | "done" };

export type AgentMemoryUpdate = {
    revisionId: string;
    status: "applied" | "pending";
    summary: string;
    changes: Array<{ kind: "add" | "replace" | "remove"; section: string; before?: string; after?: string }>;
};

export type AgentUserQuestion = {
    id?: string;
    questionId?: string;
    question: string;
    options: Array<{ label: string; detail?: string }>;
    fields?: AgentQuestionField[];
    allowFreeform?: boolean;
};

export type AgentQuestionField = {
    id: string;
    title: string;
    type: "segmented" | "single_select" | "multi_select" | "textarea" | "text";
    required: boolean;
    allowCustom: boolean;
    section?: string;
    placeholder?: string;
    defaultValue?: string | string[];
    options?: Array<{ label: string; detail?: string; recommended?: boolean }>;
};

export type AgentChatAttachment = {
    id: string;
    name: string;
    url: string;
    nodeId?: string;
    kind?: "image" | "text" | "video" | "audio";
    status?: AgentAttachmentStatus | "missing";
    progress?: number;
    error?: string;
    retryable?: boolean;
};

export type AgentChatMessage = {
    id: string;
    role: "user" | "assistant" | "system" | "tool" | "error";
    title?: string;
    text: string;
    /** 错误卡的严重程度：warning 用警示色（例如自动重试中），缺省按 error。 */
    errorSeverity?: "warning" | "error";
    streaming?: boolean;
    reasoning?: boolean;
    /**
     * 本轮最终答复（服务端收尾闸门的结论）。false 表示这是过程正文——模型边做边说的那一段，
     * 不是结论：运行还在继续，或者这次收尾被闸门拦下了。缺省按 true 处理（老后端没有这个字段）。
     * 界面不再为它单独出角标（用户口径），但标记仍如实保存。
     */
    final?: boolean;
    planItems?: AgentPlanItem[];
    mediaBatch?: CloudAgentMediaBatchProgress;
    /** 运行已进入终态，但计划项仍未全部完成；用于历史恢复时停止显示 loading。 */
    planTerminal?: boolean;
    question?: AgentUserQuestion;
    meta?: string;
    runId?: string;
    detail?: unknown;
    attachments?: AgentChatAttachment[];
    /** 由画布节点发起的请求（如「根据此图…」）：正文里的“此图”渲染成该节点的 chip。 */
    canvasReferenceNodeId?: string;
    /** withdrawn 由撤回插话（U8）写入；当前只保留状态与标签。 */
    interjection?: "sent" | "delivered" | "undelivered" | "withdrawn";
    /** memory_updated 事件：渲染为记忆变更卡（可撤销 / 等确认）。 */
    memoryUpdate?: AgentMemoryUpdate;
    reference?: AgentReference;
};

/**
 * 助手正文的收尾语义：final=false 是过程说明，true / 缺省是结论。
 * 缺省按"结论"处理是为了兼容升级前的后端事件——那时所有正文都按最终正文展示。
 */
export function agentAssistantFinality(payload: Record<string, unknown>): boolean {
    return payload.final !== false;
}

/**
 * 服务端控制消息（例如运行时的收尾闸门 `completion_blocked`）在时间线里的表示：
 * 它是服务端说明，不是用户发言，所以走 system 行——绝不能渲染成真人 user 气泡。
 */
export function agentControlMessage(id: string, text: string, meta?: string): AgentChatMessage {
    return { id, role: "system", text, meta };
}
