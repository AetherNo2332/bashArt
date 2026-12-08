// Agent 预算规则：真相源是服务端下发的 capabilities.budgets（SDK AgentBudgets 契约）。
// 本模块只做「安全提取 + 按服务端边界钳制」的纯规则，不含任何业务默认值。
// 任何 fallback 数值都必须由调用方决定，否则会把硬编码换个地方重生（见 D-FE-10）。
import type { AgentBudgets, AgentCapabilities, AgentPermissionMode } from "@/sdk/agent";

export type { AgentBudgets, AgentPermissionMode } from "@/sdk/agent";

/** 用户可调的运行预算意图；字段对应请求体 budget，但不含任何默认值。 */
export type AgentBudgetInput = {
    maxCredits?: number;
    maxSteps?: number;
    maxGenerationTasks?: number;
    maxVideoSeconds?: number;
};

/** 钳制后的请求体 budget，字段名与 AgentRunRequest.budget 一致。 */
export type AgentBudgetRequest = {
    maxCredits?: number;
    maxSteps?: number;
    maxGenerationTasks?: number;
    maxVideoSeconds?: number;
};

// 只过滤非有限数；负数交给 clamp 收敛到下界，不能在这里丢弃，
// 否则预算滑块拖到负数时会被当成「未提供」而让后端套用默认值。
function finiteNumber(value: unknown): number | undefined {
    return typeof value === "number" && Number.isFinite(value) ? value : undefined;
}

function clamp(value: number | undefined, min: number, max: number): number | undefined {
    if (value === undefined) return undefined;
    return Math.min(max, Math.max(min, value));
}

/**
 * 从服务端 capabilities 安全取出预算协议。
 * 旧服务端未下发 budgets 时返回 null——调用方必须显式决定降级策略，
 * 不能在此处伪造默认值，否则制造第二真相。
 */
export function budgetsFromCapabilities(capabilities?: AgentCapabilities | null): AgentBudgets | null {
    return capabilities?.budgets ?? null;
}

/** 服务端是否声明了预算协议（用于面板判断是否展示预算控件）。 */
export function hasBudgets(capabilities?: AgentCapabilities | null): boolean {
    return budgetsFromCapabilities(capabilities) !== null;
}

/** 服务端声明的默认权限模式；未下发预算时返回 undefined，交由调用方降级。 */
export function defaultPermissionModeOf(capabilities?: AgentCapabilities | null): AgentPermissionMode | undefined {
    return budgetsFromCapabilities(capabilities)?.defaultPermissionMode;
}

/**
 * 把一次运行请求的预算意图钳制到服务端下发的边界内。
 * - credits：限制在 [credits.min, credits.max]
 * - steps：限制在 [0, steps.max]
 * - generation tasks：限制在 [0, generation.maxTasksCeiling]
 * - video seconds：限制在 [0, generation.maxVideoSecondsCeiling]
 * 未提供的字段保持 undefined（让后端用自己的默认值），不下发伪造的 0。
 * 无 budgets 协议时返回 null，调用方决定降级。
 */
export function clampBudgetRequest(capabilities: AgentCapabilities | null | undefined, input: AgentBudgetInput): AgentBudgetRequest | null {
    const budgets = budgetsFromCapabilities(capabilities);
    if (!budgets) return null;
    const result: AgentBudgetRequest = {};
    const credits = clamp(finiteNumber(input.maxCredits), budgets.credits.min, budgets.credits.max);
    if (credits !== undefined) result.maxCredits = credits;
    const steps = clamp(finiteNumber(input.maxSteps), 0, budgets.steps.max);
    if (steps !== undefined) result.maxSteps = steps;
    const tasks = clamp(finiteNumber(input.maxGenerationTasks), 0, budgets.generation.maxTasksCeiling);
    if (tasks !== undefined) result.maxGenerationTasks = tasks;
    const seconds = clamp(finiteNumber(input.maxVideoSeconds), 0, budgets.generation.maxVideoSecondsCeiling);
    if (seconds !== undefined) result.maxVideoSeconds = seconds;
    return result;
}

/** 面板预算控件的初始值：取服务端 defaultMax，缺失则返回 undefined（调用方降级）。 */
export function budgetDefaults(capabilities?: AgentCapabilities | null): { maxCredits?: number; maxSteps?: number; maxGenerationTasks?: number; maxVideoSeconds?: number } | null {
    const budgets = budgetsFromCapabilities(capabilities);
    if (!budgets) return null;
    return {
        maxCredits: budgets.credits.defaultMax,
        maxSteps: budgets.steps.defaultMax,
        maxGenerationTasks: budgets.generation.maxTasksDefault,
        maxVideoSeconds: budgets.generation.maxVideoSecondsDefault,
    };
}
