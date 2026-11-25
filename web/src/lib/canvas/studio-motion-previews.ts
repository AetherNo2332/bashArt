import type { ToolSummary } from "@/services/api/tools";

const STUDIO_MOTION_NAMES = new Set([
    "static_shot", "tilt_up", "tilt_down", "pan_left", "pan_right",
    "crane_up", "truck_left", "crane_down", "truck_right", "dolly_in",
    "dolly_out", "zoom_in", "zoom_out", "follow_tracking", "leading_tracking",
    "profile_tracking", "handheld_shot", "pov_shot", "steadicam_walkthrough",
    "slider_reveal", "foreground_wipe", "push_through", "whip_pan", "rack_focus",
    "crash_zoom", "dolly_zoom", "orbit_180", "ascending_orbit", "descending_orbit",
    "fpv_flythrough", "aerial_establishing", "drone_dive", "pull_away",
]);

// Presentation mapping also updates existing databases and favorites without
// modifying their IDs or prompts. User-created tools retain their own media.
export function resolveStudioToolMedia(tool: Pick<ToolSummary, "type" | "source" | "labelEn" | "cover" | "mediaUrl">) {
    if (tool.type === "motion" && tool.source === "builtin" && STUDIO_MOTION_NAMES.has(tool.labelEn)) {
        const path = `/studio-motion/v1/${tool.labelEn}`;
        return { cover: `${path}.webp`, mediaUrl: `${path}.mp4` };
    }
    return { cover: tool.cover, mediaUrl: tool.mediaUrl };
}
