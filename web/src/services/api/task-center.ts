import { generationErrorMessage } from "@/lib/generation-error";
import type { MediaDescriptor } from "@/lib/media-descriptor";
import { StaleSessionScopeError, type SessionScope } from "@/lib/session-scope";
import { http, apiBaseURL, type BackendEnvelope } from "@/services/api/request";
import type { SSEMessage } from "@/services/event-bus/index";
import { createSSETransport, type SSEHandle } from "@/services/event-bus/index";
import { recordDiagnosticEvent } from "@/services/diagnostics/client-diagnostics";
import { observeGenerationTaskStatus, observeGenerationTaskStatuses } from "@/services/generation-completion-tracker";
import { getActiveSessionScope, isSessionScopeActive } from "@/lib/user-scope";

export type { BackendEnvelope } from "@/services/api/request";

export type TaskStatus = "queued" | "running" | "succeeded" | "failed" | "cancelled";
export type TaskBillingStatus = "reserved" | "running" | "settled" | "refunded" | "uncertain";
export type ProviderCancelStatus = "requested" | "confirmed" | "uncertain";
export type GenerationTaskResultState = "NOT_AVAILABLE" | "PENDING_MATERIALIZATION" | "MATERIALIZING" | "READY" | "FAILED_RETRYABLE" | "FAILED_PERMANENT";
export type GenerationTaskOutput = {
    outputIndex: number;
    mediaType: "image" | "video" | "audio";
    providerArtifactRef?: string;
    materializedAssetId?: string;
    materializationErrorCode?: string;
};

export type GenerationTask = {
    id: string;
    clientOperationId?: string;
    retryOf?: string;
    attemptGroupId?: string;
    projectId?: string;
    type: string;
    status: TaskStatus;
    progress?: number;
    stage?: string;
    mediaStage?: "download" | "upload" | "local_save" | "register" | "completed" | "checkpoint";
    canRecoverMedia?: boolean;
    prompt: string;
    operation?: string;
    provider?: string;
    model?: string;
    providerRequestId?: string;
    providerCancelStatus?: ProviderCancelStatus;
    providerCancelError?: string;
    providerCancelAttempts?: number;
    providerCancelRequestedAt?: string;
    providerCancelledAt?: string;
    errorCode?: string;
    officialStatus?: "pending" | "processing" | "completed" | "failed" | "cancelled";
    receiptRecorded?: boolean;
    previewMedia?: MediaDescriptor;
    previewKind?: "image" | "video";
    previewPosterMedia?: MediaDescriptor;
    inputJson?: string;
    resultJson?: string;
    resultState?: GenerationTaskResultState;
    outputs?: GenerationTaskOutput[];
    textDraft?: string;
    error?: string;
    attempts: number;
    startedAt?: string;
    completedAt?: string;
    createdAt: string;
    updatedAt: string;
    /** 计费摘要：冻结额与实收分列，只有已结算订单才有 chargedMicrocredits。 */
    billing?: {
        /** 下单时的冻结额（预授权），不是实际扣费；与 reservedMicrocredits 相同。 */
        amountMicrocredits: number;
        reservedMicrocredits: number;
        /** 已结算（settled）时的实收，已扣除差额退回；其余状态不返回。 */
        chargedMicrocredits?: number;
        /** 已退回金额：结算时的差额退回，或失败后整笔退回。 */
        refundedMicrocredits: number;
        status: TaskBillingStatus;
    };
    clientContext?: {
        conversationId?: string;
        messageId?: string;
        nodeId?: string;
        /** 工作台一次提交拆出的多个任务共用的批次 ID；batchIndex 为 0 时后端省略该字段。 */
        batchId?: string;
        batchIndex?: number;
        batchCount?: number;
        domainProjectId?: string;
        chapterId?: string;
        chapterOperation?: "characters" | "storyboard";
        shotId?: string;
        workflowStepId?: string;
        artifactType?: string;
    };
    created_at?: string;
    updated_at?: string;
};

/** Task summaries resolve stored media through the same-origin resource route. */
function storedTaskMediaURL(media?: MediaDescriptor): string | undefined {
    if (media?.origin !== "store" || !media.resourceId?.trim()) return undefined;
    return `/api/resources/${encodeURIComponent(media.resourceId)}/file`;
}

export function taskPreviewURL(task?: Pick<GenerationTask, "previewMedia">): string | undefined {
    return storedTaskMediaURL(task?.previewMedia);
}

export function taskPosterURL(task?: Pick<GenerationTask, "previewPosterMedia">): string | undefined {
    return storedTaskMediaURL(task?.previewPosterMedia);
}

export type ProviderTaskQueryResult = {
    task: GenerationTask;
    providerStatus: string;
    recovered: boolean;
    billingSettled: boolean;
};

export type TaskTextDelta = {
    id: string;
    taskId: string;
    sequence: number;
    content: string;
    byteCount: number;
    createdAt: string;
    expiresAt: string;
};

