import { describe, expect, test } from "bun:test";

import { resolveCanvasLeaferViewportCommit } from "../src/lib/canvas/canvas-leafer-viewport-commit";
import { canvasMinimapViewportRect, sameCanvasMinimapBaseInputs, type CanvasMinimapBaseInputs } from "../src/lib/canvas/canvas-minimap-render";
import { canvasThemes } from "../src/lib/canvas-theme";
import type { CanvasNodeData } from "../src/types/canvas";

const raster = { x: 100, y: 50, k: 1 };

describe("resolveCanvasLeaferViewportCommit", () => {
    test("纯平移提交复用预览栅格，不触发全量重绘", () => {
        expect(resolveCanvasLeaferViewportCommit({ x: 135, y: 50, k: 1 }, raster, true)).toBe("preview");
        expect(resolveCanvasLeaferViewportCommit({ x: 100, y: 78, k: 1 }, raster, false)).toBe("preview");
    });

    test("同视口只在预览残留时清理变换", () => {
        expect(resolveCanvasLeaferViewportCommit(raster, raster, false)).toBe("none");
        expect(resolveCanvasLeaferViewportCommit(raster, raster, true)).toBe("reset");
    });

    test("缩放比例越界才重建栅格", () => {
        expect(resolveCanvasLeaferViewportCommit({ x: 100, y: 50, k: 0.85 }, raster, true)).toBe("preview");
        expect(resolveCanvasLeaferViewportCommit({ x: 100, y: 50, k: 1.25 }, raster, true)).toBe("preview");
        expect(resolveCanvasLeaferViewportCommit({ x: 100, y: 50, k: 0.84 }, raster, true)).toBe("rebase");
        expect(resolveCanvasLeaferViewportCommit({ x: 100, y: 50, k: 1.26 }, raster, true)).toBe("rebase");
    });
});

describe("canvas minimap base inputs", () => {
    const toMinimap = (x: number, y: number) => ({ x: x / 4, y: y / 4 });
    const nodes = [{ id: "a" }] as unknown as CanvasNodeData[];
    const base: CanvasMinimapBaseInputs = {
        nodes,
        toMinimap,
        viewportSize: { width: 800, height: 600 },
        theme: canvasThemes.dark,
    };

    test("底图输入守卫只包含 nodes / theme / size / toMinimap", () => {
        expect(sameCanvasMinimapBaseInputs(base, { ...base })).toBe(true);
        expect(sameCanvasMinimapBaseInputs(null, base)).toBe(false);
        expect(sameCanvasMinimapBaseInputs(base, { ...base, nodes: [] })).toBe(false);
        expect(sameCanvasMinimapBaseInputs(base, { ...base, theme: canvasThemes.light })).toBe(false);
        expect(sameCanvasMinimapBaseInputs(base, { ...base, viewportSize: { width: 801, height: 600 } })).toBe(false);
        expect(sameCanvasMinimapBaseInputs(base, { ...base, toMinimap: (x, y) => ({ x: x / 5, y: y / 5 }) })).toBe(false);
    });

    test("视口框由纯函数按当前视口计算", () => {
        expect(canvasMinimapViewportRect({ x: -100, y: -50, k: 2 }, base.viewportSize, toMinimap)).toEqual({ x: 12.5, y: 6.25, w: 100, h: 75 });
        expect(canvasMinimapViewportRect({ x: -140, y: -50, k: 2 }, base.viewportSize, toMinimap)).toEqual({ x: 17.5, y: 6.25, w: 100, h: 75 });
    });
});
