import { expect, test } from "bun:test";
import { renderToStaticMarkup } from "react-dom/server";
import { StudioMascot } from "@/components/canvas/studio-mascot";
import { studioMascotState } from "@/lib/canvas/studio-mascot-state";
import type { CloudAgentMediaBatchProgress } from "@/lib/canvas/cloud-agent-media-batch";
import { applyAgentEvent } from "@/lib/canvas/cloud-agent-events";
import type { CloudAgentChatMessage } from "@/components/canvas/canvas-cloud-agent-chat-ui";
import type { AgentEvent } from "@/services/api/agent";
import type { Dispatch, SetStateAction } from "react";

const run = { id: "new", status: "running", userPrompt: "帮我设计剧本" };
const batch: CloudAgentMediaBatchProgress = { batchId: "b", mode: "video", phase: "running", total: 1, concurrency: 1, items: [{ index: 0, nodeId: "n", status: "submitted" }] };

test("creative intent selects the prop while real stop, approval and transport states override it", () => {
    expect(studioMascotState({ run, messages: [] })).toBe("writing");
    expect(studioMascotState({ run: { ...run, userPrompt: "按剧本设计分镜" }, messages: [] })).toBe("storyboard");
    expect(studioMascotState({ run: { ...run, userPrompt: "分镜的运镜如何安排" }, messages: [] })).toBe("camera");
    expect(studioMascotState({ run, messages: [], approvalPending: true })).toBe("approval");
    expect(studioMascotState({ run, messages: [], connectionStatus: "disconnected" })).toBe("syncing");
    for (const status of ["cancelled", "rejected"]) expect(studioMascotState({ run: { ...run, status }, messages: [] })).toBe("paused");
    expect(studioMascotState({ run: { ...run, status: "failed" }, messages: [] })).toBe("failed");
});

test("old-run media receipts cannot select the current pose; pending output cannot celebrate completion", () => {
    const msg = { role: "tool", text: "", runId: "old", mediaBatch: batch };
    expect(studioMascotState({ run, messages: [msg] })).toBe("writing");
    expect(studioMascotState({ run: { ...run, status: "completed" }, messages: [{ ...msg, runId: "new" }] })).toBe("generating");
    const failed: CloudAgentMediaBatchProgress = { ...batch, phase: "done", items: [{ ...batch.items[0], status: "failed" }] };
    expect(studioMascotState({ run: { ...run, status: "completed" }, messages: [{ ...msg, runId: "new", mediaBatch: failed }] })).toBe("failed");
    expect(studioMascotState({ run: { ...run, status: "completed" }, messages: [] })).toBe("completed");
});

test("tool receipts select actions from machine names, not from translated display text", () => {
    const msg = { role: "tool", runId: "new", text: "任意文案", detail: { toolName: "storyboard", status: "running" } };
    expect(studioMascotState({ run, messages: [msg] })).toBe("storyboard");
    expect(studioMascotState({ run, messages: [{ ...msg, detail: { ...msg.detail, status: "succeeded" } }] })).toBe("writing");
    expect(studioMascotState({ run: { ...run, runtimePhase: "waiting_compaction" }, messages: [msg] })).toBe("thinking");
});

test("writing uses actual frames and decorative copies do not create duplicate screen-reader announcements", () => {
    const writing = renderToStaticMarkup(<StudioMascot state="writing" paused />);
    expect(writing.match(/<image /g)).toHaveLength(4);
    expect(writing).toContain('data-paused="true"');
    expect(writing).toContain('aria-label="小造：剧本与文字创作"');
    expect(renderToStaticMarkup(<StudioMascot state="failed" decorative />)).not.toContain('role="img"');
    const queued = renderToStaticMarkup(<StudioMascot state="queued" />);
    expect(queued).not.toContain("已完成");
    expect(queued).not.toContain("%");
});

test("real lifecycle events carry scope into the mascot and a receipt ends the active tool pose", () => {
    let messages: CloudAgentChatMessage[] = [];
    const setMessages: Dispatch<SetStateAction<CloudAgentChatMessage[]>> = (value) => {
        messages = typeof value === "function" ? value(messages) : value;
    };
    const pending = { eventId: "evt-1", runId: "new", type: "tool_pending", payload: { toolName: "storyboard", callId: "call-1" } } as AgentEvent;
    applyAgentEvent(
        pending,
        setMessages,
        () => {},
        () => {},
    );
    expect(messages[0].runId).toBe("new");
    expect(studioMascotState({ run, messages })).toBe("storyboard");
    applyAgentEvent(
        { ...pending, eventId: "evt-2", type: "tool_completed" },
        setMessages,
        () => {},
        () => {},
    );
    expect(messages).toHaveLength(1);
    expect(studioMascotState({ run, messages })).toBe("writing");
    expect(studioMascotState({ run: { ...run, id: "other" }, messages })).toBe("writing");
});