export type TaskTextReplay = {
    deltas: TaskTextDelta[];
    textDraft?: string;
    finalText?: string;
    complete: boolean;
    status: TaskStatus;
    stage?: string;
    progress: number;
    error?: string;
};

export type TaskLog = {
    id: string;
    taskId: string;
    level: "info" | "warn" | "error";
    stage: string;
    errorCode?: string;
    /** 后端日志里的人读文本（已剥离 stage=/error= 等结构化字段），失败原因排查靠它。 */
    message?: string;
    provenance: "task_state" | "provider_observation" | "background_reconcile" | "manual_refresh" | "backend";
    observedAt?: string;
    createdAt: string;
};

export type TaskRouteKind = "logical_model" | "system_channel" | "custom_channel" | "workflow";

export type CreateTaskInput = {
    projectId?: string;
    type?: string;
    operation?: string;
    prompt: string;
    provider?: string;
    model?: string;
    logicalModelId?: string;
    routeKind?: TaskRouteKind;
    idempotencyKey?: string;
    clientOperationId?: string;
    input?: Record<string, unknown>;
};
export function createGenerationTask(input: CreateTaskInput) {
    return http.post<GenerationTask>("/tasks", input).then((task) => {
        recordDiagnosticEvent({ level: "info", category: "task", message: "任务已创建", taskId: task.id, projectId: task.projectId });
        observeGenerationTaskStatus(task);
        notifyCanvasTaskCreated(task);
        // 创建任务时积分已被预占，不能等任务结束后才刷新可用余额。
        window.dispatchEvent(new CustomEvent("wallet:updated"));
        return task;
    });
}

export type GenerationTaskPageRequest = {
    limit: number;
    projectId?: string;
    activeOnly: boolean;
    cursor?: string;
};

type GenerationTaskPage<T> = { tasks: T[]; nextCursor?: string };
type GenerationTaskListOptions = { projectId?: string; activeOnly?: boolean };
export type GenerationTaskListDependencies = {
    listBackend?(limit: number, options?: GenerationTaskListOptions, signal?: AbortSignal): Promise<GenerationTask[]>;
    listBackendPage?(request: GenerationTaskPageRequest, signal?: AbortSignal): Promise<GenerationTaskPage<GenerationTask>>;
};
export type GenerationTaskQueryDependencies = {
    get(id: string, options?: { signal?: AbortSignal }): Promise<GenerationTask>;
};

const defaultGenerationTaskListDependencies: GenerationTaskListDependencies = {
    listBackendPage: async (page, signal) => ({
        tasks: await http.get<GenerationTask[]>("/tasks", {
            params: { pageSize: Math.min(page.limit, 100), projectId: page.projectId, activeOnly: page.activeOnly || undefined },
            signal,
        }),
    }),
};

const defaultGenerationTaskQueryDependencies: GenerationTaskQueryDependencies = {
    get: (id, options) => http.get<GenerationTask>(`/tasks/${encodeURIComponent(id)}`, { signal: options?.signal }),
};

/**
 * 任务中心在请求发起时捕获一次会话快照，响应返回后再与当前会话比较。
 * scope 只用于浏览器侧丢弃迟到响应，绝不作为后端授权输入；后端仍以登录 Cookie/Principal 判定 owner。
 */
function captureTaskCenterScope(): SessionScope | null {
    return getActiveSessionScope();
}

function assertTaskCenterScope(scope: SessionScope | null) {
    if (scope && !isSessionScopeActive(scope)) throw new StaleSessionScopeError();
}

/** 订阅缝只做静默丢弃；null 表示尚未建立会话快照，保持既有行为。 */
function isTaskCenterScopeCurrent(scope: SessionScope | null): boolean {
    return !scope || isSessionScopeActive(scope);
}

export async function listGenerationTasks(limit = 30, options?: { projectId?: string; activeOnly?: boolean }, dependencies: GenerationTaskListDependencies = defaultGenerationTaskListDependencies, signal?: AbortSignal) {
    if (signal?.aborted) throw new DOMException("Aborted", "AbortError");
    const scope = captureTaskCenterScope();
    const boundedLimit = Number.isFinite(limit) ? Math.max(1, Math.min(10_000, Math.trunc(limit))) : 30;
    const baseRequest = {
        limit: Math.min(100, boundedLimit),
        ...(options?.projectId ? { projectId: options.projectId } : {}),
        activeOnly: options?.activeOnly === true,
    } satisfies GenerationTaskPageRequest;
    const pageReader =
        dependencies.listBackendPage ??
        (async (page: GenerationTaskPageRequest, pageSignal?: AbortSignal) => ({
            tasks:
                (await dependencies.listBackend?.(
                    page.limit,
                    {
                        ...(page.projectId ? { projectId: page.projectId } : {}),
                        activeOnly: page.activeOnly,
                    },
                    pageSignal,
                )) ?? [],
        }));
    const backendPageReader = async (page: GenerationTaskPageRequest, pageSignal?: AbortSignal) => {
        assertTaskCenterScope(scope);
        const response = await pageReader(page, pageSignal);
        assertTaskCenterScope(scope);
        return response;
    };
    const backendTasks = await collectGenerationTaskPages(backendPageReader, baseRequest, boundedLimit, signal);
    if (signal?.aborted) throw new DOMException("Aborted", "AbortError");
    assertTaskCenterScope(scope);
    observeGenerationTaskStatuses(backendTasks);
    return backendTasks
        .filter((task) => !options?.projectId || task.projectId === options.projectId)
        .filter((task) => !options?.activeOnly || task.status === "queued" || task.status === "running")
        .sort((left, right) => right.updatedAt.localeCompare(left.updatedAt) || right.id.localeCompare(left.id))
        .slice(0, boundedLimit);
}

