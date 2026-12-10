import { canonicalize } from "json-canonicalize";

import { applyCanvasChangeSet, type CanvasChangeSet } from "@/lib/canvas/canvas-changes";
import { canvasAppearanceForTheme, DEFAULT_CANVAS_BACKGROUND_MODE, normalizeCanvasAppearance, type CanvasAppearance } from "@/lib/canvas/canvas-appearance";
import type { CanvasBackgroundMode, CanvasColorTheme } from "@/lib/canvas-theme";
import type { CanvasProject } from "@/stores/canvas/use-canvas-store";
import type { CanvasAssistantSession, CanvasConnection, CanvasNodeData, ViewportTransform } from "@/types/canvas";
import type { CanvasHistorySnapshot } from "./use-canvas-history";

export type CanvasProjectionEditorState = {
    nodes: CanvasNodeData[];
    connections: CanvasConnection[];
    chatSessions: CanvasAssistantSession[];
    activeChatId: string | null;
    canvasAppearance: CanvasAppearance;
    backgroundMode: CanvasBackgroundMode;
    showImageInfo: boolean;
    referenceFieldsVersion?: number;
    /** 本地视口（页面 ref）；不进 CanvasHistorySnapshot，但仍属页面级草稿字段。 */
    viewport?: ViewportTransform;
};

export type CanvasProjectionField = "nodes" | "connections" | "chatSessions" | "activeChatId" | "canvasAppearance" | "backgroundMode" | "showImageInfo" | "referenceFieldsVersion" | "viewport";

export type CanvasProjectionEventInstallInput = {
    previous: CanvasProject | undefined;
    project: CanvasProject;
    editor: CanvasProjectionEditorState;
    fallbackTheme: CanvasColorTheme;
    /**
     * changes = 本次事件页级 delta（consumer 对构造 P 的那一页逐事件 changes 同源同序折叠），
     * 不是全量差异、也不是 WS canvas_changed 水位帧上的 changes。提供且 previous 存在时只在 delta
     * 触达范围内做脏字段判定，并复用 canvas-changes.ts 的 applyCanvasChangeSet 安装；缺省或 previous
     * 缺失（首次安装/reset）时仍走既有全量投影谓词。project 仍是完整远端投影，供 projection/observed 使用。
     */
    changes?: CanvasChangeSet;
};

export type CanvasProjectionEventInstallResult = {
    /** 页面安装结果：被保留的本地待同步字段 + 事件投影字段。 */
    snapshot: CanvasHistorySnapshot;
    /** 事件投影的完整规范字段（全部取 project）：observedContentRef 用，任意本地待同步字段相对它仍是可回写 delta。 */
    projection: CanvasHistorySnapshot;
    /** 因「页面当前值 ≠ previous 同字段」而保留的字段（=本地待同步，安装不得覆盖）。 */
    preservedFields: CanvasProjectionField[];
    /** 页面视口安装值：本地视口已编辑则保留，否则采用事件投影视口。 */
    viewport: ViewportTransform;
};

// 只比较字段语义值，不比较对象引用：页面 ref 与 previous 可能来自不同渲染批次但内容相同。
function sameFieldValue(left: unknown, right: unknown) {
    return left === right || canonicalize(left) === canonicalize(right);
}

type Identified = { id: string };

/**
 * 合并已标识实体数组：保留页面上未确认的新增/修改/删除，同时安装不冲突的远端变化。
 * 同一实体两侧都改时保留页面值，交给服务端按既有版本/CAS 裁决；这里不做字段级业务合并。
 */
function mergeIdentifiedArray<T extends Identified>(previous: T[], editor: T[], project: T[]): { value: T[]; preserved: boolean } {
    const previousById = new Map(previous.map((item) => [item.id, item]));
    const editorById = new Map(editor.map((item) => [item.id, item]));
    const changedIds = new Set<string>();
    for (const id of new Set([...previousById.keys(), ...editorById.keys()])) {
        const before = previousById.get(id);
        const current = editorById.get(id);
        if (!before || !current || !sameFieldValue(before, current)) changedIds.add(id);
    }
    const previousOrder = previous.map((item) => item.id).filter((id) => editorById.has(id));
    const editorOrder = editor.map((item) => item.id).filter((id) => previousById.has(id));
    const orderChanged = previousOrder.join("\u0000") !== editorOrder.join("\u0000");
    if (!changedIds.size && !orderChanged) return { value: project, preserved: false };

    const merged = new Map<string, T>();
    for (const item of project) {
        if (!changedIds.has(item.id)) {
            merged.set(item.id, item);
            continue;
        }
        const local = editorById.get(item.id);
        if (local) merged.set(item.id, local);
    }
    const projectIds = new Set(project.map((item) => item.id));
    for (const item of editor) {
        if (changedIds.has(item.id) && !projectIds.has(item.id)) merged.set(item.id, item);
    }

    const order = orderChanged ? [...editor.map((item) => item.id), ...project.map((item) => item.id)] : [...project.map((item) => item.id), ...editor.map((item) => item.id)];
    const seen = new Set<string>();
    const value = order.flatMap((id) => {
        if (seen.has(id)) return [];
        seen.add(id);
        const item = merged.get(id);
        return item ? [item] : [];
    });
    return { value, preserved: true };
}

