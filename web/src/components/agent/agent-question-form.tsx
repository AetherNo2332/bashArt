import { useState } from "react";
import { Button, Input, Segmented, Select } from "antd";
import type { AgentUserQuestion } from "@/lib/agent/chat-types";
import { agentQuestionAnswer } from "@/lib/agent/question-fields";

export function AgentQuestionForm({ question, onAnswer, disabled }: { question: AgentUserQuestion; onAnswer: (text: string) => void; disabled: boolean }) {
    const fields = question.fields || [];
    const [values, setValues] = useState<Record<string, string | string[]>>(() => Object.fromEntries(fields.map((field) => [field.id, field.defaultValue ?? (field.type === "multi_select" ? [] : "")])));
    const [error, setError] = useState("");
    return (
        <form
            className="space-y-3 p-3"
            onSubmit={(event) => {
                event.preventDefault();
                if (disabled) return;
                const answer = agentQuestionAnswer(question.questionId || question.id || "", fields, values);
                if (!answer) {
                    setError("请填写所有必填项");
                    return;
                }
                onAnswer(answer);
            }}
        >
            {fields.map((field, index) => {
                const id = `agent-question-${question.id}-${field.id}`;
                const value = values[field.id];
                const choices = field.options?.map((option) => ({ label: `${option.label}${option.recommended ? "（推荐）" : ""}`, value: option.label, title: option.detail }));
                return (
                    <div key={field.id} className="space-y-1">
                        {field.section && field.section !== fields[index - 1]?.section ? <p className="text-xs font-semibold">{field.section}</p> : null}
                        <label htmlFor={id} className="block text-xs">
                            {field.title}
                            {field.required ? "（必填）" : ""}
                        </label>
                        {field.type === "text" || field.type === "textarea" ? (
                            field.type === "textarea" ? (
                                <Input.TextArea id={id} disabled={disabled} value={typeof value === "string" ? value : ""} placeholder={field.placeholder} onChange={(event) => setValues((current) => ({ ...current, [field.id]: event.target.value }))} />
                            ) : (
                                <Input id={id} disabled={disabled} value={typeof value === "string" ? value : ""} placeholder={field.placeholder} onChange={(event) => setValues((current) => ({ ...current, [field.id]: event.target.value }))} />
                            )
                        ) : field.type === "segmented" && !field.allowCustom ? (
                            <Segmented id={id} disabled={disabled} options={choices || []} value={typeof value === "string" ? value : undefined} onChange={(next) => setValues((current) => ({ ...current, [field.id]: String(next) }))} />
                        ) : (
                            <Select
                                id={id}
                                className="w-full"
                                disabled={disabled}
                                mode={field.allowCustom ? "tags" : field.type === "multi_select" ? "multiple" : undefined}
                                value={field.allowCustom && field.type !== "multi_select" ? (value ? [String(value)] : []) : value || undefined}
                                options={choices}
                                placeholder={field.placeholder}
                                maxCount={field.type === "multi_select" ? undefined : 1}
                                onChange={(next: string | string[]) => setValues((current) => ({ ...current, [field.id]: field.type === "multi_select" ? next : Array.isArray(next) ? next.at(-1) || "" : next }))}
                            />
                        )}
                    </div>
                );
            })}
            {error ? (
                <p role="alert" className="text-xs text-red-500">
                    {error}
                </p>
            ) : null}
            <p className="text-xs opacity-60">确认后发送你的选择。执行操作仍遵循当前权限与审批要求。</p>
            <Button htmlType="submit" disabled={disabled}>
                确认并发送
            </Button>
        </form>
    );
}
