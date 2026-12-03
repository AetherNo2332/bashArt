export type AgentContextUsage = {
    runId: string;
    reading: Record<string, unknown> | null;
    readingSeq: number;
    readingStale: boolean;
    compactionPending: Record<string, unknown> | null;
    lastCompaction: Record<string, unknown> | null;
    trajectory: AgentContextTrajectoryPoint[];
};

export type AgentContextUsageSegment = {
    key: string;
    label: string;
    tokens?: number;
    scaledTokens?: number;
    bytes?: number;
};

export type AgentContextUsageBreakdown = Record<string, unknown> & {
    buckets: Array<{ key: string; tokens?: number; scaledTokens?: number }>;
    systemSegments: AgentContextUsageSegment[];
    messageSegments: AgentContextUsageSegment[];
};

export type AgentContextTrajectoryPoint = {
    runId: string;
    requestId: string;
    step: number;
    phase: "before_request" | "after_request";
    anchorDeltaTokens?: number;
    inputTokens?: number;
    cacheHitRate?: number;
    systemTokens: number;
    toolsTokens: number;
    messagesTokens: number;
    breakdown: AgentContextUsageBreakdown | null;
};

export type AgentContextUsageEvent = {
    runId: string;
    seq?: number;
    type: string;
    payload?: Record<string, unknown>;
};

export type AgentContextPhase = "idle" | "unknown" | "ok" | "watch" | "compress" | "compacting" | "stale";

export type AgentContextBreakdownItem = {
    key: string;
    label: string;
    tokens: number;
    bytes?: number;
    unit: "tokens" | "bytes";
};

export type AgentContextUsageView = {
    phase: AgentContextPhase;
    ratio?: number;
    compactRatio?: number;
    ring: number;
    label: string;
    detail: string;
    inputTokens?: number;
    remainingTokens?: number;
    usableTokens?: number;
    compactAtTokens?: number;
    contextWindowTokens?: number;
    protocolBytes?: number;
    tokenSource?: "provider" | "estimate";
    cacheHitRate?: number;
    estimate: boolean;
    breakdown: AgentContextBreakdownItem[];
    lastCompaction: Record<string, unknown> | null;
};

const MAX_CONTEXT_TRAJECTORY_POINTS = 120;

export function emptyAgentContextUsage(runId: string): AgentContextUsage {
    return { runId, reading: null, readingSeq: 0, readingStale: false, compactionPending: null, lastCompaction: null, trajectory: [] };
}

export function continueAgentContextUsage(current: AgentContextUsage, runId: string): AgentContextUsage {
    return { ...current, runId, readingSeq: 0, compactionPending: null, trajectory: current.trajectory || [] };
}

function contextTrajectorySegments(value: unknown): AgentContextUsageSegment[] {
    if (!Array.isArray(value)) return [];
    return value.flatMap((segment) => {
        if (!segment || typeof segment !== "object") return [];
        const item = segment as Record<string, unknown>;
        if (typeof item.key !== "string" || typeof item.label !== "string") return [];
        return [
            {
                key: item.key,
                label: item.label,
                tokens: finiteContextNumber(item.tokens),
                scaledTokens: finiteContextNumber(item.scaledTokens),
                bytes: finiteContextNumber(item.bytes),
            },
        ];
    });
}

function contextTrajectoryBreakdown(reading: Record<string, unknown> | null): AgentContextUsageBreakdown | null {
    const value = reading?.breakdown;
    if (!value || typeof value !== "object") return null;
    const breakdown = value as Record<string, unknown>;
    const buckets = Array.isArray(breakdown.buckets)
        ? breakdown.buckets.flatMap((bucket) => {
              if (!bucket || typeof bucket !== "object") return [];
              const item = bucket as Record<string, unknown>;
              if (typeof item.key !== "string") return [];
              return [{ key: item.key, tokens: finiteContextNumber(item.tokens), scaledTokens: finiteContextNumber(item.scaledTokens) }];
          })
        : [];
    return {
        ...breakdown,
        buckets,
        systemSegments: contextTrajectorySegments(breakdown.systemSegments),
        messageSegments: contextTrajectorySegments(breakdown.messageSegments),
    };
}