// ChangeSet fields 的顶层键 → 页面脏字段谓词键；viewport 不随 delta 进入 history snapshot，
// 实体数组名由 entities 通道承载，二者都单独处理。
const CHANGE_SET_FIELD_TO_PROJECTION: Record<string, CanvasProjectionField> = {
    chatSessions: "chatSessions",
    activeChatId: "activeChatId",
    appearance: "canvasAppearance",
    canvasAppearance: "canvasAppearance",
    backgroundMode: "backgroundMode",
    showImageInfo: "showImageInfo",
    referenceFieldsVersion: "referenceFieldsVersion",
};

function dirtyIdentifiedIds<T extends Identified>(previous: T[], editor: T[]) {
    const previousById = new Map(previous.map((item) => [item.id, item]));
    const editorById = new Map(editor.map((item) => [item.id, item]));
    const ids = new Set<string>();
    for (const id of new Set([...previousById.keys(), ...editorById.keys()])) {
        const before = previousById.get(id);
        const current = editorById.get(id);
        if (!before || !current || !sameFieldValue(before, current)) ids.add(id);
    }
    const previousOrder = previous.map((item) => item.id).filter((id) => editorById.has(id));
    const editorOrder = editor.map((item) => item.id).filter((id) => previousById.has(id));
    const orderDirty = previousOrder.join("\u0000") !== editorOrder.join("\u0000");
    return { ids, orderDirty };
}

/**
 * 字段级增量安装（N3）：以页面当前值为基，只把 delta 中未被本地脏字段占用的映射交给
 * applyCanvasChangeSet；不比较 delta 未触达的字段，也不新造应用器。projection 仍取完整远端投影。
 * 调用方尚未传递 delta 时（sync/restore/旧 event 链）由 installCanvasProjectionEvent 走原全量路径。
 */
