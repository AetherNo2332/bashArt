import { describe, expect, test } from "bun:test";
import { normalizeCanvasProject } from "../src/lib/canvas/canvas-document-normalization";
import { parseCanvasStorageDocument } from "../src/lib/canvas/canvas-storage-revision";
import type { CanvasProject } from "../src/stores/canvas/use-canvas-store";

describe("minimal API canvas entering the editor", () => {
    test("fills editor collections and preserves node model bindings across persistence", () => {
        const minimal = { id: "minimal", nodes: [{ id: "image-1", type: "image", metadata: { model: "model-a", channelModelKey: "image-model" } }], connections: [] };
        const normalized = normalizeCanvasProject(minimal as unknown as CanvasProject);
        expect(normalized.chatSessions).toEqual([]);
        expect(normalized.previsScenes).toEqual([]);
        expect(normalized.activeChatId).toBeNull();
        const restored = parseCanvasStorageDocument(JSON.stringify({ state: { projects: [minimal] } })).state.projects[0];
        expect(restored.nodes).toEqual(minimal.nodes);
        expect(restored.chatSessions).toEqual([]);
        expect(normalizeCanvasProject(restored)).toBe(restored);
    });

    for (const key of ["nodes", "connections", "chatSessions", "previsScenes"]) {
        test(`rejects malformed ${key} without silently losing data`, () => {
            expect(() => normalizeCanvasProject({ id: "bad", [key]: { saved: "data" } } as unknown as CanvasProject)).toThrow(`${key} 必须是数组`);
        });
    }
});
