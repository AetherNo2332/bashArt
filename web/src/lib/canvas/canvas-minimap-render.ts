import { isFrameNode } from "@/lib/canvas/canvas-frame";
import type { CanvasTheme } from "@/lib/canvas-theme";
import { CanvasNodeType, type CanvasNodeData, type ViewportTransform } from "@/types/canvas";

export type MinimapViewportSize = { width: number; height: number };
export type MinimapRect = { x: number; y: number; w: number; h: number };
export type MinimapPoint = { x: number; y: number };

export type CanvasMinimapBaseInputs = {
    nodes: CanvasNodeData[];
    toMinimap: (worldX: number, worldY: number) => MinimapPoint;
    viewportSize: MinimapViewportSize;
    theme: CanvasTheme;
};

export function canvasMinimapViewportRect(viewport: ViewportTransform, viewportSize: MinimapViewportSize, toMinimap: CanvasMinimapBaseInputs["toMinimap"]): MinimapRect {
    const vx = -viewport.x / viewport.k;
    const vy = -viewport.y / viewport.k;
    const p1 = toMinimap(vx, vy);
    const p2 = toMinimap(vx + viewportSize.width / viewport.k, vy + viewportSize.height / viewport.k);
    return { x: p1.x, y: p1.y, w: Math.max(p2.x - p1.x, 4), h: Math.max(p2.y - p1.y, 4) };
}

export function sameCanvasMinimapBaseInputs(left: CanvasMinimapBaseInputs | null, right: CanvasMinimapBaseInputs) {
    return Boolean(
        left &&
            left.nodes === right.nodes &&
            left.toMinimap === right.toMinimap &&
            left.viewportSize.width === right.viewportSize.width &&
            left.viewportSize.height === right.viewportSize.height &&
            left.theme === right.theme,
    );
}

/** 只画节点底图；视口框由独立的 DOM 覆盖层承担，避免视口变化时重画全部节点。 */
export function drawCanvasMinimapBase(canvas: HTMLCanvasElement | null, nodes: CanvasNodeData[], toMinimap: CanvasMinimapBaseInputs["toMinimap"], theme: CanvasTheme) {
    if (!canvas) return;
    const context = canvas.getContext("2d");
    if (!context) return;
    context.clearRect(0, 0, canvas.width, canvas.height);
    for (const node of nodes) {
        const pos = toMinimap(node.position.x, node.position.y);
        const frame = isFrameNode(node);
        const color =
            node.type === CanvasNodeType.Image
                ? "#10b981"
                : node.type === CanvasNodeType.Video
                  ? "#f97316"
                  : node.type === CanvasNodeType.Audio
                    ? "#a855f7"
                    : node.type === CanvasNodeType.Config
                      ? "#60a5fa"
                      : node.type === CanvasNodeType.Skill
                        ? "#818cf8"
                        : frame
                          ? theme.frame.stroke
                          : theme.node.muted;
        const p2 = toMinimap(node.position.x + node.width, node.position.y + node.height);
        const rectWidth = Math.max(p2.x - pos.x, 2);
        const rectHeight = Math.max(p2.y - pos.y, 2);
        context.globalAlpha = frame ? 0.95 : 0.8;
        context.fillStyle = frame && !node.metadata?.frame?.collapsed ? "transparent" : color;
        context.strokeStyle = color;
        context.lineWidth = frame ? 1 : 0;
        if (context.fillStyle !== "transparent") context.fillRect(pos.x, pos.y, rectWidth, rectHeight);
        if (frame) context.strokeRect(pos.x, pos.y, rectWidth, rectHeight);
    }
    context.globalAlpha = 1;
}