function installCanvasProjectionChangeSet(input: CanvasProjectionEventInstallInput & { changes: CanvasChangeSet; previous: CanvasProject }): CanvasProjectionEventInstallResult {
    const { previous, project, editor, fallbackTheme, changes } = input;
    const projectAppearance = project.appearance ? normalizeCanvasAppearance(project.appearance, fallbackTheme) : canvasAppearanceForTheme(fallbackTheme);
    const previousAppearance = previous.appearance ? normalizeCanvasAppearance(previous.appearance, fallbackTheme) : canvasAppearanceForTheme(fallbackTheme);
    const previousFields = {
        nodes: previous.nodes,
        connections: previous.connections,
        chatSessions: previous.chatSessions || [],
        activeChatId: previous.activeChatId || null,
        canvasAppearance: previousAppearance,
        backgroundMode: previous.backgroundMode || DEFAULT_CANVAS_BACKGROUND_MODE,
        showImageInfo: previous.showImageInfo || false,
        referenceFieldsVersion: previous.referenceFieldsVersion,
        viewport: previous.viewport,
    };
    const preservedFields: CanvasProjectionField[] = [];
    const editorValue = (field: CanvasProjectionField): unknown => {
        switch (field) {
            case "nodes": return editor.nodes;
            case "connections": return editor.connections;
            case "chatSessions": return editor.chatSessions;
            case "activeChatId": return editor.activeChatId;
            case "canvasAppearance": return editor.canvasAppearance;
            case "backgroundMode": return editor.backgroundMode;
            case "showImageInfo": return editor.showImageInfo;
            case "referenceFieldsVersion": return editor.referenceFieldsVersion;
            case "viewport": return editor.viewport;
        }
    };
    const isDirty = (field: CanvasProjectionField) => !sameFieldValue(editorValue(field), (previousFields as Record<string, unknown>)[field]);

    const nodesDirty = dirtyIdentifiedIds(previous.nodes, editor.nodes);
    const connectionsDirty = dirtyIdentifiedIds(previous.connections, editor.connections);
    const markPreserved = (field: CanvasProjectionField) => {
        if (!preservedFields.includes(field)) preservedFields.push(field);
    };
    const entities = (changes.entities || []).filter((change) => {
        const separator = change.key.indexOf(":");
        const prefix = separator > 0 ? change.key.slice(0, separator) : "";
        const id = separator > 0 ? change.key.slice(separator + 1) : "";
        if (prefix === "node" && nodesDirty.ids.has(id)) return (markPreserved("nodes"), false);
        if (prefix === "connection" && connectionsDirty.ids.has(id)) return (markPreserved("connections"), false);
        return true;
    });
    const fields: Record<string, { value?: unknown; delete?: boolean }> = {};
    for (const [key, change] of Object.entries(changes.fields || {})) {
        if (key === "viewport" || key === "nodes" || key === "connections") continue;
        const field = CHANGE_SET_FIELD_TO_PROJECTION[key];
        if (field && isDirty(field)) {
            markPreserved(field);
            continue;
        }
        fields[key] = change;
    }
    // 本地顺序已改时不安装远端顺序表；新建实体仍由 entities 通道追加，后续保存由服务端裁决。
    const nodeOrder = nodesDirty.orderDirty ? undefined : changes.nodeOrder;
    const connectionOrder = connectionsDirty.orderDirty ? undefined : changes.connectionOrder;
    if (nodeOrder === undefined && changes.nodeOrder !== undefined) markPreserved("nodes");
    if (connectionOrder === undefined && changes.connectionOrder !== undefined) markPreserved("connections");
    const filtered: CanvasChangeSet = {
        entities,
        ...(Object.keys(fields).length ? { fields } : {}),
        ...(nodeOrder !== undefined ? { nodeOrder } : {}),
        ...(connectionOrder !== undefined ? { connectionOrder } : {}),
        ...(changes.recreatedEntities ? { recreatedEntities: changes.recreatedEntities } : {}),
    };

    const base: CanvasProject = {
        ...previous,
        nodes: editor.nodes,
        connections: editor.connections,
        chatSessions: editor.chatSessions,
        activeChatId: editor.activeChatId,
        appearance: editor.canvasAppearance,
        backgroundMode: editor.backgroundMode,
        showImageInfo: editor.showImageInfo,
        referenceFieldsVersion: editor.referenceFieldsVersion,
        viewport: editor.viewport ?? previous.viewport ?? project.viewport,
    };
    const installed = applyCanvasChangeSet(base, filtered).project;
    const snapshot: CanvasHistorySnapshot = {
        nodes: installed.nodes,
        connections: installed.connections,
        chatSessions: installed.chatSessions || [],
        activeChatId: installed.activeChatId || null,
        canvasAppearance: installed.appearance ? normalizeCanvasAppearance(installed.appearance, fallbackTheme) : canvasAppearanceForTheme(fallbackTheme),
        backgroundMode: installed.backgroundMode || DEFAULT_CANVAS_BACKGROUND_MODE,
        showImageInfo: installed.showImageInfo || false,
        referenceFieldsVersion: installed.referenceFieldsVersion ?? undefined,
    };
    const projection: CanvasHistorySnapshot = {
        nodes: project.nodes,
        connections: project.connections,
        chatSessions: project.chatSessions || [],
        activeChatId: project.activeChatId || null,
        canvasAppearance: projectAppearance,
        backgroundMode: project.backgroundMode || DEFAULT_CANVAS_BACKGROUND_MODE,
        showImageInfo: project.showImageInfo || false,
        referenceFieldsVersion: project.referenceFieldsVersion,
    };
    // 视口沿用前批纳管谓词：本地视口 ≠ 基线则保留，否则取远端投影；不进 snapshot/确认基线。
    const editorViewport = editor.viewport;
    const viewport =
        editorViewport && !sameFieldValue(editorViewport, previousFields.viewport)
            ? (markPreserved("viewport"), editorViewport)
            : project.viewport;
    return { snapshot, projection, preservedFields, viewport };
}

/**
 * consumer 事件驱动的完整投影安装（source="event"）。
 *
 * 纪律：不做整份三方 merge（event 分支禁止复用 rebaseCanvasLocalEdits）。标量字段按值判定本地待同步；
 * 实体数组按 id 逐项保留页面新增/修改/删除并安装不冲突的远端变化。同一实体双侧冲突保留页面值，
 * 由后续保存链按既有服务端裁决处理。无 previous（首次安装/无基线）时全部采用 project。
 *
 * 返回的 snapshot 同时用于 observedContentRef 的完整更新，避免后续编辑回写携带旧的非节点字段覆盖 store。
 */