async function collectGenerationTaskPages<T>(readPage: (request: GenerationTaskPageRequest, signal?: AbortSignal) => Promise<GenerationTaskPage<T>>, baseRequest: GenerationTaskPageRequest, limit: number, signal?: AbortSignal) {
    const items: T[] = [];
    const seenCursors = new Set<string>();
    let cursor: string | undefined;
    do {
        if (signal?.aborted) throw new DOMException("Aborted", "AbortError");
        const response = await readPage({ ...baseRequest, ...(cursor ? { cursor } : {}) }, signal);
        const page = Array.isArray(response) ? { tasks: response as T[] } : response;
        items.push(...page.tasks);
        if (!page.nextCursor || seenCursors.has(page.nextCursor)) break;
        seenCursors.add(page.nextCursor);
        cursor = page.nextCursor;
    } while (items.length < limit);
    return items.slice(0, limit);
}

export async function queryGenerationTask(id: string, options?: { signal?: AbortSignal }, dependencies: GenerationTaskQueryDependencies = defaultGenerationTaskQueryDependencies) {
    const scope = captureTaskCenterScope();
    const task = await dependencies.get(id, options);
    assertTaskCenterScope(scope);
    return observedTask(task);
}

/** 所有任务读取都汇入完成跟踪，生成完成提醒不依赖某个页面是否还在轮询。 */
function observedTask(task: GenerationTask) {
    observeGenerationTaskStatus(task);
    return task;
}

type GenerationTaskSubscriptionDependencies = {
    queryTask(id: string, options?: { signal?: AbortSignal }): Promise<GenerationTask>;
    waitTask(id: string, options?: { signal?: AbortSignal; initialTask?: GenerationTask; onTaskUpdate?: (task: GenerationTask) => void }): Promise<GenerationTask>;
};

export function createGenerationTaskSubscriptionService(dependencies: GenerationTaskSubscriptionDependencies) {
    type Entry = {
        listeners: Set<(task: GenerationTask) => void>;
        latest?: GenerationTask;
        observation?: Promise<void>;
        controller?: AbortController;
        retry?: ReturnType<typeof setTimeout>;
        failures: number;
        scope: SessionScope | null;
    };
    const entries = new Map<string, Entry>();
    const publish = (entry: Entry, task: GenerationTask) => {
        if (!isTaskCenterScopeCurrent(entry.scope) || !entry.listeners.size) return;
        entry.latest = task;
        for (const listener of entry.listeners) listener(task);
    };
    const observe = (id: string, entry: Entry) => {
        if (entry.observation || !entry.listeners.size || !isTaskCenterScopeCurrent(entry.scope)) return;
        if (entry.latest && ["succeeded", "failed", "cancelled"].includes(entry.latest.status)) return;
        if (entry.retry) clearTimeout(entry.retry);
        entry.retry = undefined;
        const controller = new AbortController();
        entry.controller = controller;
        entry.observation = (async () => {
            const initial = await dependencies.queryTask(id, { signal: controller.signal });
            if (controller.signal.aborted) return;
            publish(entry, initial);
            if (initial.status === "succeeded" || initial.status === "failed" || initial.status === "cancelled") return;
            const terminal = await dependencies.waitTask(id, {
                initialTask: initial,
                signal: controller.signal,
                onTaskUpdate: (task) => {
                    entry.failures = 0;
                    publish(entry, task);
                },
            });
            publish(entry, terminal);
        })()
            .catch((error) => {
                if (controller.signal.aborted) return;
                console.warn("生成任务观察中断，将重连原任务", { taskId: id, error });
            })
            .finally(() => {
                entry.observation = undefined;
                if (controller.signal.aborted || !entry.listeners.size || !isTaskCenterScopeCurrent(entry.scope)) return;
                if (entry.latest && ["succeeded", "failed", "cancelled"].includes(entry.latest.status)) return;
                const delayMs = Math.min(30_000, 2_000 * 2 ** Math.min(entry.failures++, 4));
                entry.retry = setTimeout(() => observe(id, entry), delayMs);
            });
    };
    const reconnect = () => {
        for (const [id, entry] of entries) observe(id, entry);
    };
    let listening = false;
    return {
        subscribe(ids: readonly string[], listener: (task: GenerationTask) => void) {
            if (!listening && typeof window !== "undefined") {
                window.addEventListener("online", reconnect);
                listening = true;
            }
            const uniqueIds = [...new Set(ids)];
            const ownedEntries = new Map<string, Entry>();
            for (const id of uniqueIds) {
                const old = entries.get(id);
                if (old && !isTaskCenterScopeCurrent(old.scope)) {
                    old.controller?.abort();
                    if (old.retry) clearTimeout(old.retry);
                    old.listeners.clear();
                    entries.delete(id);
                }
                const entry = entries.get(id) ?? { listeners: new Set<(task: GenerationTask) => void>(), failures: 0, scope: captureTaskCenterScope() };
                entries.set(id, entry);
                ownedEntries.set(id, entry);
                entry.listeners.add(listener);
                if (entry.latest) listener(entry.latest);
                observe(id, entry);
            }
            return () => {
                for (const [id, entry] of ownedEntries) {
                    entry.listeners.delete(listener);
                    if (entry.listeners.size) continue;
                    entry.controller?.abort();
                    if (entry.retry) clearTimeout(entry.retry);
                    if (entries.get(id) === entry) entries.delete(id);
                }
                if (!entries.size && listening) {
                    window.removeEventListener("online", reconnect);
                    listening = false;
                }
            };
        },
    };
}

