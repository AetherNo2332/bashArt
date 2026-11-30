import { http } from "@/services/api/request";

export type AgentSubagentPolicy = { canvasId: string; enabled: boolean; writeEnabled: boolean; revision: number };
export type AgentSubagentMessage = { id: string; direction: string; kind: string; text: string; sequence: number; approvalId?: string };
export type AgentSubagent = {
    id: string;
    parentRunId: string;
    childRunId: string;
    displayName: string;
    roleLabel: string;
    objective: string;
    depth: number;
    writeGranted?: boolean;
    status: string;
    failureMessage?: string;
    messages: AgentSubagentMessage[];
};

export const getAgentSubagentPolicy = (canvasId: string, signal?: AbortSignal) => http.get<AgentSubagentPolicy>(`/agent/subagent-policy?canvasId=${encodeURIComponent(canvasId)}`, { signal });

export const updateAgentSubagentPolicy = (input: { canvasId: string; enabled: boolean; writeEnabled: boolean; expectedRevision: number }) => http.put<AgentSubagentPolicy>("/agent/subagent-policy", input);

export type AgentScopeFeatureConsent = {
    scope: { type: string; id: string };
    feature: string;
    revision: number;
    state: { enabled: boolean; writeEnabled: boolean };
};

export const getScopeFeatureConsent = (type: string, id: string, key: string, signal?: AbortSignal) =>
    http.get<AgentScopeFeatureConsent>(`/agent/scopes/${encodeURIComponent(type)}/${encodeURIComponent(id)}/features/${encodeURIComponent(key)}`, { signal });

export const updateScopeFeatureConsent = (endpoint: string, input: { expectedRevision: number; state: { enabled: boolean; writeEnabled: boolean } }) => http.put<AgentScopeFeatureConsent>(endpoint, input);

export const listAgentSubagents = (runId: string, signal?: AbortSignal) => http.get<AgentSubagent[]>(`/agent/runs/${encodeURIComponent(runId)}/subagents`, { signal });
