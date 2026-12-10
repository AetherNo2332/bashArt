import type { CanvasAction, CanvasActionBase, CanvasActionKind, CanvasActionOf, CanvasActionPayloadByKind, CanvasWireOperationKind } from "./types";

// 写侧聚合（设计 §7.1）：去重前中间态不进日志，只留聚合后的那一次提交。
// 纯函数：不持 store、不发请求、不生成 idempotencyKey/mutationId；同键只透传合并。

const WIRE_KINDS = new Set<CanvasActionKind>(["create_canvas", "create_node", "patch_node", "remove_node", "create_connection", "update_connection", "remove_connection", "set_field"]);
type CanvasWireAction = Extract<CanvasAction, { kind: CanvasWireOperationKind }>;

function isWireCanvasAction(action: CanvasAction): action is CanvasWireAction {
    return WIRE_KINDS.has(action.kind);
}

function nonEmpty(value: string | undefined): string | undefined {
    return typeof value === "string" && value.length > 0 ? value : undefined;
}

function hasBefore(payload: CanvasActionPayloadByKind["patch_node"]): boolean {
    return payload.before !== undefined;
}

/**
 * 聚合身份 = 画布 + 操作目标（kind + node/field/entity id）+ 幂等键。
 * 同一 mutationId 下的多个不同操作不互相吞掉（一批多条 op 共用 mutationId 是既有协议），
 * 同一操作重试则因身份与键都相同而合并为一条。
 */
function identityOf(action: CanvasAction): string {
    let target: string;
    switch (action.kind) {
        case "create_canvas":
            target = "create_canvas";
            break;
        case "create_node":
            target = `create_node:${action.payload.node.id}`;
            break;
        case "patch_node":
            target = `patch_node:${action.payload.id}`;
            break;
        case "remove_node":
            target = `remove_node:${action.payload.id}`;
            break;
        case "create_connection":
            target = `create_connection:${action.payload.connection.id}`;
            break;
        case "update_connection":
            target = `update_connection:${action.payload.id}`;
            break;
        case "remove_connection":
            target = `remove_connection:${action.payload.id}`;
            break;
        case "set_field":
            target = `set_field:${action.payload.field}`;
            break;
        case "order":
            target = "order";
            break;
        case "apply_changes":
            target = "apply_changes";
            break;
        case "interaction":
            target = `interaction:${action.payload.interaction}:${action.nodeId ?? ""}`;
            break;
    }
    return `${action.canvasId}|${target}|idem:${nonEmpty(action.idempotencyKey) ?? ""}`;
}

function mergeEnvelope(previous: CanvasActionBase, current: CanvasActionBase): CanvasActionBase {
    const idempotencyKey = nonEmpty(previous.idempotencyKey) ?? nonEmpty(current.idempotencyKey);
    const lease = previous.lease ?? current.lease;
    const nodeId = current.nodeId ?? previous.nodeId;
    return {
        canvasId: current.canvasId,
        ...(nodeId !== undefined ? { nodeId } : {}),
        // 来源取首次手势；business 与 interaction 合并时，business 语义由 interactionOnly 的 AND 规则胜出。
        origin: previous.origin,
        ...(previous.interactionOnly === true && current.interactionOnly === true ? { interactionOnly: true as const } : {}),
        ...(idempotencyKey !== undefined ? { idempotencyKey } : {}),
        ...(lease !== undefined ? { lease } : {}),
    };
}