const generationTaskSubscriptionService = createGenerationTaskSubscriptionService({
    queryTask: (id, options) => queryGenerationTask(id, options),
    waitTask: (id, options) => waitForGenerationTask(id, options),
});

export function subscribeGenerationTasks(ids: readonly string[], listener: (task: GenerationTask) => void) {
    return generationTaskSubscriptionService.subscribe(ids, listener);
}

export function appendTaskTextDelta(id: string, content: string) {
    return http.post<TaskTextDelta>(`/tasks/${encodeURIComponent(id)}/text-deltas`, { content });
}

export function completeTextReplayTask(id: string, text: string) {
    return http.post<GenerationTask>(`/tasks/${encodeURIComponent(id)}/text-replay-complete`, { text });
}

export function queryTaskTextReplay(id: string, after = 0) {
    return http.get<TaskTextReplay>(`/tasks/${encodeURIComponent(id)}/text-deltas`, { params: { after } });
}

export function retryGenerationTask(id: string) {
    // 重试会在服务端预占/结算积分，与 cancel 对齐派发钱包事件，顶栏余额才不会停留在旧值。
    return http.post<GenerationTask>(`/tasks/${encodeURIComponent(id)}/retry`).then((task) => {
        const observed = observedTask(task);
        window.dispatchEvent(new CustomEvent("wallet:updated"));
        return observed;
    });
}

export function recoverGenerationTaskMedia(id: string) {
    return http.post<GenerationTask>(`/tasks/${encodeURIComponent(id)}/recover-media`).then((task) => {
        window.dispatchEvent(new CustomEvent("wallet:updated"));
        return task;
    });
}

export function cancelGenerationTask(id: string) {
    return http.post<GenerationTask>(`/tasks/${encodeURIComponent(id)}/cancel`).then((task) => {
        observeGenerationTaskStatus(task);
        window.dispatchEvent(new CustomEvent("canvas:task-cancelled", { detail: { task } }));
        window.dispatchEvent(new CustomEvent("wallet:updated"));
        return task;
    });
}

export function queryFailedVideoProviderTask(id: string) {
    return http.post<ProviderTaskQueryResult>(`/tasks/${encodeURIComponent(id)}/query-provider`);
}

export function refreshGenerationTaskStatus(id: string, options?: { signal?: AbortSignal }) {
    return queryGenerationTask(id, options);
}

export function deleteGenerationTask(id: string) {
    return http.delete<void>(`/tasks/${encodeURIComponent(id)}`);
}

export async function listTaskLogs(id: string) {
    const scope = captureTaskCenterScope();
    const raw = await http.get<Array<{ level?: unknown; message?: unknown; payload?: unknown; createdAt?: unknown }>>(`/tasks/${encodeURIComponent(id)}/logs`);
    assertTaskCenterScope(scope);
    return raw.map((log, index) => projectBackendSafeTaskLog(id, log, index));
}

export function formatTaskLog(log: TaskLog) {
    return [`stage=${log.stage}`, ...(log.errorCode ? [`error=${log.errorCode}`] : []), `provenance=${log.provenance}`, ...(log.message ? [log.message] : []), ...(log.observedAt ? [`observedAt=${log.observedAt}`] : [])].join(" ");
}

/** 剥离 key=value 结构化字段，保留人读文本；过长截断，避免日志行被 JSON 噪声淹没。 */
function taskLogHumanMessage(raw: { message?: unknown }) {
    if (typeof raw.message !== "string") return undefined;
    const cleaned = raw.message
        .replace(/(?:^|\s)[a-zA-Z_]+=(?:\S+)/g, " ")
        .replace(/\s+/g, " ")
        .trim();
    if (!cleaned) return undefined;
    return cleaned.length > 300 ? `${cleaned.slice(0, 300)}…` : cleaned;
}

