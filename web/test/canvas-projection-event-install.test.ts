import { describe, expect, test } from "bun:test";

import { canvasAppearanceForTheme, DEFAULT_CANVAS_BACKGROUND_MODE } from "../src/lib/canvas/canvas-appearance";
import { installCanvasProjectionEvent } from "../src/pages/canvas/install-canvas-projection-event";
import type { CanvasProject } from "../src/stores/canvas/use-canvas-store";
import { CanvasNodeType, type CanvasAssistantSession, type CanvasConnection, type CanvasNodeData } from "../src/types/canvas";

const node = (id: string, title = id): CanvasNodeData => ({ id, type: CanvasNodeType.Text, title, position: { x: 0, y: 0 }, width: 100, height: 80 });
const connection = (id: string, from: string, to: string): CanvasConnection => ({ id, fromNodeId: from, toNodeId: to });
const session = (id: string, title: string): CanvasAssistantSession => ({ id, title, messages: [], createdAt: "2026-12-06", updatedAt: "2026-12-06" });

function project(patch: Partial<CanvasProject> = {}): CanvasProject {
    return {
        id: "canvas",
        revision: 1,
        title: "Canvas",
        createdAt: "2026-12-06",
        updatedAt: "2026-12-06",
        nodes: [node("base")],
        connections: [connection("base-edge", "base", "base")],
        chatSessions: [session("base-session", "Base session")],
        activeChatId: "base-session",
        appearance: canvasAppearanceForTheme("light"),
        backgroundMode: DEFAULT_CANVAS_BACKGROUND_MODE,
        showImageInfo: false,
        referenceFieldsVersion: 1,
        viewport: { x: 0, y: 0, k: 1 },
        previsScenes: [],
        ...patch,
    };
}

const fallbackTheme = "light" as const;