export function installCanvasProjectionEvent(input: CanvasProjectionEventInstallInput): CanvasProjectionEventInstallResult {
    const { previous, project, editor, fallbackTheme } = input;
    // 有本页 delta 且存在基线时走字段级增量安装；previous 缺失（首次/reset）或无 delta 时保持原全量投影谓词不变。
    if (input.changes && previous) return installCanvasProjectionChangeSet({ ...input, changes: input.changes, previous });
    const projectAppearance = project.appearance ? normalizeCanvasAppearance(project.appearance, fallbackTheme) : canvasAppearanceForTheme(fallbackTheme);
    const previousAppearance = previous ? (previous.appearance ? normalizeCanvasAppearance(previous.appearance, fallbackTheme) : canvasAppearanceForTheme(fallbackTheme)) : undefined;
    const previousFields = previous
        ? {
              nodes: previous.nodes,
              connections: previous.connections,
              chatSessions: previous.chatSessions || [],
              activeChatId: previous.activeChatId || null,
              canvasAppearance: previousAppearance!,
              backgroundMode: previous.backgroundMode || DEFAULT_CANVAS_BACKGROUND_MODE,
              showImageInfo: previous.showImageInfo || false,
              referenceFieldsVersion: previous.referenceFieldsVersion,
              viewport: previous.viewport,
          }
        : null;
    const preservedFields: CanvasProjectionField[] = [];
    const choose = <T>(field: CanvasProjectionField, editorValue: T, previousValue: T | undefined, projectValue: T): T => {
        if (previousFields && !sameFieldValue(editorValue, previousValue)) {
            preservedFields.push(field);
            return editorValue;
        }
        return projectValue;
    };
    const chooseEntities = <T extends Identified>(field: CanvasProjectionField, editorValue: T[], previousValue: T[] | undefined, projectValue: T[]): T[] => {
        if (!previousValue) return projectValue;
        const merged = mergeIdentifiedArray(previousValue, editorValue, projectValue);
        if (merged.preserved) preservedFields.push(field);
        return merged.value;
    };

    const snapshot: CanvasHistorySnapshot = {
        nodes: chooseEntities("nodes", editor.nodes, previousFields?.nodes, project.nodes),
        connections: chooseEntities("connections", editor.connections, previousFields?.connections, project.connections),
        chatSessions: chooseEntities("chatSessions", editor.chatSessions, previousFields?.chatSessions, project.chatSessions || []),
        activeChatId: choose("activeChatId", editor.activeChatId, previousFields?.activeChatId, project.activeChatId || null),
        canvasAppearance: choose("canvasAppearance", editor.canvasAppearance, previousFields?.canvasAppearance, projectAppearance),
        backgroundMode: choose("backgroundMode", editor.backgroundMode, previousFields?.backgroundMode, project.backgroundMode || DEFAULT_CANVAS_BACKGROUND_MODE),
        showImageInfo: choose("showImageInfo", editor.showImageInfo, previousFields?.showImageInfo, project.showImageInfo || false),
        referenceFieldsVersion: choose("referenceFieldsVersion", editor.referenceFieldsVersion, previousFields?.referenceFieldsVersion, project.referenceFieldsVersion),
    };
    // observed 必须是纯事件投影（与 sync/restore 同策略）：本地保留字段相对它保持 delta，
    // 既有 :432-442 回写才会把页面本地值写入 store；同时所有非节点字段都是新投影值，不会带旧值覆盖 store。
    const projection: CanvasHistorySnapshot = {
        nodes: project.nodes,
        connections: project.connections,
        chatSessions: project.chatSessions || [],
        activeChatId: project.activeChatId || null,
        canvasAppearance: projectAppearance,
        backgroundMode: project.backgroundMode || DEFAULT_CANVAS_BACKGROUND_MODE,
        showImageInfo: project.showImageInfo || false,
        referenceFieldsVersion: project.referenceFieldsVersion,
    };
    // 视口不进 history snapshot（不是文档编辑），但仍按同一页级谓词保护：页面 ref 与基线不同=本地拖动待同步。
    const editorViewport = editor.viewport;
    const viewport =
        editorViewport && previousFields && !sameFieldValue(editorViewport, previousFields.viewport)
            ? (preservedFields.push("viewport"), editorViewport)
            : project.viewport;
    return { snapshot, projection, preservedFields, viewport };
}