export function projectBackendSafeTaskLog(taskId: string, raw: { level?: unknown; message?: unknown; payload?: unknown; createdAt?: unknown }, index: number): TaskLog {
    const text = [raw.message, raw.payload].filter((value): value is string => typeof value === "string").join(" ");
    const stage = safeTaskLogStage(text) || "backend_event";
    const errorCode = safeTaskLogErrorCode(text);
    const message = taskLogHumanMessage(raw);
    const createdAt = typeof raw.createdAt === "string" && Number.isFinite(Date.parse(raw.createdAt)) ? raw.createdAt : "1970-01-01T00:00:00.000Z";
    return {
        id: `safe:${taskId}:${index}`,
        taskId,
        level: raw.level === "error" ? "error" : raw.level === "warn" ? "warn" : "info",
        stage,
        ...(errorCode ? { errorCode } : {}),
        ...(message ? { message } : {}),
        provenance: "backend",
        createdAt,
    };
}

function safeTaskLogStage(value: unknown) {
    if (typeof value !== "string") return undefined;
    const match = value.match(/(?:^|[^a-z0-9_])(queued|submitting|submitted|generating|submission_unknown|processing|completed|succeeded|failed|cancelled)(?:$|[^a-z0-9_])/i);
    return match?.[1]?.toLowerCase();
}

const SAFE_TASK_LOG_ERROR_CODES = new Set(["provider_query_failed", "provider_submission_unknown", "provider_reference_invalid"]);

function safeTaskLogErrorCode(value: unknown) {
    if (typeof value !== "string") return undefined;
    for (const match of value.matchAll(/(?:model|provider)_[a-z0-9_]{2,80}/gi)) {
        const errorCode = match[0].toLowerCase();
        if (SAFE_TASK_LOG_ERROR_CODES.has(errorCode)) return errorCode;
    }
    return undefined;
}

/**
 * 后端任务已进入失败/取消终态。只有这类错误代表“生成失败”；轮询连续失败、等待超时、
 * 结果读取失败都只是页面没跟上原任务，调用方应继续跟进而不是让用户重新付费生成。
 */
export class GenerationTaskTerminalError extends Error {
    readonly task: GenerationTask;

    constructor(message: string, task: GenerationTask) {
        super(message);
        this.name = "GenerationTaskTerminalError";
        this.task = task;
    }
}

export function isGenerationTaskTerminalError(error: unknown): error is GenerationTaskTerminalError {
    return error instanceof GenerationTaskTerminalError;
}

function terminalTaskError(task: GenerationTask) {
    return new GenerationTaskTerminalError(task.error ? generationErrorMessage(task.error) : `任务${task.status === "cancelled" ? "已取消" : "失败"}`, task);
}

export type WaitForGenerationTaskOptions = {
    textEventsSource?: "task" | "agent";
    signal?: AbortSignal;
    intervalMs?: number;
    timeoutMs?: number;
    initialTask?: GenerationTask;
    onTaskUpdate?: (task: GenerationTask) => void;
    onTextDelta?: (text: string) => void;
    useTextEvents?: boolean;
};

export async function waitForGenerationTask(id: string, options?: WaitForGenerationTaskOptions) {
    if (options?.onTextDelta || options?.useTextEvents) return waitForGenerationTaskTextEvents(id, options);
    const startedAt = Date.now();
    const intervalMs = options?.intervalMs || 2000;
    let lastTask = options?.initialTask;
    let lastQueryError: unknown;
    let consecutiveFailures = 0;
    try {
        while (Date.now() - startedAt < (options?.timeoutMs || taskWaitTimeoutMs(lastTask))) {
            if (options?.signal?.aborted) throw new DOMException("Aborted", "AbortError");
            let task: GenerationTask;
            try {
                task = await queryGenerationTask(id, { signal: options?.signal });
                lastTask = task;
                lastQueryError = undefined;
                consecutiveFailures = 0;
                options?.onTaskUpdate?.(task);
            } catch (error) {
                // 会话已切换时重试没有意义，直接让调用方停止旧账号的等待循环。
                if (error instanceof StaleSessionScopeError) throw error;
                lastQueryError = error;
                consecutiveFailures += 1;
                // 连续失败说明查询通道已不可用，继续轮询只会空转到整体超时；
                // 保留少量容忍度（约 10 秒）以跳过瞬时抖动后直接报错，便于用户尽早处理。
                if (consecutiveFailures >= 5) {
                    throw error instanceof Error ? error : new Error(String(error));
                }
                await delay(intervalMs, options?.signal);
                continue;
            }
            if (task.status === "succeeded") {
                window.dispatchEvent(new CustomEvent("wallet:updated"));
                return task;
            }
            if (task.status === "failed" || task.status === "cancelled") {
                window.dispatchEvent(new CustomEvent("wallet:updated"));
                throw terminalTaskError(task);
            }
            await delay(intervalMs, options?.signal);
        }
    } catch (error) {
        if (options?.signal?.aborted) {
            // Abort 只停止当前页面的状态监听，不能把已发起的上游任务改成取消状态。
            throw new DOMException("Aborted", "AbortError");
        }
        throw error;
    }
    throw new Error(lastQueryError instanceof Error ? `任务状态同步失败：${lastQueryError.message}` : "任务执行超时，请稍后重试");
}

