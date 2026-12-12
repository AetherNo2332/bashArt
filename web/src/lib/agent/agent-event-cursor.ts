import type { AgentEvent } from "@/sdk/agent";

// Agent 运行事件流的续传游标规则：游标来源是运行事件的 seq，而不是 SSE 帧 id。
// 这里集中判定「哪一帧可以推进游标」以及「哪一帧可以作为事件投递」，
// 避免两个 Agent 客户端（services/api/agent.ts 与 sdk/agent/client.ts）各自维护一份口径。
// 帧类型采用白名单：只有 agent_event 携带权威 seq；run_snapshot、error 与将来新增的
// 帧类型一律不推进，否则新增一种带 seq 的帧就会让两处判定悄悄分叉。

/** 唯一允许推进续传游标的 SSE 帧类型。 */
export const AGENT_EVENT_FRAME = "agent_event";

export type AgentEventFrameInput = {
    /** SSE 帧的 event 字段；缺失或未知类型都不接受。 */
    frameEvent: string | undefined;
    /** 已解析的帧载荷；非对象、runId 不匹配或序号不可用时拒绝。 */
    data: unknown;
    /** 当前订阅绑定的运行 ID，用于拒绝其它运行的事件。 */
    runId: string;
    /** 已消费的序号；只有严格更新的 seq 才算新事件。 */
    currentCursor: number;
};

/** 已通过全部校验的运行事件及其权威序号。 */
export type AcceptedAgentEvent = { event: AgentEvent; seq: number };

/**
 * 判定单帧是否为可投递、可推进游标的运行事件。
 * 纯函数：不读写外部状态，解析后的载荷原样返回给调用方复用，避免二次解析。
 */
export function agentEventFrame(input: AgentEventFrameInput): AcceptedAgentEvent | undefined {
    if (input.frameEvent !== AGENT_EVENT_FRAME) return undefined;
    const value = input.data;
    if (typeof value !== "object" || value === null) return undefined;
    const event = value as AgentEvent;
    if (event.runId !== input.runId) return undefined;
    if (!Number.isSafeInteger(event.seq) || event.seq <= input.currentCursor) return undefined;
    return { event, seq: event.seq };
}

/**
 * 从原始 SSE 帧文本取续传游标，供 transport 的 cursorFrom 端口使用。
 * JSON 解析失败只表示本帧不推进游标，不能中断事件流。
 */
export function agentEventCursor(input: { frameEvent: string | undefined; data: string; runId: string; currentCursor: number }): string | undefined {
    let data: unknown;
    try {
        data = JSON.parse(input.data);
    } catch {
        return undefined;
    }
    const accepted = agentEventFrame({ frameEvent: input.frameEvent, data, runId: input.runId, currentCursor: input.currentCursor });
    return accepted ? String(accepted.seq) : undefined;
}
