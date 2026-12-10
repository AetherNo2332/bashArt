import { describe, expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";

function source(relativePath: string) {
    return readFileSync(resolve(import.meta.dir, relativePath), "utf8");
}

describe("R1 workspace route prefetch alignment", () => {
    test("canvas deep links warm canvasProject instead of returning early", () => {
        const modules = source("../src/routes/workspace-route-modules.ts");
        const canvasBranch = modules.slice(
            modules.indexOf('if (slug === "canvas" && segments.length > 1)'),
            modules.indexOf('if (slug === "projects" && segments.length > 1)'),
        );

        expect(canvasBranch).toContain('warm("canvasProject")');
        expect(modules).not.toContain('if (slug === "canvas" && segments.length > 1) return;');
        // 失败吞错与幂等仍由 warm() / preloadableLazy 保证，不能被本次改动绕开。
        expect(modules).toContain("void workspaceRoutePages[key].preload().catch(() => undefined)");
    });

    test("hydrator starts route prefetch before the auth round-trip, still after the i18n gate", () => {
        const hydrator = source("../src/components/auth/auth-session-hydrator.tsx");
        const main = source("../src/main.tsx");
        const effectStart = hydrator.indexOf("useEffect(() => {");
        const prefetch = hydrator.indexOf("preloadWorkspaceRoute(window.location.pathname)");
        const authCall = hydrator.indexOf("getAuthSession()");

        expect(prefetch).toBeGreaterThan(effectStart);
        expect(prefetch).toBeLessThan(authCall);
        expect(hydrator.indexOf("preloadWorkspaceRoute(window.location.pathname)", prefetch + 1)).toBe(-1);
        // main.tsx 先 await i18nReady 再 import application，hydrator 因此在 gate 之后才挂载。
        expect(main.indexOf("await i18nReady")).toBeLessThan(main.indexOf('import("./application")'));
    });

    test("canvas editor skips navigation prefetch without changing other workspace pages", () => {
        const layout = source("../src/layouts/user-layout.tsx");
        const effectStart = layout.indexOf("// 登录后空闲预取侧栏页面代码");
        const effectEnd = layout.indexOf("useLayoutEffect(() => {", effectStart);
        const effect = layout.slice(effectStart, effectEnd);

        expect(effect).toContain("if (canvasEditor) return;");
        expect(effect).toContain("preloadWorkspaceNavigationPages()");
        expect(effect).toContain("useCliTerminalStore.getState().reset()");
        expect(effect).toContain("[userId, canvasEditor]");
        expect(layout).toContain("const canvasEditor = /^\\/canvas\\/[^/]+(?:\\/|$)/.test(pathname);");
    });
});