type TaskTextStreamResponseSnapshot = {
    status: number;
    contentType: string;
    message?: string;
};

async function waitForGenerationTaskTextEvents(id: string, options: WaitForGenerationTaskOptions) {
    const abortError = () => new DOMException("Aborted", "AbortError");
    const throwIfAborted = () => {
        if (options.signal?.aborted) throw abortError();
    };
    throwIfAborted();
    const startedAt = Date.now();
    const intervalMs = options.intervalMs || 1000;
    let lastTask = options.initialTask;
    let lastEventId = 0;
    // Agent subscriptions replay from cursor 0; an existing draft must not be
    // prepended to the same persisted deltas when reopening a conversation.
    let fullText = options.textEventsSource === "agent" ? "" : lastTask?.textDraft || "";
    let lastStreamError: unknown;
    if (!lastTask) {
        try {
            lastTask = await queryGenerationTask(id, { signal: options.signal });
        } catch (error) {
            if (options.signal?.aborted) throw abortError();
            throw error;
        }
        throwIfAborted();
        options.onTaskUpdate?.(lastTask);
        // onTaskUpdate 可能同步取消等待；此时不能进入建流。
        throwIfAborted();
    }
    const timeoutMs = options.timeoutMs || taskWaitTimeoutMs(lastTask);
    const remainingMs = timeoutMs - (Date.now() - startedAt);
    if (remainingMs <= 0) throw taskTextStreamTimeoutError(lastStreamError);
    const base = String(apiBaseURL).replace(/\/+$/, "");
    const path = options.textEventsSource === "agent" ? `/agent/runs/${encodeURIComponent(id)}/events` : `/tasks/${encodeURIComponent(id)}/text-events`;
    return new Promise<GenerationTask>((resolve, reject) => {
        let settled = false;
        let confirmingTerminal = false;
        let handle: SSEHandle | undefined;
        let timeoutTimer: ReturnType<typeof setTimeout> | undefined;
        let resumeTimer: ReturnType<typeof setTimeout> | undefined;
        const settle = (settler: () => void) => {
            if (settled) return;
            settled = true;
            if (timeoutTimer !== undefined) clearTimeout(timeoutTimer);
            if (resumeTimer !== undefined) clearTimeout(resumeTimer);
            options.signal?.removeEventListener("abort", onAbort);
            handle?.close();
            settler();
        };
        const resolveTask = (task: GenerationTask) => settle(() => resolve(task));
        const rejectTask = (error: unknown) => settle(() => reject(error));
        const onAbort = () => rejectTask(abortError());
        const scheduleResume = () => {
            if (settled || options.signal?.aborted) return;
            resumeTimer = setTimeout(() => {
                resumeTimer = undefined;
                if (settled) return;
                if (options.signal?.aborted) {
                    rejectTask(abortError());
                    return;
                }
                confirmingTerminal = false;
                startStream();
            }, intervalMs);
        };
        const confirmTerminal = async () => {
            try {
                const completed = await queryGenerationTask(id, { signal: options.signal });
                if (settled) return;
                options.onTaskUpdate?.(completed);
                if (settled) return;
                window.dispatchEvent(new CustomEvent("wallet:updated"));
                if (completed.status === "succeeded") {
                    resolveTask(completed);
                    return;
                }
                if (completed.status === "failed" || completed.status === "cancelled") {
                    rejectTask(terminalTaskError(completed));
                    return;
                }
                // 权威状态仍未落终态：恢复监听，由整体 timeout 兜底。
                lastStreamError = new Error("任务文本流连接提前结束");
                scheduleResume();
            } catch (error) {
                if (settled) return;
                if (options.signal?.aborted) {
                    rejectTask(abortError());
                    return;
                }
                // 会话已切换时不再重试旧账号的任务流。
                if (error instanceof StaleSessionScopeError) {
                    rejectTask(error);
                    return;
                }
                // 权威查询可恢复失败：继续监听，避免把结果读取失败误报为生成失败。
                lastStreamError = error;
                scheduleResume();
            }
        };
        const completeTerminal = () => {
            if (settled || confirmingTerminal) return;
            confirmingTerminal = true;
            // terminal 的权威 GET 必须先于任何新流；先关掉当前 transport，
            // 避免 EOF 后的自动重连用下一条流的 HTTP 错误覆盖真实结果。
            handle?.close();
            void confirmTerminal();
        };
        function startStream() {
            if (settled || confirmingTerminal) return;
            if (options.signal?.aborted) {
                rejectTask(abortError());
                return;
            }
            let attemptGeneration = 0;
            let attemptSnapshot: TaskTextStreamResponseSnapshot | undefined;
            let attemptStreamError: unknown;
            let attemptMessageError: unknown;
            // 每次尝试只允许最新请求写自己的元数据；迟到响应由 transport 丢弃，
            // 这里也不得污染当前尝试的 fatal / 超时判定。
            const taskFetch: typeof fetch = async (input, init) => {
                const generation = ++attemptGeneration;
                attemptSnapshot = undefined;
                attemptStreamError = undefined;
                attemptMessageError = undefined;
                let response: Response;
                try {
                    response = await fetch(rewriteTaskTextStreamCursor(String(input), lastEventId), { ...init, headers: withoutLastEventId(init?.headers) });
                } catch (error) {
                    // 连接被 transport 主动终止（watchdog/close）不代表网络错误，不覆盖失败文案。
                    if (generation === attemptGeneration && !init?.signal?.aborted) attemptStreamError = error;
                    throw error;
                }
                if (generation !== attemptGeneration) return response;
                const contentType = response.headers.get("content-type") || "";
                if (!response.ok) {
                    const message = await taskTextStreamHTTPError(response);
                    // 408/429/5xx are retryable to the shared transport, but task text
                    // streams keep their original contract: any non-2xx is fatal.
                    const status = response.status === 408 || response.status === 429 || (response.status >= 500 && response.status <= 599) ? 400 : response.status;
                    if (generation === attemptGeneration) attemptSnapshot = { status: response.status, contentType, message };
                    return new Response(null, { status, statusText: response.statusText, headers: response.headers });
                }
                attemptSnapshot = { status: response.status, contentType };
                if (!response.body) {
                    attemptStreamError = new Error("任务文本流不可用");
                    return new Response(
                        new ReadableStream<Uint8Array>({
                            start(controller) {
                                controller.close();
                            },
                        }),
                        { status: response.status, headers: response.headers },
                    );
                }
                return response;
            };
            const handleTaskTextStreamMessage = (message: SSEMessage) => {
                let payload: Record<string, unknown>;
                try {
                    payload = asTaskTextStreamRecord(JSON.parse(message.data));
                } catch {
                    throw new Error("任务文本流返回了无效数据");
                }
                if (message.event === "delta") {
                    const sequence = numberValue(payload.sequence) || taskTextStreamSequence(message.id);
                    if (sequence <= lastEventId) return;
                    const content = typeof payload.content === "string" ? payload.content : "";
                    lastEventId = sequence;
                    if (!content) return;
                    fullText += content;
                    options.onTextDelta?.(fullText);
                    if (lastTask) {
                        lastTask = { ...lastTask, textDraft: fullText };
                        options.onTaskUpdate?.(lastTask);
                    }
                    return;
                }
                if (message.event === "progress") {
                    if (!lastTask) return;
                    lastTask = {
                        ...lastTask,
                        ...(isTaskStatus(payload.status) ? { status: payload.status } : {}),
                        ...(typeof payload.stage === "string" ? { stage: payload.stage } : {}),
                        ...(numberValue(payload.progress) !== undefined ? { progress: numberValue(payload.progress) } : {}),
                    };
                    options.onTaskUpdate?.(lastTask);
                    return;
                }
                if (message.event === "terminal") {
                    if (typeof payload.finalText === "string" && payload.finalText !== fullText) {
                        fullText = payload.finalText;
                        options.onTextDelta?.(fullText);
                    }
                    completeTerminal();
                    return;
                }
                if (message.event === "error") throw new Error(typeof payload.message === "string" ? payload.message : "任务文本流不可用");
            };
            const onMessage = (message: SSEMessage) => {
                if (settled) return;
                try {
                    handleTaskTextStreamMessage(message);
                } catch (error) {
                    // 保留本帧的错误文案，重连时不能让“连接提前结束”覆盖真实失败原因。
                    attemptMessageError = error;
                    throw error;
                }
            };
            const transport = createSSETransport({
                fetch: taskFetch,
                backoffBaseMs: intervalMs,
                backoffMaxMs: intervalMs,
                jitter: 0,
                maxRetries: Number.POSITIVE_INFINITY,
            });
            handle = transport.subscribe({
                url: `${base}${path}`,
                signal: options.signal,
                onMessage,
                onConnectionChange: (state) => {
                    if (state !== "reconnecting" || settled || confirmingTerminal) return;
                    lastStreamError = attemptMessageError ?? attemptStreamError ?? new Error("任务文本流连接提前结束");
                    attemptMessageError = undefined;
                    attemptStreamError = undefined;
                    attemptSnapshot = undefined;
                },
                onError: (error) => {
                    if (settled || confirmingTerminal) return;
                    if (options.signal?.aborted) {
                        rejectTask(abortError());
                        return;
                    }
                    rejectTask(taskTextStreamFatalError(attemptSnapshot, error));
                },
            });
            if (settled) handle.close();
        }
        if (options.signal?.aborted) {
            rejectTask(abortError());
            return;
        }
        options.signal?.addEventListener("abort", onAbort, { once: true });
        if (options.signal?.aborted) {
            rejectTask(abortError());
            return;
        }
        timeoutTimer = setTimeout(() => rejectTask(taskTextStreamTimeoutError(lastStreamError)), remainingMs);
        startStream();
    });
}

