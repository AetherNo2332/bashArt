import type { CanvasConnection, CanvasNodeData } from "@/types/canvas";
import type { CanvasChangeSet } from "../canvas-changes";

// P3 纯逻辑地基（设计定稿 §3.3 / §3.4 / §7.1）：kind 对齐现有字段粒度 wire 操作，
// origin 表达手势/来源；Action 是内部语义层，不进 HTTP 协议。本文件零运行时依赖。
// 真相在后端：interactionOnly / 未上传媒体字节不进 wire、不进 ActionJSON；
// idempotencyKey 即 mutationId，只透传与合并，任何地方都不重新生成。

/** wire 操作形态：逐字镜像 services/api/user-data.ts 的 CanvasOperation（字段粒度）。 */
export type CanvasWireOperation =
    | { type: "create_canvas"; id: string; patch?: Record<string, unknown> }
    | { type: "create_node"; node: CanvasNodeData }
    | { type: "patch_node"; id: string; patch: Record<string, unknown>; before?: Record<string, unknown> }
    | { type: "remove_node"; id: string; expected?: CanvasNodeData }
    | { type: "create_connection"; connection: CanvasConnection }
    | { type: "update_connection"; id: string; connection: CanvasConnection; expected: CanvasConnection }
    | { type: "remove_connection"; id: string; expected?: CanvasConnection }
    | {
          type: "set_field";
          field: "title" | "projectId" | "chatSessions" | "activeChatId" | "starterMode" | "appearance" | "backgroundMode" | "showImageInfo" | "previsScenes" | "timeline" | "idCounters" | "edgePresentation";
          value: unknown;
          beforeValue: unknown;
      };

export type CanvasWireOperationKind = CanvasWireOperation["type"];
export type CanvasSetFieldName = Extract<CanvasWireOperation, { type: "set_field" }>["field"];

/** 设计 §3.3 的 origin：editor / drag / connection / agent / event / undo。 */
export const CANVAS_ACTION_ORIGINS = ["editor", "drag", "connection", "agent", "event", "undo"] as const;
export type CanvasActionOrigin = (typeof CANVAS_ACTION_ORIGINS)[number];

/** 编辑租约：只透传，不在 P3 校验过期或发起请求。 */
export type CanvasActionLease = { nodeId: string; sessionId: string; expiresAt: string };

/** 交互态种类：viewport / selection / draft 由将来 coordinator 本地消化。 */
export type CanvasActionInteraction = "viewport" | "selection" | "draft";

type WireBody<K extends CanvasWireOperationKind> = Omit<Extract<CanvasWireOperation, { type: K }>, "type">;

/**
 * payload 按 kind 严格配对：wire kind 的 body 从 CanvasWireOperation 派生（create_canvas 的
 * id 取自 envelope.canvasId，避免双份身份）；order/apply_changes/interaction 是本地语义，
 * 不生成 wire 操作。
 */
export interface CanvasActionPayloadByKind {
    create_canvas: Omit<WireBody<"create_canvas">, "id">;
    create_node: WireBody<"create_node">;
    patch_node: WireBody<"patch_node">;
    remove_node: WireBody<"remove_node">;
    create_connection: WireBody<"create_connection">;
    update_connection: WireBody<"update_connection">;
    remove_connection: WireBody<"remove_connection">;
    set_field: WireBody<"set_field">;
    /** 服务端权威顺序，走 ChangeSet 应用而不是 wire 操作。 */
    order: { nodeOrder?: string[]; connectionOrder?: string[] };
    /** 后端事件投递的 ChangeSet；ChangeSet → CanvasAction 的落点。 */
    apply_changes: { changes: CanvasChangeSet };
    /** 纯交互态：只打标，不提交、不进日志。 */
    interaction: { interaction: CanvasActionInteraction; value?: unknown };
}

export type CanvasActionKind = keyof CanvasActionPayloadByKind;

export const CANVAS_ACTION_KINDS: readonly CanvasActionKind[] = ["create_canvas", "create_node", "patch_node", "remove_node", "create_connection", "update_connection", "remove_connection", "set_field", "order", "apply_changes", "interaction"];

export type CanvasActionBase = {
    canvasId: string;
    nodeId?: string;
    origin: CanvasActionOrigin;
    /** 只打标：reducer 保留语义，由 P4 coordinator 本地消化，translate 绝不提交。 */
    interactionOnly?: boolean;
    /** = mutationId；重试不换键，reducer 只透传与合并。 */
    idempotencyKey?: string;
    lease?: CanvasActionLease;
};

export type CanvasActionOf<K extends CanvasActionKind> = CanvasActionBase & { kind: K; payload: CanvasActionPayloadByKind[K] };

/** 设计 §3.3 的 CanvasAction 草案：kind + canvasId + nodeId? + payload + origin + 标记。 */
export type CanvasAction = { [K in CanvasActionKind]: CanvasActionOf<K> }[CanvasActionKind];
