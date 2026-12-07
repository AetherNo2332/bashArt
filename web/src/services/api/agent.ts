import { http, apiBaseURL, compactApiParams, ApiError } from "@/services/api/request";
import { createSSETransport, type SSEHandle } from "@/services/event-bus/sse-transport";
import { createAgentClient, AgentRequestError } from "@/sdk/agent/client";
import { agentWebTransport } from "@/sdk/agent/http-transport";
import type { AgentBusinessScope, AgentCapabilities, AgentConversationQueue, AgentEvent as SDKAgentEvent, AgentQueuedMessage, AgentRunRequest, AgentRunSnapshot, AgentUISettings } from "@/sdk/agent/contract";

const agentClient = createAgentClient<AgentRun>({ transport: agentWebTransport });
const canvasAgentClient = (canvasId?: string) => (canvasId ? createAgentClient<AgentRun>({ transport: agentWebTransport, scope: { type: "canvas", id: canvasId } }) : agentClient);
const scopedAgentClient = (scope?: AgentBusinessScope, agentDefinitionId?: string) => (scope ? createAgentClient<AgentRun>({ transport: agentWebTransport, scope, agentDefinitionId }) : agentClient);
function rethrowAgentApiError(error: unknown): never {
    if (error instanceof AgentRequestError) {
        throw new ApiError(error.message, { status: error.status, code: error.code, reason: error.reason, retryable: error.retryable, retryAfterMs: error.retryAfterMs, details: error.details, cause: error });
    }
    throw error;
}

export type AgentPermissionMode = import("@/sdk/agent/contract").AgentPermissionMode;
export type AgentSkillDefaultsSummary = { count: number; skills: Array<{ skillId: string; skillName: string }> };
export function listAgentSkillDefaults(scopeType: "canvas" | "drama", signal?: AbortSignal) {
    return http.get<AgentSkillDefaultsSummary>("/agent/skill-defaults", { params: { scopeType }, signal });
}
export type AgentReasoningMode = import("@/lib/text-thinking").ThinkingRequest;
export type AgentMediaSettings = {
    logicalModelId?: string;
    channelId?: string;
    channelModelKey?: string;
    size: string;
    quality: string;
};
export type AgentApprovalPreviewOperation =
    | "add_node"
    | "update_node"
    | "delete_node"
    | "duplicate_node"
    | "connect_nodes"
    | "delete_connection"
    | "update_connection"
    | "set_parent"
    | "replace_text"
    | "reorder_nodes"
    | "reorder_rows"
    | "arrange_nodes"
    | "generate_media"
    | "create_storyboard"
    | "edit_storyboard"
    | "edit_drawing"
    | "bind_asset"
    | "canvas_undo"
    | "canvas_redo"
    | "create_character"
    | "plan_step"
    | "director_read"
    | "previs_scene_create"
    | "previs_apply_patch"
    | "director_preview";

export type AgentApprovalPreviewItem = {
    opId?: string;
    decision?: "approve" | "reject";
    operation: AgentApprovalPreviewOperation;
    nodeId?: string;
    nodeTitle?: string;
    resultTitle?: string;
    nodeType?: string;
    nodeTypeLabel?: string;
    targetNodeId?: string;
    targetNodeTitle?: string;
    targetNodeType?: string;
    fields?: string[];
    details?: string[];
    summary: string;
};

export type AgentApprovalPreview = {
    kind: string;
    title: string;
    description: string;
    items: AgentApprovalPreviewItem[];
};

export type AgentApproval = {
    modelName?: string;
    approvalId: string;
    call: { id: string; function: { name: string; arguments: string } };
    callHash?: string;
    preview?: AgentApprovalPreview;
    decision?: "approve" | "reject";
    reason?: string;
};

export type AgentRunSkill = import("@/sdk/agent/contract").AgentRunSkill;

export type AgentRun = Omit<AgentRunSnapshot, "events" | "approval"> & {
    events?: AgentEvent[];
    approval?: AgentApproval;
};

export type AgentContextCompactionState = import("@/sdk/agent/contract").AgentContextCompactionState;