function rewriteTaskTextStreamCursor(url: string, lastEventId: number) {
    const hashIndex = url.indexOf("#");
    const hash = hashIndex >= 0 ? url.slice(hashIndex) : "";
    const withoutHash = hashIndex >= 0 ? url.slice(0, hashIndex) : url;
    const queryIndex = withoutHash.indexOf("?");
    const path = queryIndex >= 0 ? withoutHash.slice(0, queryIndex) : withoutHash;
    const params = new URLSearchParams(queryIndex >= 0 ? withoutHash.slice(queryIndex + 1) : "");
    if (lastEventId > 0) params.set("after", String(lastEventId));
    else params.delete("after");
    const query = params.toString();
    return `${path}${query ? `?${query}` : ""}${hash}`;
}

function withoutLastEventId(headers: HeadersInit | undefined): Record<string, string> {
    const result: Record<string, string> = {};
    if (!headers) return result;
    const entries: Array<[string, string]> = headers instanceof Headers ? [...headers.entries()] : Array.isArray(headers) ? headers : Object.entries(headers);
    for (const [name, value] of entries) {
        if (name.toLowerCase() !== "last-event-id") result[name] = value;
    }
    return result;
}

function taskTextStreamSequence(id: string | undefined) {
    return id && /^\d+$/.test(id) ? Number(id) : 0;
}

