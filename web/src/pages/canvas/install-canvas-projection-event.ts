import { canonicalize } from "json-canonicalize";

import { canvasAppearanceForTheme, DEFAULT_CANVAS_BACKGROUND_MODE, normalizeCanvasAppearance, type CanvasAppearance } from "@/lib/canvas/canvas-appearance";
import type { CanvasBackgroundMode, CanvasColorTheme } from "@/lib/canvas-theme";
import type { CanvasProject } from "@/stores/canvas/use-canvas-store";
import type { CanvasAssistantSession, CanvasConnection, CanvasNodeData } from "@/types/canvas";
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
};

export type CanvasProjectionField = "nodes" | "connections" | "chatSessions" | "activeChatId" | "canvasAppearance" | "backgroundMode" | "showImageInfo" | "referenceFieldsVersion";

export type CanvasProjectionEventInstallInput = {
    previous: CanvasProject | undefined;
    project: CanvasProject;
    editor: CanvasProjectionEditorState;
    fallbackTheme: CanvasColorTheme;
};

export type CanvasProjectionEventInstallResult = {
    /** 页面安装结果：被保留的本地待同步字段 + 事件投影字段。 */
    snapshot: CanvasHistorySnapshot;
    /** 事件投影的完整规范字段（全部取 project）：observedContentRef 用，任意本地待同步字段相对它仍是可回写 delta。 */
    projection: CanvasHistorySnapshot;
    /** 因「页面当前值 ≠ previous 同字段」而保留的字段（=本地待同步，安装不得覆盖）。 */
    preservedFields: CanvasProjectionField[];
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
    return { snapshot, projection, preservedFields };
}