export type AgentEvent = SDKAgentEvent & {
    /** Local delivery order for synthetic snapshot events; never used as a resume cursor. */
    localSeq?: number;
};

/** 事件流本身不是 http 封装请求，单独保留状态码供 UI 区分旧后端/失效轮次。 */
export class AgentStreamError extends Error {
    readonly status: number;

    constructor(status: number) {
        super(`Agent 事件流不可用 (${status})`);
        this.name = "AgentStreamError";
        this.status = status;
    }
}

export type CreateAgentRunInput = AgentRunRequest;

export async function createAgentRun(input: CreateAgentRunInput, signal?: AbortSignal) {
    return agentClient.startRun(input, signal).catch(rethrowAgentApiError);
}

export async function sendAgentMessage(runId: string, input: CreateAgentRunInput, signal?: AbortSignal) {
    return agentClient.continueRun(runId, input, signal).catch(rethrowAgentApiError);
}

/** 导演台浏览器视口录制完成（或失败）后回传结果，恢复 Agent 挂起的 director preview。 */
export async function submitDirectorPreviewResult(runId: string, requestId: string, result: { videoResourceId: string } | { error: string }): Promise<void> {
    await http.post<{ accepted: boolean }>(`/agent/runs/${encodeURIComponent(runId)}/director-preview`, { requestId, ...result }, { timeout: 20_000 });
}

/** 运行中切换执行权限：下一次工具调用生效；正在等待的审批仍需用户决定。 */
export function changeAgentRunPermission(runId: string, input: { permissionMode: AgentPermissionMode; requestId: string }) {
    return http.post<{ permissionMode: AgentPermissionMode; changed: boolean }>(`/agent/runs/${encodeURIComponent(runId)}/permission`, input, { timeout: 20_000 });
}

export function sendAgentInterjection(runId: string, input: { text: string; messageId: string }) {
    return http.post<{ accepted: boolean; pending: number }>(`/agent/runs/${encodeURIComponent(runId)}/interjections`, input, { timeout: 20_000 });
}

export type AgentSendMode = "interject" | "queue";
export type AgentConversationMessageInput = import("@/sdk/agent/contract").AgentMessageInput;
export type AgentMessageReceipt = import("@/sdk/agent/contract").AgentMessageReceipt;
export type { AgentQueuedMessage, AgentUISettings };
export type AgentMessageQueue = AgentConversationQueue;

export function sendAgentConversationMessage(conversationId: string, input: AgentConversationMessageInput, signal?: AbortSignal) {
    const scope = input.request.scope ?? (input.request.canvasId ? { type: "canvas" as const, id: input.request.canvasId } : undefined);
    return scopedAgentClient(scope, input.request.agentDefinitionId).sendMessage(conversationId, input, signal).catch(rethrowAgentApiError);
}
export function getAgentMessageQueue(conversationId: string, canvasId: string, signal?: AbortSignal) {
    return getAgentMessageQueueForScope(conversationId, { type: "canvas", id: canvasId }, signal);
}
export function getAgentMessageQueueForScope(conversationId: string, scope: AgentBusinessScope, signal?: AbortSignal, agentDefinitionId?: string) {
    return scopedAgentClient(scope, agentDefinitionId).getConversationQueue(conversationId, signal).catch(rethrowAgentApiError);
}
export function updateAgentQueuedMessage(conversationId: string, messageId: string, input: { revision: number; prompt?: string; action?: "interject" }, canvasId: string) {
    return scopedAgentClient({ type: "canvas", id: canvasId }).updateQueuedMessage(conversationId, messageId, input).catch(rethrowAgentApiError);
}
export function cancelAgentQueuedMessage(conversationId: string, messageId: string, revision: number, canvasId: string) {
    return scopedAgentClient({ type: "canvas", id: canvasId }).cancelQueuedMessage(conversationId, messageId, revision).catch(rethrowAgentApiError);
}
export function updateAgentMessageQueue(conversationId: string, input: { revision: number; action: "pause" | "resume" }, canvasId: string) {
    return scopedAgentClient({ type: "canvas", id: canvasId }).updateConversationQueue(conversationId, input).catch(rethrowAgentApiError);
}
export function getAgentUISettings(signal?: AbortSignal) {
    return agentClient.getUISettings(signal).catch(rethrowAgentApiError);
}
export function updateAgentUISettings(input: AgentUISettings) {
    return agentClient.updateUISettings(input).catch(rethrowAgentApiError);
}

