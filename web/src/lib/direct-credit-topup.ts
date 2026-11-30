import type { TopupProduct } from "@/services/api/payments";

export const DIRECT_CREDIT_PRODUCT_ID = "studio-direct-credit";

/** Parse RMB as integer cents; reject exponents and sub-cent precision. */
export function parseTopupAmount(value: string): number | null {
    if (!/^(?:0|[1-9]\d*)(?:\.\d{1,2})?$/.test(value)) return null;
    const [yuan, cents = ""] = value.split(".");
    const fen = Number(yuan) * 100 + Number(cents.padEnd(2, "0"));
    return Number.isSafeInteger(fen) && fen >= 100 && fen <= 1_000_000 ? fen : null;
}

export function directCreditProduct(amountFen: number): TopupProduct {
    return {
        id: DIRECT_CREDIT_PRODUCT_ID,
        name: "自定义充值",
        kind: "credits",
        amountFen,
        currency: "CNY",
        creditsMicrocredits: amountFen * 10_000,
        storageBytes: 0,
        storageDurationDays: 0,
        enabled: true,
        sortOrder: 0,
        saleStrategy: "unlimited",
        canPurchase: true,
        createdBy: "",
        updatedBy: "",
        createdAt: "",
        updatedAt: "",
    };
}
