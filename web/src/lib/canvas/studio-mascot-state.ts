import { agentToolName } from "./agent-tool-presentation";
import { agentMediaBatchCounts, type CloudAgentMediaBatchProgress } from "./cloud-agent-media-batch";

export type StudioMascotState = "idle" | "thinking" | "writing" | "storyboard" | "camera" | "generating" | "queued" | "approval" | "completed" | "failed" | "paused" | "syncing";

export const STUDIO_MASCOT_LABELS: Record<StudioMascotState, string> = {
    idle: "小造 · 创作搭档",
    thinking: "思考中",
    writing: "剧本与文字创作",
    storyboard: "分镜设计",
    camera: "镜头规划",
    generating: "等待生成结果",
    queued: "排队等待",
    approval: "等待你的确认",
    completed: "本轮已完成",
    failed: "需要检查与调整",
    paused: "已停止",
    syncing: "正在同步状态",
};

type Message = { role: string; title?: string; text: string; runId?: string; detail?: unknown; mediaBatch?: CloudAgentMediaBatchProgress };
type Run = { id: string; status: string; userPrompt?: string; activeMessage?: { text: string }; runtimePhase?: string; contextCompaction?: unknown };
type Input = { run?: Run | null; messages: readonly Message[]; approvalPending?: boolean; questionPending?: boolean; sending?: boolean; connectionStatus?: string };

function record(value: unknown): Record<string, unknown> {
    return value && typeof value === "object" && !Array.isArray(value) ? (value as Record<string, unknown>) : {};
}

/** Terminal state and current-run receipts take precedence over creative intent. Never read old conversation batches as current work. */
export function studioMascotState({ run, messages, approvalPending, questionPending, sending, connectionStatus }: Input): StudioMascotState {
    if (sending) return "queued";
    if (!run) return "idle";
    if (run.status === "failed") return "failed";
    if (run.status === "cancelled" || run.status === "rejected") return "paused";
    if (approvalPending || run.status === "waiting_approval" || questionPending) return "approval";
    if (connectionStatus && connectionStatus !== "connected" && run.status !== "completed") return "syncing";
    const current = messages.filter((message) => message.runId === run.id);
    const batch = current.findLast((message) => message.mediaBatch)?.mediaBatch;
    if (batch) {
        const counts = agentMediaBatchCounts(batch);
        if (batch.phase === "approval" || batch.phase === "canary_done") return "approval";
        if (counts.pending || counts.submitted) return "generating";
        if (run.status === "completed" && counts.failed) return "failed";
        if (run.status === "completed" && counts.cancelled) return "paused";
    }
    if (run.status === "completed") return "completed";
    if (run.status === "queued" || run.runtimePhase === "waiting_resource" || run.runtimePhase === "retry_delay") return "queued";
    if (run.status !== "running") return "idle";
    if (run.contextCompaction || run.runtimePhase === "waiting_compaction") return "thinking";
    const latest = current.findLast((message) => message.role === "tool");
    const detail = record(latest?.detail);
    // Completed tool records are historical; they must not keep the assistant in a stale tool pose.
    if (latest && (["running", "pending"].includes(String(detail.status)) || ["tool_pending", "tool_started", "director_preview_requested"].includes(String(detail.eventType)))) {
        const tool = agentToolName(latest.title || "", detail);
        if (tool === "generate_media") return "generating";
        if (tool === "storyboard") return "storyboard";
        if (tool === "director") return "camera";
    }
    const prompt = run.activeMessage?.text || run.userPrompt || "";
    if (/运镜|镜头规划|机位|camera\s*(move|plan)|cinematograph/i.test(prompt)) return "camera";
    if (/分镜|storyboard|shot\s*list/i.test(prompt)) return "storyboard";
    if (/剧本|脚本|对白|台词|故事|提示词|screenplay|script|dialogue|story\b|prompt/i.test(prompt)) return "writing";
    return "thinking";
}
