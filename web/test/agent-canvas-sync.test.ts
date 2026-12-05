import { expect, mock, test } from "bun:test";
import { createAgentCanvasSync } from "@/services/agent-canvas-sync";
import type { AgentEvent } from "@/services/api/agent";

const sleep = (ms = 15) => new Promise((resolve) => setTimeout(resolve, ms));
const event = (type: string, payload: Record<string, unknown> = {}): AgentEvent => ({ eventId: type, runId: "run", seq: 1, type, payload, createdAt: "2026-09-13" });

test("50 offline Agent events coalesce into one on-demand projection refresh", async () => {
    const refresh = mock(async () => {});
    const onError = mock(() => {});
    const sync = createAgentCanvasSync({ canvasId: "canvas", refresh, onError, batchMs: 0, refreshIntervalMs: 0 });
    for (let i = 0; i < 50; i++) {
        sync.receive(event("canvas_updated", { canvasId: "canvas" }));
        sync.receive(event("tool_failed", { toolName: "generate_media" }));
        sync.receive(event("run_failed"));
    }
    await sleep();
    sync.dispose();
    expect(refresh).toHaveBeenCalledTimes(1);
    expect(onError).not.toHaveBeenCalled();
});

test("in-flight refreshes never overlap; later invalidations produce one trailing refresh", async () => {
    let release!: () => void;
    let active = 0, peak = 0;
    const refresh = mock(async () => { peak = Math.max(peak, ++active); await new Promise<void>((resolve) => { release = resolve; }); active--; });
    const sync = createAgentCanvasSync({ canvasId: "canvas", refresh, onError: () => {}, batchMs: 0, refreshIntervalMs: 0 });
    sync.reconcile(); await sleep();
    for (let i = 0; i < 50; i++) sync.reconcile();
    expect(refresh).toHaveBeenCalledTimes(1);
    release(); await sleep();
    expect(refresh).toHaveBeenCalledTimes(2);
    release(); await sleep(); sync.dispose();
    expect(peak).toBe(1);
});

test("cleanup and other-canvas events cannot update the new canvas", async () => {
    const refresh = mock(async () => {});
    const sync = createAgentCanvasSync({ canvasId: "canvas", refresh, onError: () => {}, batchMs: 0, refreshIntervalMs: 0 });
    sync.receive(event("canvas_updated", { canvasId: "other" }));
    sync.receive(event("canvas_updated", { canvasId: "canvas" }));
    sync.dispose();
    await sleep();
    expect(refresh).not.toHaveBeenCalled();
});

const waitFor = async (condition: () => boolean, deadlineMs: number, stepMs = 5) => {
    const start = Date.now();
    while (Date.now() - start < deadlineMs) {
        if (condition()) return true;
        await new Promise((resolve) => setTimeout(resolve, stepMs));
    }
    return condition();
};

test("fallback snapshots obey the configured minimum refresh interval", async () => {
    const times: number[] = [];
    const sync = createAgentCanvasSync({ canvasId: "canvas", refresh: async () => { times.push(Date.now()); }, onError: () => {}, batchMs: 0, refreshIntervalMs: 100 });
    try {
        sync.reconcile();
        expect(await waitFor(() => times.length >= 1, 5000)).toBe(true);
        for (let index = 0; index < 50; index++) sync.reconcile();
        expect(await waitFor(() => times.length >= 2, 5000)).toBe(true);
    } finally {
        sync.dispose();
    }
    expect(times).toHaveLength(2);
    for (let index = 1; index < times.length; index++) {
        expect(times[index] - times[index - 1]).toBeGreaterThanOrEqual(100);
    }
});

test("canvas_undone always refreshes even when realtime channel is connected", async () => {
    const refresh = mock(async () => {});
    const sync = createAgentCanvasSync({ canvasId: "canvas", refresh, realtimeConnected: () => true, onError: () => {}, batchMs: 0, refreshIntervalMs: 0 });
    sync.receive(event("canvas_updated", { canvasId: "canvas" }));
    await sleep();
    expect(refresh).not.toHaveBeenCalled();
    sync.receive(event("canvas_undone", { canvasId: "canvas" }));
    await sleep();
    expect(refresh).toHaveBeenCalledTimes(1);
    sync.dispose();
});

test("director writes and director_open refresh the canvas; director reads do not", async () => {
    const refresh = mock(async () => {});
    const sync = createAgentCanvasSync({ canvasId: "canvas", refresh, onError: () => {}, batchMs: 0, refreshIntervalMs: 0 });
    sync.receive(event("tool_completed", { toolName: "director", arguments: JSON.stringify({ action: "read" }) }));
    await sleep();
    expect(refresh).not.toHaveBeenCalled();
    sync.receive(event("tool_completed", { toolName: "director", arguments: JSON.stringify({ action: "create_scene" }) }));
    await sleep();
    expect(refresh).toHaveBeenCalledTimes(1);
    sync.receive(event("director_open", { canvasId: "canvas", nodeId: "n", sceneId: "s", action: "apply_patch" }));
    await sleep();
    sync.dispose();
    expect(refresh).toHaveBeenCalledTimes(2);
});
