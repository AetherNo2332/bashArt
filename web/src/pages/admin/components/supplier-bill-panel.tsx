import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Alert, App, Button, Form, Input } from "antd";
import { saveAs } from "file-saver";
import { formatAbsoluteDateTime } from "@/lib/relative-time";
import type { ApiCallLog } from "@/services/api/auth";
import { ApiError } from "@/services/api/request";
import { getSupplierBills, recordSupplierBill, type SupplierBillInput } from "@/services/api/supplier-bills";

type BillFields = Omit<SupplierBillInput, "evidenceSha256">;
const maxEvidenceBytes = 25 * 1024 * 1024;

async function hashEvidence(file?: File) {
    if (!file) return "";
    if (file.size > maxEvidenceBytes) throw new Error("账单原文件最大为 25 MB");
    if (!globalThis.crypto?.subtle) throw new Error("请通过 HTTPS 打开后台以计算账单文件摘要");
    const digest = await crypto.subtle.digest("SHA-256", await file.arrayBuffer());
    return Array.from(new Uint8Array(digest), (byte) => byte.toString(16).padStart(2, "0")).join("");
}

export function SupplierBillPanel({ log }: { log: ApiCallLog }) {
    const { message } = App.useApp();
    const client = useQueryClient();
    const [form] = Form.useForm<BillFields>();
    const [evidence, setEvidence] = useState<File>();
    const [fileInputVersion, setFileInputVersion] = useState(0);
    const queryKey = ["supplier-bills", log.id];
    const records = useQuery({ queryKey, queryFn: () => getSupplierBills(log.id), retry: false });
    const save = useMutation({
        mutationFn: async (fields: BillFields) => recordSupplierBill(log.id, { ...fields, note: fields.note ?? "", evidenceSha256: await hashEvidence(evidence) }),
        onSuccess: async () => {
            form.resetFields(["billReference", "amount", "note"]);
            setEvidence(undefined);
            setFileInputVersion((version) => version + 1);
            await client.invalidateQueries({ queryKey });
            message.success("供应商账单已登记");
        },
        onError: async (error) => {
            if (error instanceof ApiError && error.status === 409) await client.invalidateQueries({ queryKey });
        },
    });

    const download = () => {
        if (!records.data?.length) return;
        const contents = JSON.stringify({ logId: log.id, exportedAt: new Date().toISOString(), records: records.data }, null, 2);
        saveAs(new Blob([contents], { type: "application/json;charset=utf-8" }), `supplier-bills-${log.id}.json`);
    };

    return (
        <section className="api-log-detail-section space-y-3" aria-labelledby="supplier-bills-heading">
            <div className="flex flex-wrap items-center justify-between gap-2">
                <h2 id="supplier-bills-heading" className="font-semibold">
                    供应商账单对账
                </h2>
                <Button onClick={download} disabled={!records.data?.length || records.isError}>
                    导出对账记录
                </Button>
            </div>
            {records.isPending ? <p role="status">正在读取对账记录…</p> : null}
            {records.isError ? <Alert type="error" title={records.error.message} action={<Button onClick={() => void records.refetch()}>重试</Button>} /> : null}
            {records.isSuccess && !records.data.length ? <p>暂无人工对账记录</p> : null}
            {records.data?.map((row) => (
                <div key={row.id} className="space-y-1 rounded-lg border border-border p-3 text-sm">
                    <p>
                        {row.billReference || row.providerRequestId} · 实扣 {(row.actualCostMicros / 1_000_000).toFixed(6)} {row.currency}
                    </p>
                    {row.estimateAvailable ? (
                        <p>
                            估算 {(row.estimatedCostMicros / 1_000_000).toFixed(6)} {row.currency}
                        </p>
                    ) : null}
                    <p>
                        {formatAbsoluteDateTime(row.createdAt)}
                        {row.note ? ` · ${row.note}` : ""}
                    </p>
                </div>
            ))}
            <Form<BillFields> form={form} layout="vertical" initialValues={{ currency: "CNY", providerRequestId: log.providerRequestId || "" }} disabled={save.isPending || !records.isSuccess} onFinish={(fields) => save.mutate(fields)}>
                <p className="mb-3 text-sm text-foreground/65">供应商任务号和账单流水号至少填一项。请按账单原币种登记，用户积分由原订单结算。</p>
                <div className="grid gap-x-3 sm:grid-cols-2">
                    <Form.Item name="providerRequestId" label="供应商任务号">
                        <Input maxLength={160} />
                    </Form.Item>
                    <Form.Item name="billReference" label="账单流水号">
                        <Input maxLength={120} />
                    </Form.Item>
                    <Form.Item name="currency" label="原币种" rules={[{ required: true }]}>
                        <Input maxLength={3} placeholder="CNY" />
                    </Form.Item>
                    <Form.Item name="amount" label="实际净扣费" rules={[{ required: true }]}>
                        <Input inputMode="decimal" maxLength={24} placeholder="0.000000" />
                    </Form.Item>
                </div>
                <label className="mb-3 block text-sm">
                    账单原文件（可选，仅计算摘要）
                    <input key={fileInputVersion} className="mt-1 block w-full" type="file" disabled={save.isPending || !records.isSuccess} onChange={(event) => setEvidence(event.target.files?.[0])} />
                </label>
                <Form.Item name="note" label="核对备注">
                    <Input.TextArea maxLength={500} />
                </Form.Item>
                {save.isError ? <Alert type="error" className="mb-3" title={save.error.message} /> : null}
                <Button type="primary" htmlType="submit" loading={save.isPending}>
                    登记实际账单
                </Button>
            </Form>
        </section>
    );
}