function contextTrajectoryBucketTokens(breakdown: AgentContextUsageBreakdown | null, key: string): number {
    const bucket = breakdown?.buckets.find((item) => item.key === key);
    return finiteContextNumber(bucket?.scaledTokens) ?? finiteContextNumber(bucket?.tokens) ?? 0;
}

function contextTrajectoryPoint(runId: string, seq: number, reading: Record<string, unknown> | null): AgentContextTrajectoryPoint {
    const phase = reading?.phase === "after_request" ? "after_request" : "before_request";
    const step = finiteContextNumber(reading?.step) ?? finiteContextNumber(reading?.anchorStep) ?? seq;
    const requestId = typeof reading?.requestId === "string" && reading.requestId ? reading.requestId : `${runId}:${seq}`;
    const delta = reading?.anchorDeltaTokens;
    const breakdown = contextTrajectoryBreakdown(reading);
    return {
        runId,
        requestId,
        step,
        phase,
        anchorDeltaTokens: typeof delta === "number" && Number.isFinite(delta) ? delta : undefined,
        inputTokens: phase === "after_request" ? contextInputTokens(reading) : finiteContextNumber(reading?.estimatedInputTokens),
        cacheHitRate: phase === "after_request" ? contextCacheHitRate(reading) : undefined,
        systemTokens: contextTrajectoryBucketTokens(breakdown, "system"),
        toolsTokens: contextTrajectoryBucketTokens(breakdown, "tools"),
        messagesTokens: contextTrajectoryBucketTokens(breakdown, "messages"),
        breakdown,
    };
}

type AgentContextSelection = { model?: string; channelId?: string; channelModelKey?: string; logicalModelId?: string };

export function sameAgentContextSelection(previous: AgentContextSelection | null, next: AgentContextSelection): boolean {
    if (!previous || !(previous.model || previous.channelId || previous.logicalModelId)) return false;
    return (["model", "channelId", "channelModelKey", "logicalModelId"] as const).every((key) => (previous[key] || "") === (next[key] || ""));
}

export function reduceAgentContextUsage(current: AgentContextUsage, event: AgentContextUsageEvent): AgentContextUsage {
    const scoped = current.runId === event.runId ? current : emptyAgentContextUsage(event.runId);
    const payload = event.payload && typeof event.payload === "object" ? event.payload : {};
    if (event.type === "context_transition" && ["model_changed", "route_changed"].includes(String(payload.kind))) {
        return emptyAgentContextUsage(event.runId);
    }
    if (event.type === "context_pressure") {
        const seq = event.seq || 0;
        const point = contextTrajectoryPoint(event.runId, seq, payload);
        const trajectory = [...(scoped.trajectory || [])];
        const existingIndex = trajectory.findIndex((item) => item.runId === point.runId && item.requestId === point.requestId);
        if (existingIndex < 0) {
            trajectory.push(point);
        } else if (trajectory[existingIndex]?.phase !== "after_request" || point.phase === "after_request") {
            trajectory[existingIndex] = point;
        }
        return {
            ...scoped,
            reading: seq >= scoped.readingSeq ? payload : scoped.reading,
            readingSeq: Math.max(seq, scoped.readingSeq),
            readingStale: false,
            compactionPending: null,
            trajectory: trajectory.slice(-MAX_CONTEXT_TRAJECTORY_POINTS),
        };
    }
    if (event.type === "context_compaction_requested") {
        return { ...scoped, compactionPending: payload };
    }
    if (event.type === "context_compacted") {
        return { ...scoped, readingStale: Boolean(scoped.reading), compactionPending: null, lastCompaction: payload };
    }
    if (event.type === "run_status") {
        const terminal = ["completed", "failed", "cancelled", "rejected"].includes(String(payload.status || ""));
        const compaction = terminal ? null : Object.hasOwn(payload, "contextCompaction") ? payload.contextCompaction : scoped.compactionPending;
        return { ...scoped, compactionPending: compaction && typeof compaction === "object" ? (compaction as Record<string, unknown>) : null };
    }
    return scoped;
}

