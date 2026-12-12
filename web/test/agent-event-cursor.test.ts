import { describe, expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import { AGENT_EVENT_FRAME, agentEventCursor, agentEventFrame } from "@/lib/agent/agent-event-cursor";

const runId = "run-1";
const frame = (seq: number, overrides: Record<string, unknown> = {}) => ({ eventId: `run-1:${seq}`, runId, seq, type: "tool_completed", payload: {}, createdAt: "", ...overrides });
const cursorOf = (frameEvent: string | undefined, payload: unknown, currentCursor = 0) => agentEventCursor({ frameEvent, data: JSON.stringify(payload), runId, currentCursor });

describe("agent event cursor frame whitelist", () => {
    test("只有 agent_event 帧推进游标", () => {
        expect(AGENT_EVENT_FRAME).toBe("agent_event");
        expect(cursorOf("agent_event", frame(5))).toBe("5");
    });

    test("快照、错误与将来新增的带 seq 帧都不推进游标", () => {
        // 黑名单口径下这条会推进游标；白名单把它固定为不推进，避免两处客户端分叉。
        expect(cursorOf("run_snapshot", { ...frame(9), id: "run-1", status: "running" })).toBeUndefined();
        expect(cursorOf("error", frame(9))).toBeUndefined();
        expect(cursorOf("agent_event_delta", frame(9))).toBeUndefined();
        expect(cursorOf("message", frame(9))).toBeUndefined();
        expect(cursorOf(undefined, frame(9))).toBeUndefined();
    });
});

describe("agent event cursor payload validation", () => {
    test("载荷无法解析或不是对象时不推进游标", () => {
        const invalid = ["{broken", "", "null", "5", '"text"', "true", "[1,2,3]"];
        for (const data of invalid) {
            expect(agentEventCursor({ frameEvent: "agent_event", data, runId, currentCursor: 0 })).toBeUndefined();
        }
    });

    test("runId 不匹配时不推进游标", () => {
        expect(cursorOf("agent_event", frame(5, { runId: "run-2" }))).toBeUndefined();
        expect(cursorOf("agent_event", { ...frame(5), runId: undefined })).toBeUndefined();
    });

    test("seq 不是安全整数时不推进游标", () => {
        for (const seq of [1.5, "5", Number.NaN, Number.POSITIVE_INFINITY, Number.MAX_SAFE_INTEGER + 1, undefined, null, true]) {
            expect(cursorOf("agent_event", frame(5, { seq }))).toBeUndefined();
        }
    });

    test("重复或更旧的 seq 不推进游标", () => {
        expect(cursorOf("agent_event", frame(4), 4)).toBeUndefined();
        expect(cursorOf("agent_event", frame(3), 4)).toBeUndefined();
        expect(cursorOf("agent_event", frame(0), 0)).toBeUndefined();
        expect(cursorOf("agent_event", frame(5), 4)).toBe("5");
    });
});

describe("agent event frame acceptance", () => {
    test("接受时返回已解析事件与序号，供 onMessage 复用", () => {
        const payload = frame(7);
        const accepted = agentEventFrame({ frameEvent: "agent_event", data: payload, runId, currentCursor: 6 });
        expect(accepted?.seq).toBe(7);
        expect(accepted?.event).toBe(payload);
    });

    test("拒绝时返回 undefined，与游标口径完全一致", () => {
        expect(agentEventFrame({ frameEvent: "run_snapshot", data: frame(7), runId, currentCursor: 6 })).toBeUndefined();
        expect(agentEventFrame({ frameEvent: "agent_event", data: frame(7), runId, currentCursor: 7 })).toBeUndefined();
        expect(agentEventFrame({ frameEvent: "agent_event", data: null, runId, currentCursor: 0 })).toBeUndefined();
        expect(agentEventFrame({ frameEvent: "agent_event", data: frame(7, { runId: "other" }), runId, currentCursor: 0 })).toBeUndefined();
    });
});

describe("agent event cursor single implementation", () => {
    test("两个 Agent 客户端都调用共享规则，不再内联解析与三重校验", () => {
        for (const path of ["../src/services/api/agent.ts", "../src/sdk/agent/client.ts"] as const) {
            const source = readFileSync(new URL(path, import.meta.url), "utf8");
            expect(source).toContain("agentEventCursor(");
            expect(source).toContain("agentEventFrame(");
            expect(source).not.toContain("Number.isSafeInteger(event.seq)");
            expect(source).not.toContain("JSON.parse(message.data) as AgentEvent");
        }
    });
});
