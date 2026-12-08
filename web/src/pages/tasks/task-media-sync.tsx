import { useQueryClient } from "@tanstack/react-query";
import { App, Button, Popconfirm } from "antd";
import { CloudUpload, RefreshCw } from "lucide-react";
import { useId, useLayoutEffect, useRef, useState, type ReactNode } from "react";

import { useAccountFileStorageUsage } from "@/hooks/use-account-file-storage-usage";
import { accountFileStorageUsageQueryKey, accountStorageMeter, accountStorageStateMessage, formatStorageBytes } from "@/lib/account-storage-usage";
import {
    createTaskMediaSyncClient,
    estimateTaskMediaSyncBytes,
    taskMediaSyncCandidates,
    taskMediaSyncEnabled,
    taskMediaSyncError,
    uploadTaskMediaCandidates,
    type MediaSyncRule,
    type MediaSyncTarget,
    type TaskMediaSyncClient,
    type TaskMediaSyncOutput,
    type TaskMediaSyncOutputState,
    type TaskMediaSyncSnapshot,
    type TaskMediaUploadResult,
} from "@/services/task-media-sync";

type Props = {
    taskId: string;
    outputs: TaskMediaSyncOutput[];
    renderGallery: (outputs?: TaskMediaSyncOutputState[]) => ReactNode;
};

type UploadFeedback = { status: TaskMediaUploadResult | "uploading" | "removed"; message?: string };
type PanelSession = { client: TaskMediaSyncClient; busy: boolean };

