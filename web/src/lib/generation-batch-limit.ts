// 画布与创作页每张图都拆成独立任务提交，一次可选张数按账号同时任务数取上限。
import { useUserStore } from "@/stores/use-user-store";

/** 画布一次可选张数（拆单数）的硬上限。上限只在这里定义，调用点不要再写死 15。 */
export const MAX_GENERATION_BATCH = 15;

/** 一次最多能提交的任务数：账号同时任务数与硬上限取小，至少 1。 */
export function generationBatchLimit(activeTaskLimit: number): number {
    return Math.max(1, Math.min(MAX_GENERATION_BATCH, Math.floor(activeTaskLimit) || 1));
}

/** 非组件代码（生成链路、批次规划）读取当前账号的一次批量上限。 */
export function currentGenerationBatchLimit(): number {
    return generationBatchLimit(useUserStore.getState().runtimeLimits.activeTaskLimit);
}

/** 组件里订阅当前账号的一次批量上限。 */
export function useGenerationBatchLimit(): number {
    return generationBatchLimit(useUserStore((state) => state.runtimeLimits.activeTaskLimit));
}

/**
 * 把用户输入或存档值归一成合法的拆单数：NaN、0、负数与非整数一律回落到 1，再按上限收敛。
 *
 * 这是「count 取值」与「count 上限」的唯一收敛点：执行器、面板、API 批次入口都经它，
 * 不要在调用点再叠一次 Math.min(15, ...)。负数按非法输入处理（回落 1），不取绝对值，
 * 否则 -3 会被静默解释成「生成 3 张」。
 */
export function normalizeGenerationCount(value: unknown, limit: number = currentGenerationBatchLimit()): number {
    const parsed = Math.floor(Number(value));
    const count = Number.isFinite(parsed) && parsed >= 1 ? parsed : 1;
    return Math.min(count, Math.max(1, Math.floor(limit) || 1));
}

/**
 * 服务端按单任务报价，一次提交多单时按「单单价格 × 实际单数」显示。
 * @param perTaskMicrocredits 单单报价（微积分）
 * @param taskCount 实际提交单数
 */
export function batchQuoteTotal(perTaskMicrocredits: number, taskCount: number): number {
    return (perTaskMicrocredits * Math.max(1, Math.floor(taskCount) || 1)) / 1_000_000;
}
