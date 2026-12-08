import { describe, expect, it } from "bun:test";
import type { AgentCapabilities, AgentBudgets } from "@/sdk/agent";
import { budgetDefaults, budgetsFromCapabilities, clampBudgetRequest, defaultPermissionModeOf, hasBudgets } from "@/lib/agent/agent-budget";

const budgets: AgentBudgets = {
    defaultPermissionMode: "request_approval",
    credits: { defaultMax: 200, min: 1, max: 500 },
    steps: { defaultMax: 12, max: 30 },
    generation: { maxTasksDefault: 4, maxTasksCeiling: 20, maxVideoSecondsDefault: 60, maxVideoSecondsCeiling: 300 },
};

const capabilities = (withBudgets: boolean): AgentCapabilities =>
    ({
        version: 4,
        permissionModes: ["auto", "request_approval"],
        contextScopes: [],
        skills: false,
        writeTools: true,
        availability: { configured: true, readyWorkers: 1, queueReason: "", reason: "" },
        ...(withBudgets ? { budgets } : {}),
    }) as AgentCapabilities;

describe("agent budget protocol extraction", () => {
    it("returns null when the server did not publish budgets (no fabricated fallback)", () => {
        expect(budgetsFromCapabilities(undefined)).toBeNull();
        expect(budgetsFromCapabilities(null)).toBeNull();
        expect(budgetsFromCapabilities(capabilities(false))).toBeNull();
        expect(hasBudgets(capabilities(false))).toBe(false);
        expect(hasBudgets(capabilities(true))).toBe(true);
    });

    it("extracts the published budgets and default permission mode verbatim", () => {
        expect(budgetsFromCapabilities(capabilities(true))).toEqual(budgets);
        expect(defaultPermissionModeOf(capabilities(true))).toBe("request_approval");
        expect(defaultPermissionModeOf(capabilities(false))).toBeUndefined();
    });

    it("reads panel defaults from the published protocol, never from local constants", () => {
        expect(budgetDefaults(capabilities(true))).toEqual({ maxCredits: 200, maxSteps: 12, maxGenerationTasks: 4, maxVideoSeconds: 60 });
        expect(budgetDefaults(capabilities(false))).toBeNull();
    });
});

describe("clampBudgetRequest", () => {
    it("returns null without a published budget protocol", () => {
        expect(clampBudgetRequest(capabilities(false), { maxCredits: 20, maxSteps: 12 })).toBeNull();
    });

    it("leaves unspecified fields undefined so the server keeps its own defaults", () => {
        expect(clampBudgetRequest(capabilities(true), {})).toEqual({});
    });

    it("clamps credits into [min, max] and steps/generation into [0, ceiling]", () => {
        expect(clampBudgetRequest(capabilities(true), { maxCredits: 9999, maxSteps: 999, maxGenerationTasks: 999, maxVideoSeconds: 9999 })).toEqual({
            maxCredits: 500,
            maxSteps: 30,
            maxGenerationTasks: 20,
            maxVideoSeconds: 300,
        });
        expect(clampBudgetRequest(capabilities(true), { maxCredits: 0.5, maxSteps: -3, maxGenerationTasks: -1, maxVideoSeconds: -10 })).toEqual({
            maxCredits: 1,
            maxSteps: 0,
            maxGenerationTasks: 0,
            maxVideoSeconds: 0,
        });
    });

    it("ignores NaN and infinity instead of propagating them into the request", () => {
        expect(clampBudgetRequest(capabilities(true), { maxCredits: Number.NaN, maxSteps: Number.POSITIVE_INFINITY })).toEqual({});
    });
});
