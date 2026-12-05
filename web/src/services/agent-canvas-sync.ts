import type { AgentEvent } from "@/services/api/agent";
import { directorToolAction } from "@/lib/canvas/agent-director-launch";

type Options = {
    canvasId: string;
    refresh: () => Promise<unknown>;
    /** While true, committed Agent writes arrive via realtime canvas_changed notifications. */
    realtimeConnected?: () => boolean;
    onError: (error: unknown) => void;
    batchMs?: number;
    refreshIntervalMs?: number;
};

/** director 写入导演场景（previsScenes 与工作站节点）；read 不改画布。 */
function directorWrite(event: AgentEvent) {
    return event.type === "tool_completed" && event.payload.toolName === "director" && directorToolAction(event.payload) !== "read";
}

function shouldRefreshOnAgentEvent(event: AgentEvent) {
    return (
        directorWrite(event) ||
        event.type === "director_open" ||
        event.type === "canvas_updated" ||
        event.type === "canvas_undone" ||
        event.type === "generation_task_created" ||
        event.type === "tool_failed" ||
        event.type === "run_failed" ||
        (event.type === "tool_completed" && ["canvas_apply_ops", "generate_media"].includes(String(event.payload.toolName)))
    );
}

/**
 * Coalesce Agent SSE notifications and schedule on-demand projection refreshes.
 * When realtime WebSocket delivery is healthy, committed writes trigger via
 * canvas_changed notifications instead of triggering duplicate GET bursts.
 */
export function createAgentCanvasSync(options: Options) {
    let needsRefresh = false;
    let disposed = false;
    let running = false;
    let lastRefresh = -Infinity;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const schedule = () => {
        if (disposed || running || timer || !needsRefresh) return;
        const wait = Math.max(options.batchMs ?? 40, (options.refreshIntervalMs ?? 1000) - (Date.now() - lastRefresh));
        timer = setTimeout(() => {
            timer = undefined;
            void flush();
        }, wait);
    };
    const flush = async () => {
        if (disposed || running) return;
        running = true;
        try {
            if (!disposed && needsRefresh && Date.now() - lastRefresh >= (options.refreshIntervalMs ?? 1000)) {
                needsRefresh = false;
                lastRefresh = Date.now();
                await options.refresh();
            }
        } catch (error) {
            if (!disposed) options.onError(error);
        } finally {
            running = false;
            schedule();
        }
    };
    return {
        receive(event: AgentEvent) {
            if (disposed || (event.payload.canvasId && event.payload.canvasId !== options.canvasId)) return;
            if (!shouldRefreshOnAgentEvent(event)) return;
            if (options.realtimeConnected?.() && event.type !== "director_open" && event.type !== "canvas_undone") {
                return;
            }
            needsRefresh = true;
            schedule();
        },
        reconcile() {
            if (!disposed) {
                needsRefresh = true;
                schedule();
            }
        },
        dispose() {
            disposed = true;
            if (timer) clearTimeout(timer);
        },
    };
}
