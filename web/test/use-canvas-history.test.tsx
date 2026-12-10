import { describe, expect, test } from "bun:test";
import { Window } from "happy-dom";
import type { Dispatch, SetStateAction } from "react";
import type { Root } from "react-dom/client";

import { canvasAppearanceForTheme } from "../src/lib/canvas/canvas-appearance";
import { applyCanvasHistoryPatch, createCanvasHistoryPatch, type CanvasHistorySnapshot } from "../src/pages/canvas/use-canvas-history";
import { CanvasNodeType, type CanvasAssistantSession, type CanvasConnection, type ContextMenuState, type CanvasNodeData } from "../src/types/canvas";

const appearance = canvasAppearanceForTheme("light");

function node(id: string, title: string, extra: Partial<CanvasNodeData> = {}): CanvasNodeData {
    return { id, type: CanvasNodeType.Text, title, position: { x: 0, y: 0 }, width: 100, height: 80, ...extra };
}

function snapshot(overrides: Partial<CanvasHistorySnapshot> = {}): CanvasHistorySnapshot {
    return { nodes: [], connections: [], chatSessions: [], activeChatId: null, canvasAppearance: appearance, backgroundMode: "dots", showImageInfo: false, ...overrides };
}

describe("canvas field-level history patch", () => {
    test("undo/redo only touch changed fields; unchanged fields and entities stay intact", () => {
        const before = snapshot({ nodes: [node("n1", "A", { metadata: { taskUpdatedAt: "t1" } }), node("n2", "keep")] });
        const after = snapshot({ nodes: [node("n1", "B", { metadata: { taskUpdatedAt: "t1" } }), before.nodes[1]] });
        const patch = createCanvasHistoryPatch(before, after)!;

        expect(patch.nodes?.length).toBe(1);
        expect(patch.nodes![0].id).toBe("n1");
        expect(patch.nodes![0].patch).toEqual({ title: "B" });
        expect(patch.nodes![0].before).toEqual({ title: "A" });
        expect(patch.connections).toBeUndefined();
        expect(patch.chatSessions).toBeUndefined();

        const undone = applyCanvasHistoryPatch(after, patch, "before");
        expect(undone.nodes[0].title).toBe("A");
        expect(undone.nodes[0].metadata).toBe(after.nodes[0].metadata);
        expect(undone.nodes[0].metadata).toEqual(before.nodes[0].metadata);
        expect(undone.nodes[1]).toBe(after.nodes[1]);
        expect(after.nodes[0].title).toBe("B");

        const redone = applyCanvasHistoryPatch(undone, patch, "after");
        expect(redone.nodes[0].title).toBe("B");
        expect(redone.nodes[1]).toBe(after.nodes[1]);
    });

    test("user scenario: A→B→C plus a new entity/field unwinds one patch at a time and replays to the same terminal state", () => {
        const base = node("n1", "甲");
        const s0 = snapshot({ nodes: [base, node("n2", "original")] });
        const s1 = snapshot({ nodes: [{ ...base, title: "乙" }, s0.nodes[1]] });
        const s2 = snapshot({ nodes: [{ ...base, title: "丙" }, s0.nodes[1]] });
        const s3 = snapshot({ nodes: [{ ...base, title: "丙" }, s0.nodes[1], node("n3", "新增")], showImageInfo: true });

        const p1 = createCanvasHistoryPatch(s0, s1)!;
        const p2 = createCanvasHistoryPatch(s1, s2)!;
        const p3 = createCanvasHistoryPatch(s2, s3)!;
        expect(p1.nodes).toEqual([{ id: "n1", patch: { title: "乙" }, before: { title: "甲" } }]);
        expect(p2.nodes).toEqual([{ id: "n1", patch: { title: "丙" }, before: { title: "乙" } }]);
        expect(p3.showImageInfo).toEqual({ before: false, after: true });
        expect(p3.nodes!.map((change) => change.id)).toEqual(["n3"]);

        const stack = [p1, p2, p3];
        let current = s3;
        current = applyCanvasHistoryPatch(current, stack.pop()!, "before");
        expect(current.nodes.map((item) => item.title)).toEqual(["丙", "original"]);
        expect(current.showImageInfo).toBe(false);
        current = applyCanvasHistoryPatch(current, stack.pop()!, "before");
        expect(current.nodes.map((item) => item.title)).toEqual(["乙", "original"]);
        current = applyCanvasHistoryPatch(current, stack.pop()!, "before");
        expect(current.nodes.map((item) => item.title)).toEqual(["甲", "original"]);

        for (const patch of [p1, p2, p3]) current = applyCanvasHistoryPatch(current, patch, "after");
        expect(current.nodes.map((item) => item.title)).toEqual(["丙", "original", "新增"]);
        expect(current.showImageInfo).toBe(true);
    });

    test("member add/remove and pure reorder restore exact order", () => {
        const a = node("A", "a");
        const b = node("B", "b");
        const c = node("C", "c");
        const before = snapshot({ nodes: [a, b, c] });
        const after = snapshot({ nodes: [b, node("A", "a2"), node("D", "d")] });
        const patch = createCanvasHistoryPatch(before, after)!;

        expect(patch.nodes!.map((change) => change.id).sort()).toEqual(["A", "C", "D"]);
        const carrier = patch.nodes!.find((change) => change.beforeOrder)!;
        expect(carrier.beforeOrder).toEqual(["A", "B", "C"]);
        expect(carrier.afterOrder).toEqual(["B", "A", "D"]);

        const undone = applyCanvasHistoryPatch(after, patch, "before");
        expect(undone.nodes.map((item) => item.id)).toEqual(["A", "B", "C"]);
        expect(undone.nodes[0].title).toBe("a");
        const redone = applyCanvasHistoryPatch(undone, patch, "after");
        expect(redone.nodes.map((item) => item.id)).toEqual(["B", "A", "D"]);
        expect(redone.nodes[1].title).toBe("a2");

        const reorder = createCanvasHistoryPatch(before, snapshot({ nodes: [c, a, b] }))!;
        expect(reorder.nodes!.length).toBe(1);
        expect(reorder.nodes![0].patch).toEqual({});
        expect(applyCanvasHistoryPatch(snapshot({ nodes: [c, a, b] }), reorder, "before").nodes.map((item) => item.id)).toEqual(["A", "B", "C"]);
    });

    test("nested dotted-path fields patch only the changed leaf", () => {
        const before = snapshot({ nodes: [node("n1", "T", { metadata: { taskUpdatedAt: "t1", generationOutputCount: 7 } })] });
        const after = snapshot({ nodes: [{ ...before.nodes[0], metadata: { taskUpdatedAt: "t2", generationOutputCount: 7 } }] });
        const patch = createCanvasHistoryPatch(before, after)!;

        expect(patch.nodes![0].patch).toEqual({ "metadata.taskUpdatedAt": "t2" });
        expect(patch.nodes![0].before).toEqual({ "metadata.taskUpdatedAt": "t1" });

        const undone = applyCanvasHistoryPatch(after, patch, "before");
        expect(undone.nodes[0].metadata).toEqual({ taskUpdatedAt: "t1", generationOutputCount: 7 });
        expect(undone.nodes[0].metadata).not.toBe(before.nodes[0].metadata);
        expect(after.nodes[0].metadata!.taskUpdatedAt).toBe("t2");
        const redone = applyCanvasHistoryPatch(undone, patch, "after");
        expect(redone.nodes[0].metadata).toEqual({ taskUpdatedAt: "t2", generationOutputCount: 7 });
    });

    test("bounded 50-step history stack: after step 51 the oldest patch is consolidated and no longer undoable", async () => {
        const dom = new Window({ url: "http://localhost/" });
        const globals = { window: dom, document: dom.document, navigator: dom.navigator, IS_REACT_ACT_ENVIRONMENT: true };
        const originals = new Map(Object.keys(globals).map((key) => [key, Object.getOwnPropertyDescriptor(globalThis, key)]));
        for (const [key, value] of Object.entries(globals)) Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
        let root: Root | undefined;
        let act: typeof import("react").act | undefined;
        try {
            const react = await import("react");
            act = react.act;
            const { useState } = react;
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
            await act!(async () => root!.render(<Harness />));
            await act!(async () => api.resetHistory(snapshot({ nodes: [node("n", "v0")] })));

            const delay = (ms: number) => new Promise<void>((resolve) => setTimeout(resolve, ms));
            for (let step = 1; step <= 51; step += 1) {
                await act!(async () => setNodes([node("n", `v${step}`)]));
                await act!(async () => delay(200));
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
});
