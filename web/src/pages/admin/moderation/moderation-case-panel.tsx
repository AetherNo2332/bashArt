import { useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Alert, App, Button, Input, Popconfirm } from "antd";
import { saveAs } from "file-saver";
import { formatAbsoluteDateTime } from "@/lib/relative-time";
import { actionLabels, exportModerationCase, moderateCase, readEvidence, statusLabels, type ModerationAction, type ModerationDetail } from "@/services/api/moderation";
import { ApiError, apiBaseURL } from "@/services/api/request";

const caseActions = ["processing", "note", "resolve", "dismiss"];

export function ModerationCasePanel({ detail, refreshing }: { detail: ModerationDetail; refreshing: boolean }) {
    const { message } = App.useApp();
    const client = useQueryClient();
    const row = detail.case;
    const key = ["moderation-detail", row.id];
    const [note, setNote] = useState("");
    const [reply, setReply] = useState("");
    const [resourceId, setResourceId] = useState("");
    const [destination, setDestination] = useState("");
    const [reference, setReference] = useState("");

    const update = useMutation({
        mutationFn: (input: ModerationAction) => moderateCase(row.id, input),
        onSuccess: async (saved, input) => {
            client.setQueryData(key, saved);
            setNote("");
            if (input.publicReply) setReply("");
            if (input.action === "reported") {
                setDestination("");
                setReference("");
            }
            await client.invalidateQueries({ queryKey: ["moderation-cases"] });
            message.success("处理记录已保存");
        },
        onError: async (error) => {
            if (!(error instanceof ApiError) || error.status !== 409) return;
            await Promise.all([client.invalidateQueries({ queryKey: key }), client.invalidateQueries({ queryKey: ["moderation-cases"] })]);
        },
    });
    const download = useMutation({
        mutationFn: () => exportModerationCase(row.id),
        onSuccess: async (data) => {
            const contents = JSON.stringify({ exportedAt: new Date().toISOString(), ...data }, null, 2);
            saveAs(new Blob([contents], { type: "application/json;charset=utf-8" }), `审核记录-${row.id}.json`);
            await client.invalidateQueries({ queryKey: key });
        },
    });

    const busy = refreshing || update.isPending || download.isPending;
    const canAct = !busy && Array.from(note.trim()).length >= 3;
    const act = (action: string, fields?: Partial<ModerationAction>) => {
        if (!canAct) return;
        update.mutate({ version: row.version, action, note, ...fields });
    };
    const resourceIds = [...new Set([row.resourceId, ...readEvidence(row.evidenceJson).map((evidence) => evidence.resourceId)].filter(Boolean))];

    return (
        <section className="min-w-0 space-y-4 rounded-xl border border-border p-4" aria-label="案件详情">
            <div className="flex flex-wrap items-center justify-between gap-2">
                <h2 className="font-semibold">
                    {statusLabels[row.status] ?? row.status}
                    {detail.blocked ? " · 内容已隔离" : ""}
                </h2>
                <Button loading={download.isPending} disabled={busy} onClick={() => download.mutate()}>
                    导出记录
                </Button>
            </div>
            <p className="break-all text-xs text-foreground/60">
                {row.id} · 版本 {row.version}
            </p>
            <p className="whitespace-pre-wrap break-words">{row.description}</p>
            {row.location ? <p className="break-words">问题位置：{row.location}</p> : null}
            {row.contact ? <p className="break-words">回复联系方式：{row.contact}</p> : null}
            <p className="break-all text-sm">举报人：{row.reporterId}</p>
            <div className="space-y-1">
                <h3 className="font-semibold">关联资源与证据</h3>
                {!resourceIds.length ? <p>暂无文件证据，可在核查后关联资源编号。</p> : null}
                {resourceIds.map((id) => (
                    <a key={id} className="block break-all" href={`${apiBaseURL}/admin/moderation/cases/${encodeURIComponent(row.id)}/resources/${encodeURIComponent(id)}`} target="_blank" rel="noopener noreferrer">
                        {id === row.resourceId ? "被举报内容" : "举证附件"} · {id}
                    </a>
                ))}
            </div>
            {row.publicReply ? <Alert type="info" title="已回复举报人" description={row.publicReply} /> : null}
            <label className="block space-y-1 text-sm">
                <span>内部处理说明（至少 3 字）</span>
                <Input.TextArea rows={3} maxLength={4000} value={note} onChange={(event) => setNote(event.target.value)} disabled={busy} />
            </label>
            <label className="block space-y-1 text-sm">
                <span>给举报人的回复（结案时必填）</span>
                <Input.TextArea rows={2} maxLength={2000} value={reply} onChange={(event) => setReply(event.target.value)} disabled={busy} />
            </label>
            {update.isError ? <Alert type="error" title={update.error.message} /> : null}
            {download.isError ? <Alert type="error" title={download.error.message} /> : null}
            <div className="flex flex-wrap gap-2">
                {caseActions.map((action) => {
                    const needsReply = action === "resolve" || action === "dismiss";
                    return (
                        <Button key={action} disabled={!canAct || (needsReply && !reply.trim())} onClick={() => act(action, needsReply ? { publicReply: reply } : undefined)}>
                            {actionLabels[action]}
                        </Button>
                    );
                })}
            </div>
            {!row.resourceId ? (
                <div className="flex flex-wrap gap-2">
                    <Input className="max-w-sm" aria-label="审核关联资源编号" placeholder="从存储资源页面核实的资源编号" maxLength={36} value={resourceId} onChange={(event) => setResourceId(event.target.value)} disabled={busy} />
                    <Button disabled={!canAct || !resourceId.trim()} onClick={() => act("bind", { resourceId: resourceId.trim() })}>
                        关联并留证
                    </Button>
                </div>
            ) : (
                <div className="flex flex-wrap gap-2">
                    <Popconfirm title="隔离关联内容？" description="平台内将限制该资源的访问和新引用。" onConfirm={() => act("quarantine")} disabled={!canAct || row.quarantined}>
                        <Button danger disabled={!canAct || row.quarantined}>
                            隔离内容
                        </Button>
                    </Popconfirm>
                    <Popconfirm title="解除本案的内容隔离？" onConfirm={() => act("release")} disabled={!canAct || !row.quarantined}>
                        <Button disabled={!canAct || !row.quarantined}>解除隔离</Button>
                    </Popconfirm>
                </div>
            )}
            <details>
                <summary className="cursor-pointer">记录人工报送</summary>
                <div className="mt-2 space-y-2">
                    <Input aria-label="报送对象" placeholder="实际报送对象" maxLength={200} value={destination} onChange={(event) => setDestination(event.target.value)} disabled={busy} />
                    <Input aria-label="报送回执" placeholder="回执或报送记录编号" maxLength={200} value={reference} onChange={(event) => setReference(event.target.value)} disabled={busy} />
                    <Button disabled={!canAct || !destination.trim() || !reference.trim()} onClick={() => act("reported", { destination, reference })}>
                        保存报送记录
                    </Button>
                </div>
            </details>
            <div className="space-y-2">
                <h3 className="font-semibold">处理时间线</h3>
                {detail.events.map((event) => (
                    <article key={event.id} className="space-y-1 rounded-lg border border-border p-3 text-sm">
                        <strong>{actionLabels[event.action] ?? event.action}</strong>
                        <p className="whitespace-pre-wrap break-words">{event.note}</p>
                        {event.destination ? (
                            <p className="break-words">
                                {event.destination} · {event.reference}
                            </p>
                        ) : null}
                        <p className="text-xs text-foreground/60">
                            {event.actorName} · {formatAbsoluteDateTime(event.createdAt)}
                        </p>
                    </article>
                ))}
            </div>
        </section>
    );
}