function mergeSameKind(previous: CanvasAction, current: CanvasAction): CanvasAction {
    const envelope = mergeEnvelope(previous, current);
    switch (current.kind) {
        case "create_canvas": {
            const prev = previous as CanvasActionOf<"create_canvas">;
            const hasPatch = prev.payload.patch !== undefined || current.payload.patch !== undefined;
            return { ...envelope, kind: "create_canvas", payload: hasPatch ? { patch: { ...prev.payload.patch, ...current.payload.patch } } : {} };
        }
        case "create_node":
            return { ...envelope, kind: "create_node", payload: { node: current.payload.node } };
        case "patch_node": {
            const prev = previous as CanvasActionOf<"patch_node">;
            const payload: CanvasActionPayloadByKind["patch_node"] = {
                id: current.payload.id,
                patch: { ...prev.payload.patch, ...current.payload.patch },
            };
            if (hasBefore(prev.payload) || hasBefore(current.payload)) payload.before = { ...current.payload.before, ...prev.payload.before };
            return { ...envelope, kind: "patch_node", payload };
        }
        case "remove_node": {
            const prev = previous as CanvasActionOf<"remove_node">;
            return { ...envelope, kind: "remove_node", payload: { id: current.payload.id, ...((prev.payload.expected ?? current.payload.expected) ? { expected: prev.payload.expected ?? current.payload.expected } : {}) } };
        }
        case "create_connection":
            return { ...envelope, kind: "create_connection", payload: { connection: current.payload.connection } };
        case "update_connection": {
            const prev = previous as CanvasActionOf<"update_connection">;
            return { ...envelope, kind: "update_connection", payload: { id: current.payload.id, connection: current.payload.connection, expected: prev.payload.expected ?? current.payload.expected } };
        }
        case "remove_connection": {
            const prev = previous as CanvasActionOf<"remove_connection">;
            return { ...envelope, kind: "remove_connection", payload: { id: current.payload.id, ...((prev.payload.expected ?? current.payload.expected) ? { expected: prev.payload.expected ?? current.payload.expected } : {}) } };
        }
        case "set_field": {
            const prev = previous as CanvasActionOf<"set_field">;
            return {
                ...envelope,
                kind: "set_field",
                payload: { field: current.payload.field, value: current.payload.value, beforeValue: prev.payload.beforeValue !== undefined ? prev.payload.beforeValue : current.payload.beforeValue },
            };
        }
        case "order": {
            const prev = previous as CanvasActionOf<"order">;
            const payload: CanvasActionPayloadByKind["order"] = {};
            if (current.payload.nodeOrder !== undefined || prev.payload.nodeOrder !== undefined) payload.nodeOrder = current.payload.nodeOrder ?? prev.payload.nodeOrder;
            if (current.payload.connectionOrder !== undefined || prev.payload.connectionOrder !== undefined) payload.connectionOrder = current.payload.connectionOrder ?? prev.payload.connectionOrder;
            return { ...envelope, kind: "order", payload };
        }
        case "apply_changes":
            return { ...envelope, kind: "apply_changes", payload: { changes: current.payload.changes } };
        case "interaction": {
            const prev = previous as CanvasActionOf<"interaction">;
            const value = current.payload.value !== undefined ? current.payload.value : prev.payload.value;
            return { ...envelope, kind: "interaction", payload: value !== undefined ? { interaction: current.payload.interaction, value } : { interaction: current.payload.interaction } };
        }
    }
}

/** 纯 reducer：保序合并（首次位置、末次 payload），不修改入参。 */
export function reduceActions(actions: readonly CanvasAction[]): CanvasAction[] {
    const reduced: CanvasAction[] = [];
    const byIdentity = new Map<string, number>();
    for (const action of actions) {
        const key = identityOf(action);
        const index = byIdentity.get(key);
        if (index === undefined) {
            byIdentity.set(key, reduced.length);
            reduced.push(action);
            continue;
        }
        reduced[index] = mergeSameKind(reduced[index], action);
    }
    return reduced;
}

export type CanvasActionPartition = {
    /** 可转 wire 操作并提交后端（interactionOnly 绝不入此列）。 */
    submittable: CanvasAction[];
    /** 纯交互态：保留语义，由 P4 coordinator 本地消化，不提交、不进 ActionJSON。 */
    interactionOnly: CanvasAction[];
    /** 服务端权威 ChangeSet：经 applyCanvasChangeSet 本地应用，不回写 wire。 */
    localEffects: CanvasAction[];
};

/** 提交门禁：P3 只打标与分流，不丢弃交互态语义。 */
export function partitionCanvasActions(actions: readonly CanvasAction[]): CanvasActionPartition {
    const partition: CanvasActionPartition = { submittable: [], interactionOnly: [], localEffects: [] };
    for (const action of actions) {
        if (action.interactionOnly === true || action.kind === "interaction") partition.interactionOnly.push(action);
        else if (action.kind === "order" || action.kind === "apply_changes") partition.localEffects.push(action);
        else if (isWireCanvasAction(action)) partition.submittable.push(action);
    }
    return partition;
}