describe("installCanvasProjectionEvent（source=event 完整投影安装）", () => {
    test("非节点字段事件：页面无本地编辑时完整采用 project（含 appearance/backgroundMode/chatSessions/activeChatId/showImageInfo/referenceFieldsVersion）", () => {
        const previous = project();
        const remote = project({
            revision: 2,
            nodes: [node("remote")],
            connections: [connection("remote-edge", "remote", "remote")],
            chatSessions: [session("remote-session", "Remote session")],
            activeChatId: "remote-session",
            appearance: canvasAppearanceForTheme("dark"),
            backgroundMode: "lines",
            showImageInfo: true,
            referenceFieldsVersion: 2,
        });
        const editor = {
            nodes: previous.nodes,
            connections: previous.connections,
            chatSessions: previous.chatSessions,
            activeChatId: previous.activeChatId,
            canvasAppearance: previous.appearance!,
            backgroundMode: previous.backgroundMode,
            showImageInfo: previous.showImageInfo,
            referenceFieldsVersion: previous.referenceFieldsVersion,
        };
        const { snapshot, preservedFields } = installCanvasProjectionEvent({ previous, project: remote, editor, fallbackTheme });
        expect(preservedFields).toEqual([]);
        expect(snapshot.nodes).toBe(remote.nodes);
        expect(snapshot.connections).toBe(remote.connections);
        expect(snapshot.chatSessions).toBe(remote.chatSessions);
        expect(snapshot.activeChatId).toBe("remote-session");
        expect(snapshot.backgroundMode).toBe("lines");
        expect(snapshot.showImageInfo).toBe(true);
        expect(snapshot.referenceFieldsVersion).toBe(2);
        expect(snapshot.canvasAppearance).toEqual(canvasAppearanceForTheme("dark"));
    });

    test("reset 语义：kind=reset 的完整投影同样安装非节点字段，页面快照与 project 一致", () => {
        const previous = project({ backgroundMode: "dots", showImageInfo: false, chatSessions: [session("before", "Before reset")] });
        const resetProject = project({
            revision: 9,
            nodes: [node("after-reset")],
            connections: [],
            chatSessions: [session("after", "After reset")],
            activeChatId: "after",
            appearance: canvasAppearanceForTheme("dark"),
            backgroundMode: "blank",
            showImageInfo: true,
            referenceFieldsVersion: 3,
        });
        const editor = {
            nodes: previous.nodes,
            connections: previous.connections,
            chatSessions: previous.chatSessions,
            activeChatId: previous.activeChatId,
            canvasAppearance: previous.appearance!,
            backgroundMode: previous.backgroundMode,
            showImageInfo: previous.showImageInfo,
            referenceFieldsVersion: previous.referenceFieldsVersion,
        };
        const { snapshot, preservedFields } = installCanvasProjectionEvent({ previous, project: resetProject, editor, fallbackTheme });
        expect(preservedFields).toEqual([]);
        expect(snapshot.chatSessions).toEqual(resetProject.chatSessions);
        expect(snapshot.backgroundMode).toBe("blank");
        expect(snapshot.showImageInfo).toBe(true);
        expect(snapshot.activeChatId).toBe("after");
        expect(snapshot.canvasAppearance).toEqual(canvasAppearanceForTheme("dark"));
    });

    test("debounce 未落盘本地编辑按字段保留：本地 chatSessions/appearance 不被事件覆盖，未编辑字段采用 project", () => {
        const previous = project();
        const localSessions = [session("local-session", "Local draft session")];
        const localAppearance = canvasAppearanceForTheme("dark");
        const remote = project({
            revision: 4,
            nodes: [node("remote-nodes")],
            chatSessions: [session("remote-session", "Remote session")],
            activeChatId: "remote-session",
            appearance: canvasAppearanceForTheme("light"),
            backgroundMode: "lines",
            showImageInfo: true,
        });
        const editor = {
            nodes: previous.nodes,
            connections: previous.connections,
            chatSessions: localSessions,
            activeChatId: "local-session",
            canvasAppearance: localAppearance,
            backgroundMode: previous.backgroundMode,
            showImageInfo: previous.showImageInfo,
            referenceFieldsVersion: previous.referenceFieldsVersion,
        };
        const { snapshot, preservedFields } = installCanvasProjectionEvent({ previous, project: remote, editor, fallbackTheme });
        expect(preservedFields.sort()).toEqual(["activeChatId", "canvasAppearance", "chatSessions"]);
        // 本地替换会话与远端新增会话不相交：两侧都保留，服务端在保存时裁决冲突。
        expect(snapshot.chatSessions).toEqual([...remote.chatSessions, ...localSessions]);
        expect(snapshot.activeChatId).toBe("local-session");
        expect(snapshot.canvasAppearance).toBe(localAppearance);
        // 未编辑字段采用远端：节点/连线/背景/图片信息。
        expect(snapshot.nodes).toBe(remote.nodes);
        expect(snapshot.backgroundMode).toBe("lines");
        expect(snapshot.showImageInfo).toBe(true);
    });

    test("实体数组逐项合并：本地改 A 时仍安装远端新增 B，不能把 B 当作本地删除", () => {
        const previous = project({ nodes: [node("a", "A"), node("b", "B")], connections: [], chatSessions: [] });
        const editor = {
            nodes: [node("a", "A-local"), node("b", "B")],
            connections: previous.connections,
            chatSessions: previous.chatSessions,
            activeChatId: previous.activeChatId,
            canvasAppearance: previous.appearance!,
            backgroundMode: previous.backgroundMode,
            showImageInfo: previous.showImageInfo,
            referenceFieldsVersion: previous.referenceFieldsVersion,
        };
        const remote = project({ revision: 2, nodes: [node("a", "A"), node("b", "B"), node("c", "C")], connections: [], chatSessions: [] });
        const { snapshot, projection } = installCanvasProjectionEvent({ previous, project: remote, editor, fallbackTheme });
        expect(snapshot.nodes.map((item) => [item.id, item.title])).toEqual([
            ["a", "A-local"],
            ["b", "B"],
            ["c", "C"],
        ]);
        expect(projection.nodes.map((item) => item.title)).toEqual(["A", "B", "C"]);
    });

    test("确认推进后本地节点编辑回写：安装快照已携带 project 非节点字段，回写不复活旧值", () => {
        const previous = project({ chatSessions: [session("old", "Old remote")], backgroundMode: "dots", showImageInfo: false });
        const remote = project({
            revision: 5,
            nodes: [node("remote-node")],
            chatSessions: [session("new", "New remote")],
            activeChatId: "new",
            appearance: canvasAppearanceForTheme("dark"),
            backgroundMode: "lines",
            showImageInfo: true,
        });
        const editor = {
            nodes: previous.nodes,
            connections: previous.connections,
            chatSessions: previous.chatSessions,
            activeChatId: previous.activeChatId,
            canvasAppearance: previous.appearance!,
            backgroundMode: previous.backgroundMode,
            showImageInfo: previous.showImageInfo,
            referenceFieldsVersion: previous.referenceFieldsVersion,
        };
        const { snapshot, projection } = installCanvasProjectionEvent({ previous, project: remote, editor, fallbackTheme });
        // observedContentRef 采用 projection：完整携带来 project 的非节点字段。
        expect(projection.chatSessions).toEqual(remote.chatSessions);
        expect(projection.backgroundMode).toBe("lines");
        expect(projection.showImageInfo).toBe(true);
        // 模拟随后一次本地节点编辑触发的既有回写（snapshot = 页面字段 + projection 基线；页面非节点字段已安装为 project 值）。
        const writeBack = { ...snapshot, nodes: [...snapshot.nodes, node("local-edit")] };
        expect(writeBack.chatSessions).toEqual(remote.chatSessions);
        expect(writeBack.chatSessions).not.toEqual(previous.chatSessions);
        expect(writeBack.backgroundMode).toBe("lines");
        expect(writeBack.showImageInfo).toBe(true);
        expect(writeBack.canvasAppearance).toEqual(canvasAppearanceForTheme("dark"));
    });
});
