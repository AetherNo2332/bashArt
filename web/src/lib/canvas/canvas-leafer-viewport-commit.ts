import { sameCanvasViewport, shouldRebaseCanvasRaster } from "@/lib/canvas/canvas-leafer-viewport";
import type { ViewportTransform } from "@/types/canvas";

export type CanvasLeaferViewportCommitAction = "none" | "preview" | "rebase" | "reset";

/**
 * 决定视口提交如何处理 Leafer backing store。
 *
 * 纯视口变化继续复用 CSS 预览变换，不触碰场景树、不重建连接路径，也不触发全量 forceRender；
 * 只有缩放比例越出缓存阈值时才需要重新栅格化。
 */
export function resolveCanvasLeaferViewportCommit(next: ViewportTransform, raster: ViewportTransform, hasPreview: boolean): CanvasLeaferViewportCommitAction {
    if (shouldRebaseCanvasRaster(next, raster)) return "rebase";
    if (!sameCanvasViewport(next, raster)) return "preview";
    return hasPreview ? "reset" : "none";
}
