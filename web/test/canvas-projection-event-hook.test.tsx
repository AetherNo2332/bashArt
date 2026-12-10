// PR189 D2 / P2-D2-09 + D2-15' evidence-class registration.
// This file = 1 case, and it is a BROWSER-UI EVIDENCE GAP class harness, NOT real UI/Web-Locks acceptance.
// It mounts a minimal React Harness (happy-dom + createRoot + act) that calls the real
// installCanvasProjectionEvent, but NOT the real useCanvasProjectLifecycle hook.
// Infeasible reason (concrete): use-canvas-project-lifecycle has no deps-injection seam and hard-imports
// production wiring (user-data-sync orchestration, canvas-realtime, canvas-event-authority-probe,
// canvas-edit-leases, api/skills, api/user-data) plus antd App.useApp() and react-router useNavigate;
// mounting it in bun would require mock.module() on those production modules = faking the lifecycle,
// and happy-dom provides no real navigator.locks / dual-tab browser UI. Per D2-15' this is registered,
// not pre-exempted. Substitute evidence (NOT a replacement claim): the production install chain
// (real consumer -> acceptProjection -> installCanvasProjectionEvent -> observed -> updateProject ->
// checkpoint -> reload) is covered in canvas-projection-event-install.test.ts, and the real-backend
// wiring script is web/scripts/pr189-d2-real-wiring.ts. Remaining gap: real dual-tab UI flow and
// real Web Locks mutual exclusion are unverified here.
// Count caliber: this file = 1 case; install file = 5 pure + 3 production-chain cases.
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

test("BROWSER-UI EVIDENCE GAP / small harness (NOT real hook, NOT Web Locks, NOT UI acceptance): react state updates via real installCanvasProjectionEvent; local chatSessions preserved, remote backgroundMode/activeChatId adopted", async () => {
    console.log("NOTE P2-D2-09/D2-15': browser-UI evidence gap harness; real useCanvasProjectLifecycle not mounted (no deps seam; hard production imports); real Web Locks + dual-tab UI unverified; substitute=install-chain test + real-wiring script");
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