export function finiteContextNumber(value: unknown): number | undefined {
    return typeof value === "number" && Number.isFinite(value) && value >= 0 ? value : undefined;
}

export function contextPressureRatio(reading: Record<string, unknown> | null): number | undefined {
    if (!reading || reading.modelLimitConfigured !== true) return undefined;
    const usable = finiteContextNumber(reading.inputBudgetTokens) ?? finiteContextNumber(reading.usableInputTokens);
    if (!usable || usable <= 0) return undefined;
    const input = contextInputTokens(reading);
    return input !== undefined ? input / usable : finiteContextNumber(reading.pressureRatio);
}

export function contextInputTokens(reading: Record<string, unknown> | null): number | undefined {
    if (!reading) return undefined;
    if (reading.tokenSource === "provider") {
        const usage = reading.providerUsage;
        return finiteContextNumber(usage && typeof usage === "object" ? (usage as Record<string, unknown>).inputTokens : undefined) ?? finiteContextNumber(reading.normalizedInputTokens) ?? finiteContextNumber(reading.pressureTokens);
    }
    return finiteContextNumber(reading.estimatedInputTokens);
}

function contextCacheHitRate(reading: Record<string, unknown> | null): number | undefined {
    const usage = reading?.providerUsage;
    if (!usage || typeof usage !== "object") return undefined;
    const provider = usage as Record<string, unknown>;
    const input = finiteContextNumber(provider.inputTokens);
    const cached = finiteContextNumber(provider.cacheReadTokens);
    if (!input || cached === undefined || cached > input) return undefined;
    return cached / input;
}

const BREAKDOWN_LABELS: Record<string, string> = {
    system: "系统提示（含业务摘要）",
    tools: "工具 schema",
    messages: "会话消息（含工具结果）",
};

function contextBreakdown(reading: Record<string, unknown> | null): AgentContextBreakdownItem[] {
    const breakdown = reading?.breakdown;
    if (!breakdown || typeof breakdown !== "object") return [];
    const source = breakdown as { buckets?: unknown; systemSegments?: unknown; messageSegments?: unknown };
    const buckets = source.buckets;
    if (!Array.isArray(buckets)) return [];
    const items = buckets.flatMap((bucket) => {
        if (!bucket || typeof bucket !== "object") return [];
        const item = bucket as { key?: unknown; label?: unknown; scaledTokens?: unknown; tokens?: unknown; bytes?: unknown };
        const key = typeof item.key === "string" ? item.key : "";
        const tokens = finiteContextNumber(item.scaledTokens) ?? finiteContextNumber(item.tokens);
        if (!key || tokens === undefined) return [];
        const label = BREAKDOWN_LABELS[key] || (typeof item.label === "string" ? item.label : key);
        const bytes = finiteContextNumber(item.bytes);
        return [{ key, label, tokens, bytes, unit: "tokens" as const }];
    });
    const segmentItems = (segments: unknown, prefix: string, labels: Record<string, string>): AgentContextBreakdownItem[] => {
        if (!Array.isArray(segments)) return [];
        return segments.flatMap((segment) => {
            if (!segment || typeof segment !== "object") return [];
            const item = segment as { key?: unknown; label?: unknown; scaledTokens?: unknown; tokens?: unknown; bytes?: unknown };
            const key = typeof item.key === "string" ? item.key : "";
            const tokens = finiteContextNumber(item.scaledTokens) ?? finiteContextNumber(item.tokens);
            if (!key || tokens === undefined) return [];
            return [{ key: `${prefix}:${key}`, label: labels[key] || (typeof item.label === "string" ? item.label : key), tokens, bytes: finiteContextNumber(item.bytes), unit: "tokens" as const }];
        });
    };
    return [
        ...items,
        ...segmentItems(source.systemSegments, "system", { skills: "系统 · 技能索引 <skills>", cwd: "系统 · 运行目录 <cwd>" }),
        ...segmentItems(source.messageSegments, "message", { agent_user_instructions: "用户指令", execution_snapshot: "执行快照", canvas_catalog: "画布目录", drama_episode: "短剧目标", agent_memory_doc: "长期记忆" }),
    ];
}

