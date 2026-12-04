import { afterEach, describe, expect, test } from "bun:test";
import { fileURLToPath } from "node:url";
import { useThemeStore } from "../src/stores/use-theme-store";
import { useCanvasThemeStore } from "../src/stores/canvas/use-canvas-theme-store";
import { canvasAppearanceBaseTheme, canvasAppearanceForPreset, darkCanvasAppearance } from "../src/lib/canvas/canvas-appearance";

const workspaceBefore = useThemeStore.getState().theme;
const canvasBefore = useCanvasThemeStore.getState().theme;
afterEach(() => {
    useThemeStore.setState({ theme: workspaceBefore });
    useCanvasThemeStore.setState({ theme: canvasBefore, active: false });
});

describe("canvas theme ownership", () => {
    test("workspace and editor stay dark when old controls or remote preferences request light", () => {
        expect(useThemeStore.getInitialState().theme).toBe("dark");
        expect(useCanvasThemeStore.getInitialState().theme).toBe("dark");
        useThemeStore.getState().setTheme("light");
        useCanvasThemeStore.getState().setTheme("light");
        expect(useThemeStore.getState().theme).toBe("dark");
        expect(useCanvasThemeStore.getState().theme).toBe("dark");
    });
    test("editing the canvas theme never mutates the workspace preference", () => {
        useThemeStore.setState({ theme: "light" });
        useCanvasThemeStore.setState({ active: true });
        useCanvasThemeStore.getState().setTheme("dark");
        expect(useThemeStore.getState().theme).toBe("light");
        expect(useCanvasThemeStore.getState().theme).toBe("dark");
        useCanvasThemeStore.setState({ active: false });
        expect(useThemeStore.getState().theme).toBe("light");
    });
    test("restores both stores as dark even for old or corrupt persisted preferences", () => {
        // 在独立浏览器存储环境中走真实 persist 恢复，避免污染同进程的 DOM/SSR 测试。
        const result = Bun.spawnSync(
            [
                process.execPath,
                "--eval",
                `
                const values = new Map();
                globalThis.localStorage = {
                    getItem: key => values.get(key) ?? null,
                    setItem: (key, value) => values.set(key, value),
                    removeItem: key => values.delete(key),
                };
                globalThis.window = { localStorage };
                const { useThemeStore } = await import("./src/stores/use-theme-store.ts");
                const { useCanvasThemeStore } = await import("./src/stores/canvas/use-canvas-theme-store.ts");
                for (const theme of ["light", "dark", "invalid", null]) {
                    for (const [store, key] of [[useThemeStore, "yingce:theme_store"], [useCanvasThemeStore, "yingce:canvas-theme"]]) {
                        localStorage.setItem(key, JSON.stringify({ state: { theme, active: true }, version: 0 }));
                        await store.persist.rehydrate();
                        if (store.getState().theme !== "dark") throw new Error("restored non-dark theme");
                    }
                    if (useCanvasThemeStore.getState().active) throw new Error("restored transient route state");
                }
            `,
            ],
            { cwd: fileURLToPath(new URL("..", import.meta.url)) },
        );
        expect(result.stderr.toString()).toBe("");
        expect(result.exitCode).toBe(0);
    });
    test("rejects malformed canvas themes", () => {
        useCanvasThemeStore.setState({ theme: "dark", active: true });
        useCanvasThemeStore.getState().setTheme("invalid" as "light");
        expect(useCanvasThemeStore.getState().theme).toBe("dark");
    });
    test("persistence source contract excludes transient route state", async () => {
        const source = await Bun.file(new URL("../src/stores/canvas/use-canvas-theme-store.ts", import.meta.url)).text();
        expect(source).toContain("partialize: ({ theme }) => ({ theme })");
    });
    test("old light canvases display in dark mode without mutating the saved appearance", () => {
        const light = canvasAppearanceForPreset("pink");
        const before = structuredClone(light);
        const dark = darkCanvasAppearance(light);
        expect(canvasAppearanceBaseTheme(dark, "light")).toBe("dark");
        expect(light).toEqual(before);
        expect(dark.themeMemory?.light?.preset?.id).toBe("pink");
        expect(darkCanvasAppearance(dark)).toBe(dark);
    });
    test("bootstrap is dark before preferences or application scripts load", async () => {
        const html = await Bun.file(new URL("../index.html", import.meta.url)).text();
        expect(html).toContain('class="font-sans dark"');
        expect(html).toContain('style="color-scheme: dark"');
        expect(html).not.toContain('localStorage.getItem("yingce:theme_store")');
    });
});
