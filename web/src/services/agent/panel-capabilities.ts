import type { AgentCapabilities } from "@/sdk/agent";
import type { AgentPanelConfig, AgentPanelControl } from "./panel-config";

const PANEL_CONTROLS: AgentPanelControl[] = ["model", "reasoning", "skills", "contextUsage", "sendMode"];

/**
 * v4: overlay the server-declared panel surface onto the static business config.
 * Older servers omit `panel`; the static config is then returned untouched (v3 fallback).
 */
export function agentPanelConfigWithCapabilities(fallback: AgentPanelConfig, capabilities?: AgentCapabilities | null): AgentPanelConfig {
    const panel = capabilities?.panel;
    if (!panel) return fallback;
    const controls = { ...fallback.controls };
    for (const control of PANEL_CONTROLS) {
        const value = panel.controls?.[control];
        if (typeof value === "boolean") controls[control] = value;
    }
    return {
        ...fallback,
        agentDefinitionId: capabilities?.agentDefinitionId || fallback.agentDefinitionId,
        title: panel.title || fallback.title,
        placeholder: panel.placeholder || fallback.placeholder,
        welcome: panel.welcome || fallback.welcome,
        docking: panel.docking === "floating-and-docked" ? "floating-and-docked" : "floating",
        controls,
        // The panel only renders the episode target extension today; keep unknown slots inert.
        extensions: (panel.slots || []).filter((slot) => slot === "episode-target"),
    };
}