function contextProtocolBytes(reading: Record<string, unknown> | null): number | undefined {
    if (!reading?.breakdown || typeof reading.breakdown !== "object") return undefined;
    return finiteContextNumber((reading.breakdown as { envelopeBytes?: unknown }).envelopeBytes);
}

function formatContextTokens(tokens: number | undefined): string {
    if (tokens === undefined) return "—";
    if (tokens >= 1_000_000) return `${Math.round(tokens / 100_000) / 10}M`;
    if (tokens >= 1_000) return `${Math.round(tokens / 100) / 10}K`;
    return Math.round(tokens).toLocaleString("zh-CN");
}

export function presentAgentContextUsage(usage: AgentContextUsage): AgentContextUsageView {
    const reading = usage.reading;
    const inputTokens = contextInputTokens(reading);
    const usableTokens = finiteContextNumber(reading?.inputBudgetTokens) ?? finiteContextNumber(reading?.usableInputTokens);
    const compactAtTokens = finiteContextNumber(reading?.compactAtTokens);
    const contextWindowTokens = finiteContextNumber(reading?.contextWindowTokens);
    const ratio = contextPressureRatio(reading);
    const compactRatio = usableTokens && compactAtTokens ? Math.min(1, compactAtTokens / usableTokens) : undefined;
    const tokenSource = reading?.tokenSource === "provider" ? "provider" : reading ? "estimate" : undefined;
    const estimate = tokenSource !== "provider";
    const remainingTokens = usableTokens !== undefined && inputTokens !== undefined ? Math.max(0, usableTokens - inputTokens) : undefined;
    const base: AgentContextUsageView = {
        phase: "idle",
        ratio,
        compactRatio,
        ring: 0,
        label: "未测量",
        detail: "模型返回用量后，这里显示实测上下文占用；此前采用本地估算。",
        inputTokens,
        remainingTokens,
        usableTokens,
        compactAtTokens,
        contextWindowTokens,
        protocolBytes: contextProtocolBytes(reading),
        tokenSource,
        cacheHitRate: contextCacheHitRate(reading),
        estimate,
        breakdown: contextBreakdown(reading),
        lastCompaction: usage.lastCompaction,
    };
    if (usage.compactionPending) {
        return { ...base, phase: "compacting", ring: ratio === undefined ? 0 : Math.min(1, ratio), label: "压缩中", detail: "Pi 正在压缩上下文，保留近期消息并生成检查点。" };
    }
    if (!reading) return base;
    if (usage.readingStale) {
        return { ...base, phase: "stale", ring: ratio === undefined ? 0 : Math.min(1, ratio), label: "刚压缩", detail: "上一份读数是压缩前的；下一次模型调用会给出压缩后的占用。" };
    }
    if (ratio === undefined || usableTokens === undefined || usableTokens <= 0) {
        const measured = inputTokens === undefined ? "窗口未知" : `约 ${formatContextTokens(inputTokens)} Token`;
        return { ...base, phase: "unknown", label: measured, detail: "这个模型没有配置可确认的上下文窗口，不能给出占用百分比；Pi 按后端提供的调度预算管理压缩。" };
    }
    const ring = Math.max(0, Math.min(1, ratio));
    const percent = Math.round(ratio * 100);
    const source = estimate ? "本地估算" : "模型实测";
    if (ring >= 0.72) {
        return { ...base, phase: "watch", ring, label: `${percent}%`, detail: `当前 ${formatContextTokens(inputTokens)} / ${formatContextTokens(usableTokens)}（${source}）。是否压缩由 Pi 按自身上下文计量决定。` };
    }
    return { ...base, phase: "ok", ring, label: `${percent}%`, detail: `当前 ${formatContextTokens(inputTokens)} / ${formatContextTokens(usableTokens)}（${source}）。压缩状态由 Pi 上报。` };
}
