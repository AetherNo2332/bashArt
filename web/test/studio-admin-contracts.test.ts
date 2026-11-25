import { afterEach, expect, test } from "bun:test";
import { apiClient } from "@/services/api/request";

const originalAdapter = apiClient.defaults.adapter;
afterEach(() => {
    apiClient.defaults.adapter = originalAdapter;
});

test("moderation is registered in both the admin router and the gateway", async () => {
    expect(await Bun.file("src/router.tsx").text()).toContain('path: "moderation"');
    expect(await Bun.file("src/pages/admin/components/admin-shell.tsx").text()).toContain('path: "/admin/moderation"');
    expect(await Bun.file("../nginx.conf").text()).toMatch(/admin\/\(\?:[^\n]*\|moderation(?:\||\))/);
});

test("supplier bills consume the server array and post the amount in integer micros", async () => {
    expect(await Bun.file("src/services/api/supplier-bills.ts").exists()).toBe(true);
    const { getSupplierBills, recordSupplierBill } = await import("@/services/api/supplier-bills");
    const row = { id: "bill-1", actualCostMicros: 1_000_001, currency: "CNY" };
    apiClient.defaults.adapter = async (config) => {
        expect(config.url).toBe("/admin/api-logs/log%2F1/supplier-bills");
        if (config.method === "post") {
            expect(JSON.parse(config.data)).toEqual({ billReference: "invoice-1", providerRequestId: "job-1", currency: "CNY", actualCostMicros: 1_000_001, evidenceSha256: "a".repeat(64), note: "" });
        }
        return { config, status: 200, statusText: "OK", headers: {}, data: { code: 0, data: config.method === "get" ? [row] : row } };
    };

    expect(await getSupplierBills("log/1")).toEqual([row]);
    expect(await recordSupplierBill("log/1", { billReference: "invoice-1", providerRequestId: "job-1", currency: "CNY", amount: "1.000001", evidenceSha256: "a".repeat(64), note: "" })).toEqual(row);
});

test("invitation listing uses pageSize and never returns the creation code", async () => {
    expect(await Bun.file("src/services/api/invitations.ts").exists()).toBe(true);
    const { listInvitations } = await import("@/services/api/invitations");
    apiClient.defaults.adapter = async (config) => {
        expect(config.url).toBe("/admin/invitations");
        expect(config.params).toEqual({ page: 2, pageSize: 20 });
        return { config, status: 200, statusText: "OK", headers: {}, data: { code: 0, data: { items: [], total: 0 } } };
    };

    expect(await listInvitations(2)).toEqual({ items: [], total: 0 });
});
