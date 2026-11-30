import { describe, expect, test } from "bun:test";
import { formatPlatformTokens, platformTokensFromMicrocredits, platformTokensToMicrocredits } from "../src/lib/platform-tokens";
import { modelQuoteDescription } from "../src/lib/model-pricing";
import { taskBillingLabel } from "../src/lib/generation-task-billing";

describe("platform Token denomination", () => {
    test("CNY topups keep ledger amounts while showing 1,000 Tokens per yuan", () => {
        const product = { amountFen: 650, creditsMicrocredits: 6_500_000 };
        expect(product.amountFen).toBe(650);
        expect(product.creditsMicrocredits).toBe(6_500_000);
        expect(formatPlatformTokens(product.creditsMicrocredits)).toBe("6,500");
    });
    test("existing balances and budget input round-trip without changing purchasing power", () => {
        for (const amount of [0, 1, 999, 1_000, 500_000, 99_972_046_012]) {
            expect(platformTokensToMicrocredits(platformTokensFromMicrocredits(amount))).toBe(amount);
        }
        expect(formatPlatformTokens(1)).toBe("0.001");
        expect(() => platformTokensToMicrocredits(Infinity)).toThrow();
    });
    test("settlement and refund use the same denomination", () => {
        expect(taskBillingLabel({ status: "settled", amountMicrocredits: 1_000_000, reservedMicrocredits: 1_000_000, chargedMicrocredits: 600_000, refundedMicrocredits: 400_000 })).toBe("已结算 600 平台 Token · 退回 400");
    });
    test("per-second quotes change denomination without changing billed duration", () => {
        expect(modelQuoteDescription({ logicalModelId: "", billingMode: "per_second", quantity: 10, amountMicrocredits: 5_000_000, estimated: false })).toBe("本次消耗 5,000 平台 Token");
    });
});
