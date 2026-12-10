// F3 字段级 draft/undo 测试：纯函数 diff/get/set + CanvasFieldPatch 往返 +
// useCanvasHistory 50 步有界撤销。仅新增测试，不触碰生产代码。
import { expect, test } from "bun:test";
import { Window } from "happy-dom";
import type { Dispatch, SetStateAction } from "react";
import type { Root } from "react-dom/client";

import { diffCanvasFields, getByPath, setByPath, type CanvasFieldPatch } from "../src/lib/canvas/canvas-field-patch";
import { canvasAppearanceForTheme } from "../src/lib/canvas/canvas-appearance";
import type { CanvasHistorySnapshot } from "../src/pages/canvas/use-canvas-history";
import { CanvasNodeType, type CanvasAssistantSession, type CanvasConnection, type CanvasNodeData, type ContextMenuState } from "../src/types/canvas";

const appearance = canvasAppearanceForTheme("light");
const node = (id: string, title: string): CanvasNodeData => ({ id, type: CanvasNodeType.Text, title, position: { x: 0, y: 0 }, width: 100, height: 80 });
const snapshot = (overrides: Partial<CanvasHistorySnapshot> = {}): CanvasHistorySnapshot => ({
    nodes: [],
    connections: [],
    chatSessions: [],
    activeChatId: null,
    canvasAppearance: appearance,
    backgroundMode: "dots",
    showImageInfo: false,
    ...overrides,
});

test("F3-3 CanvasFieldPatch：嵌套字段只记变化叶子，patch/previous 可无损往返 draft↔undo", () => {
    const before = { title: "A", metadata: { prompt: "p1", nested: { a: 1, b: 2 } }, items: [1, 2] };
    const after = { title: "B", metadata: { prompt: "p1", nested: { a: 1, b: 3 } }, items: [2, 1] };
    const patch: CanvasFieldPatch = diffCanvasFields(before, after);

    expect(patch).toEqual({
        patch: { title: "B", "metadata.nested.b": 3, items: [2, 1] },
        previous: { title: "A", "metadata.nested.b": 2, items: [1, 2] },
    });

    let draft = structuredClone(before);
    for (const [path, value] of Object.entries(patch.patch)) draft = setByPath(draft, path, value);
    expect(draft).toEqual(after);
    for (const [path, value] of Object.entries(patch.previous)) draft = setByPath(draft, path, value);
    expect(draft).toEqual(before);

    expect(getByPath(after, "metadata.nested.b")).toBe(3);
    expect(getByPath(after, "metadata.missing.path")).toBeUndefined();
    expect(before.metadata.nested.b).toBe(2); // get/set 均不改源
    expect(after.items).toEqual([2, 1]);
});

test("F3-3 undefined→null 与数组当标量：删除字段可用 null 回写，数组不递归", () => {
    expect(diffCanvasFields({ a: 1, b: 2 }, { a: 1, b: undefined })).toEqual({ patch: { b: null }, previous: { b: 2 } });
    expect(diffCanvasFields({ obj: { z: 1, a: 2 } }, { obj: { a: 2, z: 1 } })).toEqual({ patch: {}, previous: {} });
    expect(diffCanvasFields({ tags: ["a", "b"] }, { tags: ["b", "a"] })).toEqual({ patch: { tags: ["b", "a"] }, previous: { tags: ["a", "b"] } });
    const source = { a: { b: 1 }, keep: 2 };
    const next = setByPath(source, "a.b", 9);
    expect(next).not.toBe(source);
    expect(source.a.b).toBe(1);
    expect(next.keep).toBe(2);
});

test("F3-3 50 步有界撤销：第 51 步后最早草稿不可再撤，undo 50 次停在 v1", async () => {
    const dom = new Window({ url: "http://localhost/" });
    const globals = { window: dom, document: dom.document, navigator: dom.navigator, IS_REACT_ACT_ENVIRONMENT: true };
    const originals = new Map(Object.keys(globals).map((key) => [key, Object.getOwnPropertyDescriptor(globalThis, key)]));
    for (const [key, value] of Object.entries(globals)) Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
    let root: Root | undefined;
    let act: typeof import("react").act | undefined;
    try {
        const react = await import("react");
        act = react.act;
        const { createElement, useState } = react;
        const { createRoot } = await import("react-dom/client");
        const { useCanvasHistory } = await import("../src/pages/canvas/use-canvas-history");
        type Api = ReturnType<typeof useCanvasHistory>;
        let api!: Api;
        let currentNodes: CanvasNodeData[] = [];
        let setNodes!: Dispatch<SetStateAction<CanvasNodeData[]>>;

        function Harness() {
            const [nodes, nodesSetter] = useState<CanvasNodeData[]>(() => [node("n", "v0")]);
            const [connections, setConnections] = useState<CanvasConnection[]>(() => []);
            const [chatSessions, setChatSessions] = useState<CanvasAssistantSession[]>(() => []);
            const [activeChatId, setActiveChatId] = useState<string | null>(null);
            const [canvasAppearance, setCanvasAppearance] = useState(appearance);
            const [backgroundMode, setBackgroundMode] = useState<"dots" | "lines" | "blank">("dots");
            const [showImageInfo, setShowImageInfo] = useState(false);
            const [selectedNodeIds, setSelectedNodeIds] = useState<Set<string>>(() => new Set());
            const [selectedConnectionId, setSelectedConnectionId] = useState<string | null>(null);
            const [contextMenu, setContextMenu] = useState<ContextMenuState | null>(null);
            currentNodes = nodes;
            setNodes = nodesSetter;
            api = useCanvasHistory({
                projectLoaded: true,
                nodes,
                connections,
                chatSessions,
                activeChatId,
                canvasAppearance,
                backgroundMode,
                showImageInfo,
                setNodes: nodesSetter,
                setConnections,
                setChatSessions,
                setActiveChatId,
                applyCanvasAppearance: setCanvasAppearance,
                setBackgroundMode,
                setShowImageInfo,
                setSelectedNodeIds,
                setSelectedConnectionId,
                setContextMenu,
            });
            return null;
        }

        root = createRoot(document.body);
        await act!(async () => root!.render(createElement(Harness)));
        await act!(async () => api.resetHistory(snapshot({ nodes: [node("n", "v0")] })));

        for (let step = 1; step <= 51; step += 1) {
            await act!(async () => setNodes([node("n", `v${step}`)]));
            await act!(async () => new Promise<void>((resolve) => setTimeout(resolve, 190)));
        }
        expect(currentNodes[0].title).toBe("v51");
        expect(api.getHistoryCleanupContext().history.past).toHaveLength(50);
        expect(api.getHistoryCleanupContext().history.future).toHaveLength(0);

        await act!(async () => {
            for (let step = 0; step < 50; step += 1) api.undoCanvas();
        });
        expect(currentNodes[0].title).toBe("v1");
        await act!(async () => api.undoCanvas());
        expect(currentNodes[0].title).toBe("v1");
    } finally {
        if (root) await act!(async () => root!.unmount());
        for (const [key, descriptor] of originals) {
            if (descriptor) Object.defineProperty(globalThis, key, descriptor);
            else Reflect.deleteProperty(globalThis, key);
        }
        dom.happyDOM.abort();
    }
}, 30000);
