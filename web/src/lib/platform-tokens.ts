/** Display denomination only. Ledger/API microcredits and provider usage tokens stay unchanged. */
export const PLATFORM_TOKENS_PER_CNY = 1_000;
export const MICROCREDITS_PER_PLATFORM_TOKEN = 1_000;

export function platformTokensFromMicrocredits(value: number) {
    return value / MICROCREDITS_PER_PLATFORM_TOKEN;
}

export function platformTokensToMicrocredits(value: number) {
    const amount = Math.round(value * MICROCREDITS_PER_PLATFORM_TOKEN);
    if (!Number.isFinite(value) || !Number.isSafeInteger(amount)) throw new Error("平台 Token 数量无效");
    return amount;
}

export function formatPlatformTokens(value: number, maximumFractionDigits = 3) {
    return platformTokensFromMicrocredits(value).toLocaleString("zh-CN", { maximumFractionDigits });
}
