import { Cloud, CloudFog, CloudRain, CloudSun, Snowflake, Sun } from "lucide-react";
import type { CSSProperties } from "react";

import { getAntThemeConfig } from "@/lib/app-theme";
import type { PrevisRenderMode, PrevisWeather } from "@/types/previs";

/** 顶部世界状态胶囊里的天气图标。 */
export function WorldStatusIcon({ weather }: { weather: PrevisWeather }) {
    const Icon = weather === "clear" ? Sun : weather === "cloudy" ? CloudSun : weather === "overcast" ? Cloud : weather === "snow" ? Snowflake : weather === "fog" ? CloudFog : CloudRain;
    return <Icon className="size-3.5" aria-hidden />;
}

/** 浅色 token：覆盖 canvas-previs-workbench.css 的深色默认值，面板为半透明白底配背景模糊。 */
export const PREVIS_LIGHT_TOKENS = {
    "--pd-s0": "#eef0f3",
    "--pd-s1": "rgba(255, 255, 255, 0.86)",
    "--pd-s2": "#f3f4f6",
    "--pd-s3": "#eaecef",
    "--pd-s4": "#e2e5e9",
    "--pd-s5": "#ffffff",
    "--pd-b0": "rgba(17, 24, 39, 0.07)",
    "--pd-b1": "rgba(17, 24, 39, 0.13)",
    "--pd-b2": "rgba(17, 24, 39, 0.24)",
    "--pd-t0": "#1d2026",
    "--pd-t1": "#5a616c",
    "--pd-t2": "#8b919b",
    "--pd-t3": "#b5bac2",
    "--pd-a0": "#1d2026",
    "--pd-a1": "#1d2026",
    "--pd-a-bg": "rgba(29, 32, 38, 0.06)",
    "--pd-a-bd": "rgba(29, 32, 38, 0.55)",
    "--pd-a-on": "#ffffff",
    "--pd-accent-rgb": "29 32 38",
    "--previs-accent": "#1d2026",
    "--pd-a-on-theme": "#ffffff",
    "--pd-a-bg-theme": "rgba(29, 32, 38, 0.06)",
    "--pd-a-bd-theme": "rgba(29, 32, 38, 0.55)",
    "--pd-shadow-raised": "0 1px 2px rgba(17, 24, 39, 0.06), 0 1px 3px rgba(17, 24, 39, 0.08)",
    "--pd-shadow-floating": "0 12px 32px rgba(17, 24, 39, 0.12), 0 2px 6px rgba(17, 24, 39, 0.06)",
} as CSSProperties;

/** 世界引擎固定使用浅色主题：白色悬浮面板压在世界视口上，不跟随应用暗色模式。 */
export const PREVIS_LIGHT_ANT_THEME = getAntThemeConfig(false);

/** 画轨迹期间视口点选不生效：模块级常量，避免每次渲染换引用。 */
export function ignoreViewportSelection() {}

/** 轨迹画给谁，提示条与提示语里叫什么。 */
export const PREVIS_TRAJECTORY_LABELS = { actor: "走位", object: "路径", camera: "运镜路径" } as const;

/** 渲染视图全集。实际可选项由当前模式的 capabilities.renderModes 过滤。 */
export const PREVIS_RENDER_MODE_LABELS: Array<{ label: string; value: PrevisRenderMode }> = [
    { label: "预览", value: "beauty" },
    { label: "彩色白膜", value: "clay" },
    { label: "骨骼", value: "pose" },
    { label: "深度", value: "depth" },
    { label: "法线", value: "normal" },
];
