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

/**
 * consumer 事件驱动的完整投影安装（source="event"）。
 *
 * 纪律：不做整份三方 merge（event 分支禁止复用 rebaseCanvasLocalEdits）。按字段判定本地待同步：
 * 页面当前字段值 ≠ previous 同字段值 → 该字段是页面未落盘编辑，保留页面值；否则采用事件投影 project 值。
 * 无 previous（首次安装/无基线）时没有本地待同步证据，全部采用 project。last-writer 由后续既有保存链按字段回写。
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

    const snapshot: CanvasHistorySnapshot = {
        nodes: choose("nodes", editor.nodes, previousFields?.nodes, project.nodes),
        connections: choose("connections", editor.connections, previousFields?.connections, project.connections),
        chatSessions: choose("chatSessions", editor.chatSessions, previousFields?.chatSessions, project.chatSessions || []),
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