export function getAgentCapabilities(options: { scope?: AgentBusinessScope; agentDefinitionId?: string } = {}, signal?: AbortSignal) {
    return scopedAgentClient(options.scope, options.agentDefinitionId).getCapabilities(options, signal).catch(rethrowAgentApiError) as Promise<AgentCapabilities>;
}

export function getAgentRun(runId: string, signal?: AbortSignal, options?: { sinceSeq?: number; eventLimit?: number; fromStart?: boolean; canvasId?: string }) {
    return canvasAgentClient(options?.canvasId)
        .getRun(runId, signal, {
            sinceSeq: options?.sinceSeq,
            eventLimit: options?.eventLimit,
            fromStart: options?.fromStart,
        })
        .catch(rethrowAgentApiError);
}

export type AgentConversationSummary = import("@/sdk/agent/contract").AgentConversation;

export function listAgentConversations(options: { canvasId?: string; scope?: AgentBusinessScope; agentDefinitionId?: string; before?: string; limit?: number; signal?: AbortSignal }) {
    const scope = options.scope ?? (options.canvasId ? { type: "canvas" as const, id: options.canvasId } : undefined);
    return scopedAgentClient(scope, options.agentDefinitionId).listConversations({ before: options.before, limit: options.limit }, options.signal).catch(rethrowAgentApiError) as Promise<{ items: AgentConversationSummary[]; nextCursor?: string }>;
}

export function archiveAgentConversation(conversationId: string, canvasId?: string) {
    return canvasAgentClient(canvasId).archiveConversation(conversationId).catch(rethrowAgentApiError);
}

export function listAgentConversationRuns(conversationId: string, options: { after?: string; limit?: number; signal?: AbortSignal; canvasId?: string } = {}) {
    return http.get<{ items: AgentRun[]; nextCursor?: string }>(`/agent/conversations/${encodeURIComponent(conversationId)}/runs`, {
        params: compactApiParams({ after: options.after, limit: options.limit, scopeType: options.canvasId ? "canvas" : undefined, scopeId: options.canvasId }),
        signal: options.signal,
    });
}

export function cancelAgentRun(runId: string, canvasId?: string) {
    return canvasAgentClient(canvasId).cancelRun(runId).catch(rethrowAgentApiError);
}

export type AgentRunUndoResult = { revision: number; restoredNodeIds: string[] };

/** 撤销一次已结束运行的全部画布修改；冲突时抛出 reason 为 agent_undo_conflict 的 ApiError。 */
export function undoAgentRun(runId: string, input: { reason?: string } = {}, signal?: AbortSignal) {
    return http.post<AgentRunUndoResult>(`/agent/runs/${encodeURIComponent(runId)}/undo`, { reason: input.reason?.trim() || undefined }, { signal, timeout: 30_000 });
}

export async function decideAgentApproval(runId: string, approvalId: string, decision: "approve" | "reject", reason?: string, signal?: AbortSignal, mediaSettings?: AgentMediaSettings, canvasId?: string) {
    return canvasAgentClient(canvasId)
        .decideApproval(runId, approvalId, { decision, reason: reason?.trim() || undefined, ...(mediaSettings ? { mediaSettings } : {}) }, signal)
        .catch(rethrowAgentApiError);
}

/** canvas 调试 CLI：直接执行一条命令，回执是 Agent canonical tool message 的原文。 */
export async function executeCanvasCliCommand(canvasId: string, command: string, sessionId?: string): Promise<{ sessionId: string; receipt: string; status: string; approvalId?: string }> {
    const { status, body } = await agentWebTransport.request({
        method: "POST",
        path: "/agent/canvas-cli/execute",
        body: { canvasId, command, ...(sessionId ? { sessionId } : {}) },
    });
    if (status >= 200 && status < 300 && body.code === 0) return body.data as { sessionId: string; receipt: string; status: string; approvalId?: string };
    const envelope = body as typeof body & { retryable?: boolean };
    throw new ApiError(envelope.msg || "CLI request failed", {
        status,
        code: envelope.code,
        reason: envelope.reason,
        retryable: envelope.retryable ?? (status >= 500 || [408, 425, 429].includes(status)),
    });
}

