import { http } from "./request";

export type SupplierBill = {
    id: string;
    apiCallLogId: string;
    channelId: string;
    providerRequestId: string;
    billReference: string;
    evidenceSha256: string;
    currency: string;
    actualCostMicros: number;
    estimatedCostMicros: number;
    estimateAvailable: boolean;
    note: string;
    actorId: string;
    createdAt: string;
};

export type SupplierBillInput = Pick<SupplierBill, "providerRequestId" | "billReference" | "evidenceSha256" | "currency" | "note"> & { amount: string };

const billPath = (id: string) => `/admin/api-logs/${encodeURIComponent(id)}/supplier-bills`;

export const getSupplierBills = (id: string) => http.get<SupplierBill[]>(billPath(id));

export async function recordSupplierBill(id: string, { amount, ...input }: SupplierBillInput) {
    const decimal = amount.trim();
    if (!/^\d+(?:\.\d{1,6})?$/.test(decimal)) throw new Error("请输入非负金额，最多保留 6 位小数");
    const [whole, fraction = ""] = decimal.split(".");
    const actualCostMicros = Number(whole + fraction.padEnd(6, "0"));
    if (!Number.isSafeInteger(actualCostMicros)) throw new Error("金额超出可登记范围");
    return http.post<SupplierBill>(billPath(id), { ...input, actualCostMicros });
}