function taskTextStreamTimeoutError(lastStreamError: unknown) {
    return new Error(lastStreamError instanceof Error ? `任务文本流同步失败：${lastStreamError.message}` : "任务执行超时，请稍后重试");
}

function taskTextStreamFatalError(snapshot: TaskTextStreamResponseSnapshot | undefined, fallback: unknown) {
    if (snapshot && (snapshot.status < 200 || snapshot.status >= 300)) return new TaskTextStreamFatalError(snapshot.message ?? `任务文本流请求失败（HTTP ${snapshot.status}）`);
    if (snapshot && !snapshot.contentType.toLowerCase().includes("text/event-stream")) return new TaskTextStreamFatalError("任务文本流接口未返回事件流，请检查后端地址和反向代理配置");
    return new TaskTextStreamFatalError(fallback instanceof Error && fallback.message ? fallback.message : "任务文本流不可用");
}

function asTaskTextStreamRecord(value: unknown): Record<string, unknown> {
    return value && typeof value === "object" && !Array.isArray(value) ? (value as Record<string, unknown>) : {};
}

function numberValue(value: unknown) {
    return typeof value === "number" && Number.isFinite(value) ? value : undefined;
}

function isTaskStatus(value: unknown): value is TaskStatus {
    return value === "queued" || value === "running" || value === "succeeded" || value === "failed" || value === "cancelled";
}

class TaskTextStreamFatalError extends Error {
    constructor(message: string) {
        super(message);
        this.name = "TaskTextStreamFatalError";
    }
}

async function taskTextStreamHTTPError(response: Response) {
    try {
        const payload = (await response.json()) as { msg?: unknown };
        if (typeof payload.msg === "string" && payload.msg.trim()) return payload.msg;
    } catch {
        // SSE 错误响应可能是空正文或网关 HTML，只返回状态码，避免泄露正文。
    }
    return `任务文本流请求失败（HTTP ${response.status}）`;
}

function taskWaitTimeoutMs(task?: GenerationTask) {
    const type = task?.type || "";
    // 等待上限必须不小于后端同类任务的执行超时（分镜 20 分钟、视频 120 分钟，见后台
    // 资源与策略），否则长任务会在前端被判超时、消息显示失败，而后端其实还在跑并最终成功。
    if (type.includes("storyboard")) return 25 * 60 * 1000;
    if (type.includes("video")) return 125 * 60 * 1000;
    if (type.includes("image")) return 10 * 60 * 1000;
    if (type.includes("text") || type.includes("audio")) return 12 * 60 * 1000;
    return 10 * 60 * 1000;
}

function delay(ms: number, signal?: AbortSignal) {
    return new Promise<void>((resolve, reject) => {
        if (signal?.aborted) {
            reject(new DOMException("Aborted", "AbortError"));
            return;
        }
        const abort = () => {
            window.clearTimeout(timer);
            reject(new DOMException("Aborted", "AbortError"));
        };
        const timer = window.setTimeout(() => {
            signal?.removeEventListener("abort", abort);
            resolve();
        }, ms);
        signal?.addEventListener("abort", abort, { once: true });
    });
}

function notifyCanvasTaskCreated(task: GenerationTask) {
    if (typeof window === "undefined" || !task.projectId) return;
    window.dispatchEvent(new CustomEvent("canvas:task-created", { detail: { task } }));
}