type AgentStreamAttempt = { status?: number; invalid: boolean; messageError?: unknown };

function streamURL(url: string, cursor: number): string {
    const hashIndex = url.indexOf("#");
    const hash = hashIndex >= 0 ? url.slice(hashIndex) : "";
    const withoutHash = hashIndex >= 0 ? url.slice(0, hashIndex) : url;
    const queryIndex = withoutHash.indexOf("?");
    const path = queryIndex >= 0 ? withoutHash.slice(0, queryIndex) : withoutHash;
    const params = new URLSearchParams(queryIndex >= 0 ? withoutHash.slice(queryIndex + 1) : "");
    params.set("after", String(cursor));
    return `${path}?${params.toString()}${hash}`;
}

export function subscribeAgentEvents(
    runId: string,
    onEvent: (event: AgentEvent) => void,
    options: { after?: number; canvasId?: string; onError?: (error: unknown) => void; onConnectionChange?: (status: "connecting" | "connected" | "reconnecting" | "disconnected") => void; timeoutMs?: number } = {},
) {
    const controller = new AbortController();
    let localSeq = 0;
    let cursor = Number.isSafeInteger(options.after) && (options.after as number) > 0 ? (options.after as number) : 0;
    let lastActiveMessageKey = "";
    let lastStatusKey = "";
    let failures = 0;
    let connectedAt = 0;
    let generation = 0;
    let currentAttempt: AgentStreamAttempt | undefined;
    let finished = false;
    let disconnected = false;
    let handle: SSEHandle | undefined;
    const emit = (type: string, payload: Record<string, unknown>) => {
        if (finished || controller.signal.aborted) return;
        onEvent({ eventId: `${runId}:snapshot:${++localSeq}`, runId, seq: 0, type, payload, localSeq, createdAt: new Date().toISOString() });
    };
    const streamFailure = () => {
        const attempt = currentAttempt;
        if (attempt?.invalid) return new AgentStreamError(attempt.status ?? 0);
        if (attempt?.messageError instanceof Error) return attempt.messageError;
        if (attempt?.status !== undefined && attempt.status >= 400) return new AgentStreamError(attempt.status);
        return new Error("Agent 连接已中断，运行仍保留，可重新连接");
    };
    const disconnect = (error: unknown) => {
        if (finished) return;
        finished = true;
        handle?.close();
        if (!disconnected) {
            disconnected = true;
            options.onConnectionChange?.("disconnected");
        }
        options.onError?.(error);
    };
    const finish = () => {
        if (finished) return;
        finished = true;
        handle?.close();
    };
    const timeoutMs = options.timeoutMs ?? 45_000;
    const transport = createSSETransport({
        fetch: async (input, init) => {
            const attempt: AgentStreamAttempt = { invalid: false };
            const attemptGeneration = ++generation;
            currentAttempt = attempt;
            const isCurrent = () => attemptGeneration === generation && !finished;
            const headers = { ...(init?.headers as Record<string, string> | undefined), "Last-Event-ID": String(cursor) };
            const response = await fetch(streamURL(String(input), cursor), { ...init, headers });
            if (!isCurrent()) {
                // A superseded attempt may only release its own body.
                await response.body?.cancel().catch(() => undefined);
                throw new Error("Agent event attempt superseded");
            }
            attempt.status = response.status;
            if (!response.ok) return response;
            const contentType = (response.headers.get("content-type") ?? "").toLowerCase();
            if (!response.body || !contentType.includes("text/event-stream")) {
                // A successful 2xx without an event stream is a transient/incompatible
                // answer, not a fatal auth/routing failure: retry within the consumer budget.
                attempt.invalid = true;
                await response.body?.cancel().catch(() => undefined);
                throw new Error("Agent 事件流格式无效，稍后重试");
            }
            const body = response.body.pipeThrough(
                new TransformStream<Uint8Array, Uint8Array>({
                    transform(chunk, controller) {
                        // Comment heartbeats (`: heartbeat`) never reach onMessage.
                        if (isCurrent() && connectedAt > 0 && Date.now() - connectedAt >= 30_000) failures = 0;
                        controller.enqueue(chunk);
                    },
                }),
            );
            return new Response(body, { status: response.status, statusText: response.statusText, headers: response.headers });
        },
        heartbeatTimeoutMs: timeoutMs,
        connectTimeoutMs: timeoutMs,
        maxRetries: Number.POSITIVE_INFINITY,
        backoffBaseMs: 1_000,
        backoffMaxMs: 15_000,
        jitter: 0.25,
        retryAfterCapMs: 300_000,
    });
    const query = new URLSearchParams({ after: String(cursor) });
    if (options.canvasId) {
        query.set("scopeType", "canvas");
        query.set("scopeId", options.canvasId);
    }
    handle = transport.subscribe({
        url: `${String(apiBaseURL).replace(/\/+$/, "")}/agent/runs/${encodeURIComponent(runId)}/events?${query}`,
        cursor: String(cursor),
        headers: { Accept: "text/event-stream", "Last-Event-ID": String(cursor) },
        signal: controller.signal,
        onMessage(message) {
            if (finished) return;
            try {
                const value: unknown = JSON.parse(message.data);
                if (message.event === "agent_event") {
                    const event = value as AgentEvent;
                    if (event.runId !== runId || !Number.isSafeInteger(event.seq) || event.seq <= cursor) return;
                    cursor = event.seq;
                    failures = 0;
                    onEvent({ ...event, localSeq: ++localSeq });
                } else if (message.event === "run_snapshot") {
                    const run = value as AgentRun;
                    if (run.id !== runId) return;
                    if (run.activeMessage) {
                        const messageKey = `${run.activeMessage.messageId}\u0000${run.activeMessage.text}`;
                        if (messageKey !== lastActiveMessageKey) {
                            lastActiveMessageKey = messageKey;
                            // 快照里的 activeMessage 是**还在流式生成**的草稿，不是本轮最终答复：
                            // 显式带 final=false，否则前端会按"缺省即结论"（升级前口径）把它当成最终回复。
                            emit("assistant_message", { ...run.activeMessage, final: false });
                        }
                    }
                    const statusPayload = {
                        status: run.status,
                        revision: run.revision,
                        cleanupPending: run.cleanupPending,
                        failureMessage: run.failureMessage,
                        skillRuntimeMode: run.skillRuntimeMode,
                        skills: run.skills,
                        spentCredits: run.spentCredits,
                        step: run.step,
                        approval: run.approval,
                        contextCompaction: run.contextCompaction,
                        waitKind: run.waitKind,
                        waitId: run.waitId,
                        pendingDirectorPreview: run.pendingDirectorPreview,
                    };
                    const statusKey = JSON.stringify(statusPayload);
                    if (statusKey !== lastStatusKey) {
                        lastStatusKey = statusKey;
                        emit("run_status", statusPayload);
                    }
                    if (!run.cleanupPending && ["completed", "failed", "cancelled", "rejected"].includes(run.status)) finish();
                } else if (message.event === "error") {
                    throw new Error("Agent 状态读取失败");
                }
            } catch (error) {
                if (currentAttempt) currentAttempt.messageError = error;
                throw error;
            }
        },
        onConnectionChange(state) {
            if (finished) return;
            if (state === "reconnecting") {
                failures += 1;
                if (failures >= 5) {
                    disconnect(streamFailure());
                    return;
                }
                options.onConnectionChange?.(state);
                return;
            }
            if (state === "disconnected") disconnected = true;
            if (state === "connected") connectedAt = Date.now();
            options.onConnectionChange?.(state);
        },
        onError() {
            if (finished) return;
            disconnect(new AgentStreamError(currentAttempt?.status ?? 0));
        },
    });
    return () => {
        finished = true;
        handle?.close();
        controller.abort();
    };
}