export function TaskMediaSync({ taskId, outputs, renderGallery }: Props) {
    const titleId = useId();
    const queryClient = useQueryClient();
    const { modal, message } = App.useApp();
    const usage = useAccountFileStorageUsage();
    const [snapshot, setSnapshot] = useState<TaskMediaSyncSnapshot>();
    const [busy, setBusy] = useState(true);
    const [error, setError] = useState("");
    const [feedback, setFeedback] = useState<Record<string, UploadFeedback>>({});
    const sessionRef = useRef<PanelSession | null>(null);

    useLayoutEffect(() => {
        const controller = new AbortController();
        const session = { client: createTaskMediaSyncClient(taskId, controller.signal), busy: true };
        sessionRef.current = session;
        setSnapshot(undefined);
        setFeedback({});
        setError("");
        setBusy(true);

        void session.client
            .readTargets(outputs)
            .then((targets) => session.client.read(targets, outputs))
            .then((value) => {
                session.client.assertCurrent();
                setSnapshot(value);
            })
            .catch(() => {
                if (sessionRef.current === session) setError("暂时无法读取媒体云同步状态。");
            })
            .finally(() => {
                if (sessionRef.current !== session) return;
                session.busy = false;
                setBusy(false);
            });

        return () => {
            sessionRef.current = null;
            controller.abort();
        };
    }, [taskId, outputs]);

    function run(operation: (client: TaskMediaSyncClient) => Promise<void>, fallback: string) {
        const session = sessionRef.current;
        if (!session || session.busy) return;
        session.busy = true;
        setBusy(true);
        setError("");
        void operation(session.client)
            .catch((cause: unknown) => {
                if (sessionRef.current === session) setError(taskMediaSyncError(cause, fallback));
            })
            .finally(() => {
                if (sessionRef.current !== session) return;
                session.busy = false;
                setBusy(false);
            });
    }

    async function read(client: TaskMediaSyncClient) {
        const value = await client.read(await client.readTargets(outputs), outputs);
        client.assertCurrent();
        setSnapshot(value);
        return value;
    }

    async function upload(client: TaskMediaSyncClient, value: TaskMediaSyncSnapshot, target?: MediaSyncTarget) {
        const candidates = taskMediaSyncCandidates(value, target);
        if (!candidates.length) return;
        setFeedback((previous) => ({ ...previous, ...Object.fromEntries(candidates.map(({ id }) => [id, { status: "uploading" } satisfies UploadFeedback])) }));
        await uploadTaskMediaCandidates(client, candidates, async (output, status, mirror, cause) => {
            const { id } = output;
            if (mirror) {
                const updated = await client.readOutput(output, mirror);
                client.assertCurrent();
                updateOutput(id, updated);
            }
            setFeedback((previous) => ({ ...previous, [id]: { status, message: status === "failed" ? taskMediaSyncError(cause, "补传失败，可重试。") : undefined } }));
            if (status === "missing") updateOutput(id, { localBytes: null });
            if (mirror) void queryClient.invalidateQueries({ queryKey: accountFileStorageUsageQueryKey });
        });
    }

    function updateOutput(id: string, fields: Partial<TaskMediaSyncOutputState>) {
        setSnapshot((previous) => previous && { ...previous, outputs: previous.outputs.map((output) => (output.id === id ? { ...output, ...fields } : output)) });
    }

    function saveRule(target: MediaSyncTarget, enabled: boolean) {
        run(async (client) => {
            if (enabled && target.scope !== "resource") {
                const batch = await client.prepareBackfill(target);
                if (!(await modal.confirm({ title: "开启媒体云同步？", content: `本机找到 ${batch.items.length} 张图片，最多需要 ${formatStorageBytes(batch.bytes)} 云端空间。`, okText: "开启并补传", cancelText: "取消" }))) return;
                client.assertCurrent();
                await client.setRule(target, true);
                const result = await client.backfill(batch.items);
                await read(client);
                void queryClient.invalidateQueries({ queryKey: accountFileStorageUsageQueryKey });
                void message.info(`已补传 ${result.uploaded} 张，${result.failed.length} 张未补传。`);
                return;
            }
            await client.setRule(target, enabled);
            const value = await read(client);
            if (enabled) await upload(client, value, target);
        }, "暂时无法保存同步设置，请重试。");
    }

    function removeMirror(output: TaskMediaSyncOutputState) {
        run(async (client) => {
            await client.remove(output.id);
            client.assertCurrent();
            updateOutput(output.id, { mirror: null, preview: undefined });
            void queryClient.invalidateQueries({ queryKey: accountFileStorageUsageQueryKey });
            const updated = await client.readOutput(output, null);
            client.assertCurrent();
            updateOutput(output.id, updated);
            setFeedback((previous) => ({ ...previous, [output.id]: { status: "removed" } }));
        }, "暂时无法删除云端副本，请重试。");
    }

    const meter = usage.data ? accountStorageMeter(usage.data) : undefined;
    const storageMessage = meter ? accountStorageStateMessage(meter) : "";
    const estimate = snapshot ? estimateTaskMediaSyncBytes(snapshot.outputs) : undefined;
    const hasPendingUpload = snapshot ? taskMediaSyncCandidates(snapshot).some((output) => output.localBytes !== null) : false;
    const scopeRules = snapshot?.rules.filter((rule) => rule.scope !== "resource");

    const gallery = renderGallery(snapshot?.outputs ?? (busy ? undefined : outputs.map((output) => ({ ...output, preview: { status: "unavailable" } }))));
    if (outputs.every(({ descriptor }) => descriptor.origin === "cleaned")) return gallery;
    return (
        <>
            {gallery}
            <section className="task-detail-section" aria-labelledby={titleId}>
                <div className="task-detail-section-head">
                    <h3 id={titleId} className="flex items-center gap-2">
                        <CloudUpload className="size-4" aria-hidden="true" />
                        媒体云同步
                    </h3>
                    <Button
                        size="small"
                        type="text"
                        icon={<RefreshCw className="size-3.5" aria-hidden="true" />}
                        disabled={busy}
                        onClick={() =>
                            run(async (client) => {
                                await read(client);
                                client.assertCurrent();
                                setFeedback({});
                                void usage.refetch();
                            }, "暂时无法刷新同步状态。")
                        }
                    >
                        刷新状态
                    </Button>
                </div>
                <p className="mb-3 text-caption leading-relaxed text-muted-foreground">开启后会补传当前任务在此设备上缓存的图片。关闭后，已有副本仍保留并占用云端空间。</p>
                <div className="rounded-lg border border-border bg-muted/30 px-3 py-2 text-caption" aria-live="polite">
                    <div className="flex flex-wrap justify-between gap-x-4 gap-y-1">
                        <span>
                            本任务预计可补传 <strong>{estimate ? `${estimate.partial ? "至少 " : ""}${formatStorageBytes(estimate.bytes)}` : busy ? "计算中" : "暂不可用"}</strong>
                        </span>
                        <span className="text-muted-foreground">{meter ? `账号存储 ${meter.usedLabel} / ${meter.totalLabel}` : usage.isPending ? "正在读取账号存储…" : "暂时无法读取账号存储"}</span>
                    </div>
                    {storageMessage ? <p className="mt-1 text-status-warning">{storageMessage}</p> : null}
                </div>

                {error ? (
                    <p className="mt-2 text-caption text-status-error" role="alert">
                        {error}
                    </p>
                ) : null}
                {busy && !snapshot ? (
                    <p className="mt-2 text-caption text-muted-foreground" role="status">
                        正在检查同步设置与本机缓存…
                    </p>
                ) : null}
                {snapshot ? (
                    <div className="mt-3 space-y-3">
                        {scopeRules?.length ? (
                            <div className="space-y-2">
                                {scopeRules.map((rule) => (
                                    <RuleControls key={rule.scope} rule={rule} disabled={busy} onChange={(enabled) => saveRule(rule, enabled)} />
                                ))}
                                <p className="text-caption text-muted-foreground">单张图片优先，其次是画布和项目。未设置时沿用上一级。</p>
                            </div>
                        ) : null}
                        <ul className="divide-y divide-border rounded-lg border border-border px-3">
                            {snapshot.outputs.map((output) => {
                                const rule = snapshot.rules.find((item) => item.scope === "resource" && item.id === output.id);
                                return (
                                    <li key={output.id} className="space-y-2 py-2.5 text-caption">
                                        <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1">
                                            <span className="font-medium">图片 {output.index + 1}</span>
                                            {output.mirror?.origin === "store" ? (
                                                <Popconfirm
                                                    title="删除此图片的云端副本？"
                                                    description="本机缓存会保留。删除后，其他设备可能无法打开这张图片。"
                                                    okText="删除副本"
                                                    cancelText="取消"
                                                    okButtonProps={{ danger: true, disabled: busy }}
                                                    disabled={busy}
                                                    onConfirm={() => removeMirror(output)}
                                                >
                                                    <Button size="small" type="text" danger disabled={busy}>
                                                        删除副本
                                                    </Button>
                                                </Popconfirm>
                                            ) : null}
                                        </div>
                                        <OutputStatus output={output} enabled={taskMediaSyncEnabled(snapshot.rules, output.id)} feedback={feedback[output.id]} />
                                        {rule && output.preview?.status !== "cleaned" ? <RuleControls rule={rule} disabled={busy} onChange={(enabled) => saveRule(rule, enabled)} /> : null}
                                    </li>
                                );
                            })}
                        </ul>
                        {hasPendingUpload ? (
                            <Button size="small" disabled={busy} onClick={() => run(async (client) => upload(client, await read(client)), "暂时无法补传，请重试。")}>
                                补传待同步图片
                            </Button>
                        ) : null}
                    </div>
                ) : null}
            </section>
        </>
    );
}

