import { useCallback, useEffect, useMemo, useRef, useState, type PointerEvent as ReactPointerEvent, type RefObject } from "react";

import { useTranslation } from "react-i18next";
import { canvasThemes } from "@/lib/canvas-theme";
import { visibleCanvasMinimapNodes } from "@/lib/canvas/canvas-frame";
import { subscribeCanvasViewportPreview } from "@/lib/canvas/canvas-live-viewport";
import { canvasMinimapViewportRect, drawCanvasMinimapBase, sameCanvasMinimapBaseInputs, type CanvasMinimapBaseInputs } from "@/lib/canvas/canvas-minimap-render";
import { useActiveTheme } from "@/stores/canvas/use-canvas-theme-store";
import { type CanvasNodeData, type ViewportTransform } from "@/types/canvas";

const MINIMAP_WIDTH = 240;
const MINIMAP_HEIGHT = 160;

type MinimapProps = {
    nodes: CanvasNodeData[];
    viewport: ViewportTransform;
    viewportSize: { width: number; height: number };
    canvasContainerRef?: RefObject<HTMLDivElement | null>;
    onViewportPreviewChange?: (viewport: ViewportTransform) => void;
    onViewportChange: (viewport: ViewportTransform) => void;
};

export function Minimap({ nodes, viewport, viewportSize, canvasContainerRef, onViewportPreviewChange, onViewportChange }: MinimapProps) {
    const theme = canvasThemes[useActiveTheme()];
    const containerRef = useRef<HTMLDivElement>(null);
    const canvasRef = useRef<HTMLCanvasElement>(null);
    const liveViewportRef = useRef(viewport);
    const { t } = useTranslation();
    const [isDragging, setIsDragging] = useState(false);
    const width = MINIMAP_WIDTH;
    const height = MINIMAP_HEIGHT;
    const displayNodes = useMemo(() => visibleCanvasMinimapNodes(nodes), [nodes]);
    const { worldBounds, scale, offset } = useMemo(() => {
        if (!displayNodes.length) return { worldBounds: { x: -500, y: -500, w: 1000, h: 1000 }, scale: 0.16, offset: { x: 40, y: 0 } };
        let minX = Infinity;
        let minY = Infinity;
        let maxX = -Infinity;
        let maxY = -Infinity;
        displayNodes.forEach((node) => {
            minX = Math.min(minX, node.position.x);
            minY = Math.min(minY, node.position.y);
            maxX = Math.max(maxX, node.position.x + node.width);
            maxY = Math.max(maxY, node.position.y + node.height);
        });
        minX -= 500;
        minY -= 500;
        maxX += 500;
        maxY += 500;
        const boundsWidth = Math.max(maxX - minX, 1);
        const boundsHeight = Math.max(maxY - minY, 1);
        const nextScale = Math.min(width / boundsWidth, height / boundsHeight);
        return {
            worldBounds: { x: minX, y: minY, w: boundsWidth, h: boundsHeight },
            scale: nextScale,
            offset: { x: (width - boundsWidth * nextScale) / 2, y: (height - boundsHeight * nextScale) / 2 },
        };
    }, [displayNodes, height, width]);
    const toMinimap = useCallback((worldX: number, worldY: number) => ({ x: (worldX - worldBounds.x) * scale + offset.x, y: (worldY - worldBounds.y) * scale + offset.y }), [offset.x, offset.y, scale, worldBounds.x, worldBounds.y]);
    const toWorld = useCallback((minimapX: number, minimapY: number) => ({ x: (minimapX - offset.x) / scale + worldBounds.x, y: (minimapY - offset.y) / scale + worldBounds.y }), [offset.x, offset.y, scale, worldBounds.x, worldBounds.y]);
    const viewportRectRef = useRef<HTMLDivElement>(null);
    const initialViewportRect = useMemo(() => canvasMinimapViewportRect(viewport, viewportSize, toMinimap), [toMinimap, viewport, viewportSize]);
    const baseInputs = useMemo<CanvasMinimapBaseInputs>(() => ({ nodes: displayNodes, toMinimap, viewportSize, theme }), [displayNodes, theme, toMinimap, viewportSize]);
    const lastBaseRef = useRef<CanvasMinimapBaseInputs | null>(null);
    // 保留同帧同值守卫：节点/主题/尺寸/映射/视口五项都未变时，底图和视口框都不写。
    const lastDrawnRef = useRef<{ inputs: CanvasMinimapBaseInputs; viewport: ViewportTransform } | null>(null);
    const drawBase = useCallback(() => {
        if (sameCanvasMinimapBaseInputs(lastBaseRef.current, baseInputs)) return;
        drawCanvasMinimapBase(canvasRef.current, baseInputs.nodes, baseInputs.toMinimap, baseInputs.theme);
        lastBaseRef.current = baseInputs;
    }, [baseInputs]);
    const updateViewportRect = useCallback(
        (nextViewport: ViewportTransform) => {
            liveViewportRef.current = nextViewport;
            drawBase();
            const last = lastDrawnRef.current;
            if (
                last &&
                last.inputs.nodes === baseInputs.nodes &&
                last.inputs.toMinimap === baseInputs.toMinimap &&
                last.inputs.viewportSize.width === baseInputs.viewportSize.width &&
                last.inputs.viewportSize.height === baseInputs.viewportSize.height &&
                last.inputs.theme === baseInputs.theme &&
                last.viewport.x === nextViewport.x &&
                last.viewport.y === nextViewport.y &&
                last.viewport.k === nextViewport.k
            )
                return;
            lastDrawnRef.current = { inputs: baseInputs, viewport: nextViewport };
            const rect = canvasMinimapViewportRect(nextViewport, baseInputs.viewportSize, baseInputs.toMinimap);
            const overlay = viewportRectRef.current;
            if (!overlay) return;
            overlay.style.left = `${rect.x}px`;
            overlay.style.top = `${rect.y}px`;
            overlay.style.width = `${rect.w}px`;
            overlay.style.height = `${rect.h}px`;
        },
        [baseInputs, drawBase],
    );

    useEffect(() => updateViewportRect(viewport), [updateViewportRect, viewport]);
    useEffect(() => {
        const canvasContainer = canvasContainerRef?.current;
        if (!canvasContainer) return;
        return subscribeCanvasViewportPreview(canvasContainer, updateViewportRect);
    }, [canvasContainerRef, updateViewportRect]);

    const updateViewportFromEvent = (event: ReactPointerEvent) => {
        const rect = containerRef.current?.getBoundingClientRect();
        if (!rect) return;
        const world = toWorld(event.clientX - rect.left, event.clientY - rect.top);
        const current = liveViewportRef.current;
        const next = { x: viewportSize.width / 2 - world.x * current.k, y: viewportSize.height / 2 - world.y * current.k, k: current.k };
        liveViewportRef.current = next;
        onViewportPreviewChange?.(next);
    };

    return (
        <div
            className="absolute bottom-[calc(var(--canvas-inset-y)+var(--space-16)+var(--space-10))] left-6 z-[var(--z-panel)] overflow-hidden rounded-lg shadow-2xl backdrop-blur-sm lg:bottom-[calc(var(--canvas-inset-y)+var(--space-12))]"
            style={{ width, height, background: theme.toolbar.panel }}
        >
            <div
                ref={containerRef}
                className="relative h-full w-full cursor-crosshair"
                onPointerDown={(event) => {
                    event.preventDefault();
                    event.currentTarget.setPointerCapture(event.pointerId);
                    setIsDragging(true);
                    updateViewportFromEvent(event);
                }}
                onPointerMove={(event) => {
                    if (isDragging) updateViewportFromEvent(event);
                }}
                onPointerUp={() => {
                    setIsDragging(false);
                    onViewportChange(liveViewportRef.current);
                }}
                onPointerCancel={() => {
                    setIsDragging(false);
                    onViewportChange(liveViewportRef.current);
                }}
            >
                <canvas ref={canvasRef} width={width} height={height} className="pointer-events-none block size-full" aria-label={t("canvasB.miniMap.label")} />
                <div
                    ref={viewportRectRef}
                    className="pointer-events-none absolute rounded-[var(--r-xs)]"
                    style={{
                        left: initialViewportRect.x,
                        top: initialViewportRect.y,
                        width: initialViewportRect.w,
                        height: initialViewportRect.h,
                        background: `${theme.node.activeStroke}12`,
                        boxShadow: `inset 0 0 0 1px ${theme.node.activeStroke}66`,
                    }}
                />
            </div>
        </div>
    );
}
