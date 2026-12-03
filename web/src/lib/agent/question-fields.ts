import type { AgentQuestionField } from "./chat-types";

export function parseAgentQuestionFields(value: unknown): AgentQuestionField[] {
    if (!Array.isArray(value) || value.length > 16) return [];
    const fields: AgentQuestionField[] = [];
    const ids = new Set<string>();
    for (const raw of value) {
        if (!raw || typeof raw !== "object") return [];
        const field = raw as Record<string, unknown>;
        if (typeof field.id !== "string" || !field.id || ids.has(field.id) || typeof field.title !== "string" || !["segmented", "single_select", "multi_select", "textarea", "text"].includes(String(field.type))) return [];
        ids.add(field.id);
        const options = Array.isArray(field.options)
            ? field.options.filter((item) => item && typeof item.label === "string" && item.label).map((item) => ({ label: item.label as string, detail: typeof item.detail === "string" ? item.detail : undefined, recommended: item.recommended === true }))
            : [];
        const defaultValue = typeof field.defaultValue === "string" ? field.defaultValue : Array.isArray(field.defaultValue) && field.defaultValue.every((item) => typeof item === "string") ? (field.defaultValue as string[]) : undefined;
        fields.push({
            id: field.id,
            title: field.title,
            type: field.type as AgentQuestionField["type"],
            required: field.required === true,
            allowCustom: field.allowCustom === true,
            section: typeof field.section === "string" ? field.section : undefined,
            placeholder: typeof field.placeholder === "string" ? field.placeholder : undefined,
            defaultValue,
            options,
        });
    }
    return fields;
}

export function agentQuestionAnswer(questionId: string, fields: AgentQuestionField[], values: Record<string, string | string[]>) {
    const answers = fields.map((field) => ({ fieldId: field.id, title: field.title, value: values[field.id] ?? (field.type === "multi_select" ? [] : "") }));
    if (fields.some((field, index) => field.required && (Array.isArray(answers[index].value) ? !answers[index].value.length : !String(answers[index].value).trim()))) return null;
    return JSON.stringify({ questionId, answers });
}
