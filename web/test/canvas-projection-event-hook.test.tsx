import { expect, test } from "bun:test";
import { Window } from "happy-dom";
import type { Root } from "react-dom/client";

import { canvasAppearanceForTheme, DEFAULT_CANVAS_BACKGROUND_MODE } from "../src/lib/canvas/canvas-appearance";
import type { CanvasProject } from "../src/stores/canvas/use-canvas-store";
import type { CanvasHistorySnapshot } from "../src/pages/canvas/use-canvas-history";
import { CanvasNodeType, type CanvasAssistantSession, type CanvasNodeData } from "../src/types/canvas";

const node = (id: string, title = id): CanvasNodeData => ({ id, type: CanvasNodeType.Text, title, position: { x: 0, y: 0 }, width: 100, height: 80 });
const session = (id: string, title: string): CanvasAssistantSession => ({ id, title, messages: [], createdAt: "2026-12-06", updatedAt: "2026-12-06" });
function project(patch: Partial<CanvasProject> = {}): CanvasProject {
    return {
        id: "canvas",
        revision: 1,
        title: "Canvas",
        createdAt: "2026-12-06",
        updatedAt: "2026-12-06",
        nodes: [node("base")],
        connections: [],
        chatSessions: [session("base", "Base session")],
        activeChatId: "base",
        appearance: canvasAppearanceForTheme("light"),
        backgroundMode: DEFAULT_CANVAS_BACKGROUND_MODE,
        showImageInfo: false,
        viewport: { x: 0, y: 0, k: 1 },
        previsScenes: [],
        ...patch,
    };
}

test("hook 级最小安装路径：事件安装更新 React 页面状态；本地 chatSessions 保留、远端 backgroundMode/activeChatId 采用", async () => {
    const dom = new Window({ url: "http://localhost/" });
    const globals = { window: dom, document: dom.document, navigator: dom.navigator, IS_REACT_ACT_ENVIRONMENT: true };
    const originals = new Map(Object.keys(globals).map((key) => [key, Object.getOwnPropertyDescriptor(globalThis, key)]));
    for (const [key, value] of Object.entries(globals)) Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
    let root: Root | undefined;
    let unmountRoot: (() => Promise<void>) | undefined;
    try {
        const { act, useRef, useState } = await import("react");
        const { createRoot } = await import("react-dom/client");
        const { installCanvasProjectionEvent } = await import("@/pages/canvas/install-canvas-projection-event");
        let pushEvent: ((project: CanvasProject, previous: CanvasProject | undefined) => void) | undefined;
        let pushLocalSession: (() => void) | undefined;
        const baseline = project();
        const firstRemote = project({ revision: 2, chatSessions: [session("remote", "Remote session")], activeChatId: "remote", backgroundMode: "lines", showImageInfo: true });

        function Harness({ initial }: { initial: CanvasProject }) {
            const [editor, setEditor] = useState<CanvasHistorySnapshot>(() => ({
                nodes: initial.nodes,
                connections: initial.connections,
                chatSessions: initial.chatSessions,
                activeChatId: initial.activeChatId,
                canvasAppearance: initial.appearance!,
                backgroundMode: initial.backgroundMode,
                showImageInfo: initial.showImageInfo,
                referenceFieldsVersion: initial.referenceFieldsVersion,
            }));
            const editorRef = useRef(editor);
            editorRef.current = editor;
            pushEvent = (nextProject, previous) => {
                const { snapshot } = installCanvasProjectionEvent({ previous, project: nextProject, editor: editorRef.current, fallbackTheme: "light" });
                editorRef.current = snapshot;
                setEditor(snapshot);
            };
            pushLocalSession = () => {
                const next = { ...editorRef.current, chatSessions: [session("local", "Local draft session")] };
                editorRef.current = next;
                setEditor(next);
            };
            return (
                <p>
                    {editor.chatSessions.map((item) => item.title).join(",")}|{editor.backgroundMode}|{editor.activeChatId}
                </p>
            );
        }

        root = createRoot(document.body);
        unmountRoot = async () => {
            await act(async () => root!.unmount());
        };
        await act(async () => root!.render(<Harness initial={baseline} />));
        expect(document.body.textContent).toBe("Base session|dots|base");

        await act(async () => pushEvent!(firstRemote, baseline));
        expect(document.body.textContent).toBe("Remote session|lines|remote");

        await act(async () => pushLocalSession!());
        expect(document.body.textContent).toBe("Local draft session|lines|remote");

        const secondRemote = project({ revision: 3, chatSessions: [session("remote2", "Second remote")], activeChatId: "remote2", backgroundMode: "blank" });
        await act(async () => pushEvent!(secondRemote, firstRemote));
        expect(document.body.textContent).toBe("Second remote,Local draft session|blank|remote2");
    } finally {
        if (unmountRoot) await unmountRoot();
        for (const [key, descriptor] of originals) {
            if (descriptor) Object.defineProperty(globalThis, key, descriptor);
            else Reflect.deleteProperty(globalThis, key);
        }
        dom.happyDOM.abort();
    }
});
