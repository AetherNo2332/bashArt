import { http } from "./request";

export type ProviderBalance = {
    id: string;
    name: string;
    consoleUrl: string;
    mode: "auto" | "manual";
    channelId: string;
    channels: { id: string; name: string; hasKey: boolean }[];
    hasAccountToken: boolean;
    accountUserId: string;
    accountTokenSupported: boolean;
    autoSupported: boolean;
    setupHint?: string;
    threshold: number;
    thresholdUnit: string;
    snapshot: { amount: number | null; unit: string; scope: string; source: string; checkedAt: string | null; keyRemaining: number | null; keyUnlimited: boolean };
    lastAttemptAt: string | null;
    status: string;
    message: string;
    stale: boolean;
    lowBalance: boolean;
    nextRefreshAt: string | null;
};
export type ProviderBalanceConfig = {
    channelId: string;
    mode: string;
    threshold: number;
    thresholdUnit: string;
    accountToken?: string;
    accountUserId: string;
    clearAccountToken?: boolean;
    manualAmount?: number;
    manualUnit?: string;
};
export const listProviderBalances = (signal?: AbortSignal) => http.get<ProviderBalance[]>("/admin/provider-balances", { signal });
export const refreshProviderBalance = (id: string, signal?: AbortSignal) => http.post<ProviderBalance>(`/admin/provider-balances/${encodeURIComponent(id)}/refresh`, {}, { signal, timeout: 25000 });
export const saveProviderBalance = (id: string, config: ProviderBalanceConfig) => http.patch<ProviderBalance>(`/admin/provider-balances/${encodeURIComponent(id)}`, config);
