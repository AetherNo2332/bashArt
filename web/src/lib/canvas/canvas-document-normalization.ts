import { DEFAULT_CANVAS_BACKGROUND_MODE } from "@/lib/canvas/canvas-appearance";
import type { CanvasProject } from "@/stores/canvas/use-canvas-store";

// API documents may omit editor-only collections. Normalize them once when a
// document enters the editor; a malformed collection must remain an error.
export function normalizeCanvasProject(project: CanvasProject): CanvasProject {
    if (!project || typeof project !== "object" || Array.isArray(project)) throw new Error("画布文档无效");
    const defaults: Partial<CanvasProject> = {};
    for (const key of ["nodes", "connections", "chatSessions", "previsScenes"] as const) {
        if (project[key] === undefined) Object.assign(defaults, { [key]: [] });
        else if (!Array.isArray(project[key])) throw new Error(`画布 ${key} 必须是数组`);
    }
    if (project.activeChatId === undefined) defaults.activeChatId = null;
    if (project.viewport === undefined) defaults.viewport = { x: 0, y: 0, k: 1 };
    if (project.backgroundMode === undefined) defaults.backgroundMode = DEFAULT_CANVAS_BACKGROUND_MODE;
    if (project.showImageInfo === undefined) defaults.showImageInfo = false;
    return Object.keys(defaults).length ? { ...project, ...defaults } : project;
}
