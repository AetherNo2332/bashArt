import { applyCanvasChangeSet, type CanvasChangeSet } from "../canvas-changes";
import { normalizeCanvasProject } from "../canvas-document-normalization";
import { partitionCanvasActions } from "./reducer";
import type { CanvasAction, CanvasActionBase, CanvasActionLease, CanvasActionOf, CanvasActionOrigin, CanvasWireOperation } from "./types";

// 纯转译：CanvasAction ↔ wire CanvasOperation[]、ChangeSet → CanvasAction。
// effect 应用只有一条路：applyCanvasChangeSet（canvas-changes.ts:93）→ normalizeCanvasProject，
// 本模块不复制规范化、不 import store/service、不发请求。

export type CanvasActionProject = Parameters<typeof applyCanvasChangeSet>[0];

export type CanvasActionOptions = {
    canvasId: string;
    origin?: CanvasActionOrigin;
    /** = mutationId；只透传，不生成、不改写。 */
    idempotencyKey?: string;
    lease?: CanvasActionLease;
    interactionOnly?: boolean;
    nodeId?: string;
};

function actionBase(options: CanvasActionOptions): CanvasActionBase {
    return {
        canvasId: options.canvasId,
        ...(options.nodeId !== undefined ? { nodeId: options.nodeId } : {}),
        origin: options.origin ?? "editor",
        ...(options.interactionOnly === true ? { interactionOnly: true as const } : {}),
        ...(options.idempotencyKey !== undefined ? { idempotencyKey: options.idempotencyKey } : {}),
        ...(options.lease !== undefined ? { lease: options.lease } : {}),
    };
}

/** 单个 action → 单个 wire 操作。interactionOnly 与本地 ChangeSet 语义一律不产出 wire 操作。 */
export function canvasActionToOperation(action: CanvasAction): CanvasWireOperation | undefined {
    if (action.interactionOnly === true) return undefined;
    switch (action.kind) {
        case "create_canvas":
            return { type: "create_canvas", id: action.canvasId, ...(action.payload.patch !== undefined ? { patch: action.payload.patch } : {}) };
        case "create_node":
            return { type: "create_node", node: action.payload.node };
        case "patch_node":
            return { type: "patch_node", id: action.payload.id, patch: action.payload.patch, ...(action.payload.before !== undefined ? { before: action.payload.before } : {}) };
        case "remove_node":
            return { type: "remove_node", id: action.payload.id, ...(action.payload.expected !== undefined ? { expected: action.payload.expected } : {}) };
        case "create_connection":
            return { type: "create_connection", connection: action.payload.connection };
        case "update_connection":
            return { type: "update_connection", id: action.payload.id, connection: action.payload.connection, expected: action.payload.expected };
        case "remove_connection":
            return { type: "remove_connection", id: action.payload.id, ...(action.payload.expected !== undefined ? { expected: action.payload.expected } : {}) };
        case "set_field":
            // beforeValue 即使是 undefined 也显式保留键，保证往返不丢字段。
            return { type: "set_field", field: action.payload.field, value: action.payload.value, beforeValue: action.payload.beforeValue };
        default:
            return undefined;
    }
}

/** action 列表 → 待提交 wire operations（提交门禁复用 partitionCanvasActions）。 */
export function canvasActionsToOperations(actions: readonly CanvasAction[]): CanvasWireOperation[] {
    const operations: CanvasWireOperation[] = [];
    for (const action of partitionCanvasActions(actions).submittable) {
        const operation = canvasActionToOperation(action);
        if (operation !== undefined) operations.push(operation);
    }
    return operations;
}

/** wire 操作 → action：field / patch / before / expected 全部逐字段透传。 */
export function canvasOperationToAction(operation: CanvasWireOperation, options: CanvasActionOptions): CanvasAction {
    const base = actionBase(options);
    switch (operation.type) {
        case "create_canvas":
            return { ...base, kind: "create_canvas", payload: { patch: operation.patch } };
        case "create_node":
            return { ...base, kind: "create_node", nodeId: operation.node.id, payload: { node: operation.node } };
        case "patch_node":
            return { ...base, kind: "patch_node", nodeId: operation.id, payload: { id: operation.id, patch: operation.patch, before: operation.before } };
        case "remove_node":
            return { ...base, kind: "remove_node", nodeId: operation.id, payload: { id: operation.id, expected: operation.expected } };
        case "create_connection":
            return { ...base, kind: "create_connection", payload: { connection: operation.connection } };
        case "update_connection":
            return { ...base, kind: "update_connection", payload: { id: operation.id, connection: operation.connection, expected: operation.expected } };
        case "remove_connection":
            return { ...base, kind: "remove_connection", payload: { id: operation.id, expected: operation.expected } };
        case "set_field":
            return { ...base, kind: "set_field", payload: { field: operation.field, value: operation.value, beforeValue: operation.beforeValue } };
    }
}

/** ChangeSet → CanvasAction（kind=apply_changes，origin 默认 event）。 */
export function changeSetToCanvasAction(changes: CanvasChangeSet, options: CanvasActionOptions): CanvasActionOf<"apply_changes"> {
    return { ...actionBase({ ...options, origin: options.origin ?? "event" }), kind: "apply_changes", payload: { changes } };
}

/** 顺序数组 → CanvasAction（kind=order），走同一 ChangeSet 应用路径。 */
export function orderToCanvasAction(nodeOrder: string[] | undefined, connectionOrder: string[] | undefined, options: CanvasActionOptions): CanvasActionOf<"order"> {
    return { ...actionBase(options), kind: "order", payload: { ...(nodeOrder !== undefined ? { nodeOrder } : {}), ...(connectionOrder !== undefined ? { connectionOrder } : {}) } };
}

/** 本地 ChangeSet 语义 → CanvasChangeSet；wire 与交互态返回 undefined。 */
export function canvasActionToChangeSet(action: CanvasAction): CanvasChangeSet | undefined {
    if (action.kind === "apply_changes") return action.payload.changes;
    if (action.kind === "order") {
        const changes: CanvasChangeSet = { entities: [] };
        if (action.payload.nodeOrder !== undefined) changes.nodeOrder = action.payload.nodeOrder;
        if (action.payload.connectionOrder !== undefined) changes.connectionOrder = action.payload.connectionOrder;
        return changes;
    }
    return undefined;
}

export type CanvasActionProjection = {
    project: CanvasActionProject;
    /** 业务写请求：由 P4 coordinator 提交，P3 不发送。 */
    operations: CanvasWireOperation[];
    applied: number;
    ignored: number;
    changeSets: number;
};

/**
 * 本地投影：仅 apply_changes / order 经 applyCanvasChangeSet 应用，末尾统一走
 * normalizeCanvasProject；wire 操作只转译不本地应用（真相在后端）。interactionOnly 不进此投影。
 */
export function applyCanvasActionsToProject(project: CanvasActionProject, actions: readonly CanvasAction[]): CanvasActionProjection {
    const partition = partitionCanvasActions(actions);
    const operations = partition.submittable.map(canvasActionToOperation).filter((operation): operation is CanvasWireOperation => operation !== undefined);
    let next = project;
    let applied = 0;
    let ignored = 0;
    let changeSets = 0;
    for (const action of partition.localEffects) {
        const changes = canvasActionToChangeSet(action);
        if (changes === undefined) continue;
        const result = applyCanvasChangeSet(next, changes);
        next = result.project;
        applied += result.applied;
        ignored += result.ignored;
        changeSets += 1;
    }
    return { project: normalizeCanvasProject(next), operations, applied, ignored, changeSets };
}