const scopeLabels: Record<MediaSyncTarget["scope"], string> = { project: "项目同步", canvas: "画布同步", resource: "单图同步" };

function RuleControls({ rule, disabled, onChange }: { rule: MediaSyncRule; disabled: boolean; onChange: (enabled: boolean) => void }) {
    const name = scopeLabels[rule.scope];
    const state = rule.enabled === undefined ? "读取失败" : rule.enabled === null ? "未设置" : rule.enabled ? "已开启" : "已关闭";
    return (
        <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1 text-caption">
            <span>
                {name}
                <span className="ml-2 text-muted-foreground">{state}</span>
            </span>
            {rule.enabled !== undefined ? (
                <div className="flex items-center gap-1">
                    {rule.enabled !== true ? (
                        <Popconfirm title={`开启${name}？`} description="会尝试补传当前任务中符合此设置的本机缓存图片，并占用账号存储。" okText="开启同步" cancelText="取消" disabled={disabled} onConfirm={() => onChange(true)}>
                            <Button size="small" disabled={disabled} aria-label={`开启${name}`}>
                                开启
                            </Button>
                        </Popconfirm>
                    ) : null}
                    {rule.enabled !== false ? (
                        <Button size="small" type="text" disabled={disabled} aria-label={`关闭${name}`} onClick={() => onChange(false)}>
                            关闭
                        </Button>
                    ) : null}
                </div>
            ) : null}
        </div>
    );
}

function OutputStatus({ output, enabled, feedback }: { output: TaskMediaSyncOutputState; enabled?: boolean; feedback?: UploadFeedback }) {
    if (output.preview?.status === "cleaned")
        return (
            <p className="text-muted-foreground" role="status">
                素材已清理
            </p>
        );
    const local = output.localBytes === undefined ? "本机缓存读取失败" : output.localBytes === null ? "本机无缓存" : `本机缓存 ${formatStorageBytes(output.localBytes)}`;
    let cloud = output.mirror ? "云端已保存" : output.mirror === undefined ? "云端副本读取失败" : enabled === true ? "待补传" : enabled === false ? "仅本机" : "同步状态未知";
    if (feedback?.status === "uploading") cloud = "正在补传…";
    if (feedback?.status === "uploaded") cloud = "补传成功";
    if (feedback?.status === "missing") cloud = "本机无缓存，未补传";
    if (feedback?.status === "failed") cloud = "补传失败";
    if (feedback?.status === "removed") cloud = "云端副本已删除";
    return (
        <p className="text-muted-foreground" role="status">
            <span>{local}</span>
            <span className={feedback?.status === "failed" ? "ml-3 text-status-error" : "ml-3"}>{cloud}</span>
            {feedback?.message ? <span className="block text-status-error">{feedback.message}</span> : null}
        </p>
    );
}
