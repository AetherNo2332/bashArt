import { agentNodeMentionToken, agentResourceMentionToken, type AgentReference } from "@/lib/agent/reference";

export { AGENT_ATTACHMENT_MAX, agentAttachmentFileKey, checkAgentAttachmentFiles } from "@/lib/attachment/preflight";
export type { AgentAttachmentFileCheck } from "@/lib/attachment/preflight";

export const AGENT_LONG_TEXT_CHARS = 2000;

export type AgentAttachmentStatus = "pending" | "uploading" | "ready" | "error" | "local_only";
export type AgentAttachmentState = { status: AgentAttachmentStatus; progress?: number; error?: string };

export function appendAgentNodeReferences(text: string, nodeIds: readonly string[]) {
    const missing = [...new Set(nodeIds)].map(agentNodeMentionToken).filter((token) => !text.includes(token));
    if (!missing.length) return text;
    const body = text.replace(/\s+$/u, "");
    return body ? `${body}\n${missing.join(" ")}` : missing.join(" ");
}

export function removeAgentNodeReference(text: string, nodeId: string) {
    const token = agentNodeMentionToken(nodeId);
    if (!text.includes(token)) return text;
    return text
        .split(token)
        .join("")
        .replace(/[ \t]{2,}/gu, " ")
        .replace(/[ \t]+\n/gu, "\n")
        .trim();
}

export function agentCopyText(text: string, references: readonly AgentReference[]) {
    let value = text;
    for (const reference of references) {
        if (reference.nodeId) value = value.split(agentNodeMentionToken(reference.nodeId)).join(`@${reference.label || reference.title || "引用"}`);
        const token = agentResourceMentionToken(reference);
        if (token.startsWith("@[") && value.includes(token)) value = value.split(token).join(`@${reference.label || reference.title || "引用"}`);
    }
    return value.replace(/@\[[^\]]+\]/gu, "@引用");
}
