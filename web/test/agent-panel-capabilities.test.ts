import { expect, test } from "bun:test";
import type { AgentCapabilities } from "@/sdk/agent";
import { canvasAgentPanelConfig, dramaAgentPanelConfig } from "@/services/agent/configs";
import { agentPanelConfigWithCapabilities } from "@/services/agent/panel-capabilities";

function capabilities(panel?: AgentCapabilities["panel"]): AgentCapabilities {
    return {
        version: panel ? 4 : 3,
        permissionModes: ["request_approval"],
        contextScopes: ["canvas"],
        skills: true,
        writeTools: true,
        availability: { configured: true, readyWorkers: 1, queueReason: "", reason: "" },
        ...(panel ? { panel } : {}),
    };
}

test("a v3 server keeps the static config untouched", () => {
    const resolved = agentPanelConfigWithCapabilities(canvasAgentPanelConfig, capabilities());
    expect(resolved).toBe(canvasAgentPanelConfig);
});

test("a v4 panel surface overrides presentation without touching identity", () => {
    const resolved = agentPanelConfigWithCapabilities(
        canvasAgentPanelConfig,
        capabilities({
            title: "Companion",
            placeholder: "say it",
            welcome: "hello",
            docking: "floating",
            controls: { model: false, reasoning: true, skills: true, contextUsage: false, sendMode: true },
            slots: [],
            contextScopes: ["canvas"],
        }),
    );
    expect(resolved.id).toBe("canvas");
    expect(resolved.title).toBe("Companion");
    expect(resolved.placeholder).toBe("say it");
    expect(resolved.welcome).toBe("hello");
    expect(resolved.docking).toBe("floating");
    expect(resolved.controls.model).toBe(false);
    expect(resolved.controls.contextUsage).toBe(false);
    expect(resolved.controls.reasoning).toBe(true);
    expect(resolved.extensions).toEqual([]);
});

test("only the episode target slot is projected into the legacy extension list", () => {
    const resolved = agentPanelConfigWithCapabilities(
        dramaAgentPanelConfig,
        capabilities({
            title: "Drama",
            placeholder: "p",
            welcome: "w",
            docking: "floating-and-docked",
            controls: { model: true, reasoning: true, skills: true, contextUsage: true, sendMode: true },
            slots: ["episode-target", "canvas-context"],
            contextScopes: [],
        }),
    );
    expect(resolved.extensions).toEqual(["episode-target"]);
    expect(resolved.docking).toBe("floating-and-docked");
});
