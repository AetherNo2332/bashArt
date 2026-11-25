import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Alert, App, Button, Form, Input, InputNumber } from "antd";
import { formatAbsoluteDateTime } from "@/lib/relative-time";
import { getModerationPatrols, getModerationSettings, recordModerationPatrol, saveModerationSettings, type ModerationSettings } from "@/services/api/moderation";

export function ModerationOperations() {
    const { message } = App.useApp();
    const client = useQueryClient();
    const [note, setNote] = useState("");
    const settings = useQuery({ queryKey: ["moderation-settings"], queryFn: getModerationSettings, retry: false });
    const patrols = useQuery({ queryKey: ["moderation-patrols"], queryFn: getModerationPatrols, retry: false });
    const save = useMutation({
        mutationFn: saveModerationSettings,
        onSuccess: async (value) => {
            client.setQueryData(["moderation-settings"], value);
            await client.invalidateQueries({ queryKey: ["report-contact"] });
            message.success("审核设置已保存");
        },
    });
    const patrol = useMutation({
        mutationFn: recordModerationPatrol,
        onSuccess: async () => {
            setNote("");
            await client.invalidateQueries({ queryKey: ["moderation-patrols"] });
            message.success("已记录本次巡查");
        },
    });
    const latest = patrols.data?.[0];
    const interval = settings.data?.patrolIntervalHours;
    const due = patrols.isSuccess && interval !== undefined && (!latest || Date.now() - Date.parse(latest.createdAt) >= interval * 3_600_000);

    return (
        <details className="space-y-3 rounded-xl border border-border p-4">
            <summary className="cursor-pointer font-semibold">举报联系方式与人工巡查{due ? " · 待巡查" : ""}</summary>
            {settings.isPending ? <p role="status">正在读取审核设置…</p> : null}
            {settings.isError ? <Alert type="error" title={settings.error.message} action={<Button onClick={() => void settings.refetch()}>重试</Button>} /> : null}
            {settings.data ? (
                <Form<ModerationSettings> layout="vertical" initialValues={settings.data} onFinish={(input) => save.mutate(input)} disabled={save.isPending}>
                    <div className="grid gap-x-3 sm:grid-cols-2">
                        <Form.Item name="reportEmail" label="公开举报邮箱" rules={[{ type: "email" }]}>
                            <Input maxLength={200} />
                        </Form.Item>
                        <Form.Item name="reportPhone" label="公开举报电话">
                            <Input maxLength={50} />
                        </Form.Item>
                        <Form.Item name="responsiblePerson" label="内部审核负责人">
                            <Input maxLength={80} />
                        </Form.Item>
                        <Form.Item name="patrolIntervalHours" label="巡查间隔（小时）" rules={[{ required: true }]}>
                            <InputNumber min={1} max={168} precision={0} />
                        </Form.Item>
                    </div>
                    {save.isError ? <Alert type="error" className="mb-2" title={save.error.message} /> : null}
                    <Button htmlType="submit" loading={save.isPending}>
                        保存审核设置
                    </Button>
                </Form>
            ) : null}
            {patrols.isPending ? <p role="status">正在读取巡查记录…</p> : null}
            {patrols.isError ? <Alert type="error" title={patrols.error.message} action={<Button onClick={() => void patrols.refetch()}>重试</Button>} /> : null}
            {patrols.isSuccess ? (
                <>
                    <label className="block space-y-1 text-sm">
                        <span>本次巡查记录（至少 5 字）</span>
                        <Input.TextArea rows={2} maxLength={4000} value={note} onChange={(event) => setNote(event.target.value)} disabled={patrol.isPending} />
                    </label>
                    {patrol.isError ? <Alert type="error" title={patrol.error.message} /> : null}
                    <Button disabled={Array.from(note.trim()).length < 5} loading={patrol.isPending} onClick={() => patrol.mutate(note)}>
                        记录本次巡查
                    </Button>
                    {latest ? (
                        <details>
                            <summary className="cursor-pointer">巡查记录 · 最近一次 {formatAbsoluteDateTime(latest.createdAt)}</summary>
                            {patrols.data.map((event) => (
                                <p className="mt-2 whitespace-pre-wrap break-words text-sm" key={event.id}>
                                    {formatAbsoluteDateTime(event.createdAt)} · {event.actorName} · {event.note}
                                </p>
                            ))}
                        </details>
                    ) : (
                        <p>暂无巡查记录</p>
                    )}
                </>
            ) : null}
        </details>
    );
}
