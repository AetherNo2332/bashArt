import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Alert, Button, Pagination, Select, Spin } from "antd";
import { Link } from "react-router";
import { formatAbsoluteDateTime } from "@/lib/relative-time";
import { categoryLabels, getModerationCases, getModerationDetail, statusLabels } from "@/services/api/moderation";
import { AdminPageFrame } from "../components/admin-shell";
import { ModerationCasePanel } from "./moderation-case-panel";
import { ModerationOperations } from "./moderation-operations";

const statusOptions = [{ value: "", label: "全部" }, ...Object.entries(statusLabels).map(([value, label]) => ({ value, label }))];

export default function ModerationPage() {
    const [status, setStatus] = useState("pending");
    const [page, setPage] = useState(1);
    const [selected, setSelected] = useState("");
    const cases = useQuery({ queryKey: ["moderation-cases", status, page], queryFn: () => getModerationCases(status, page), retry: false });
    const detail = useQuery({ queryKey: ["moderation-detail", selected], queryFn: () => getModerationDetail(selected), enabled: Boolean(selected), retry: false });

    return (
        <AdminPageFrame title="内容审核" description="核查举报、管理资源隔离并记录处置结果" scroll>
            <div className="space-y-4">
                <ModerationOperations />
                <div className="flex flex-wrap items-center gap-3 text-sm">
                    <Link to="/safety">举报入口</Link>
                    <Link to="/admin/resources">检查存储资源</Link>
                    <Link to="/admin/users">用户管理</Link>
                </div>
                <div className="grid items-start gap-4 xl:grid-cols-[minmax(16rem,1fr)_minmax(0,2fr)]">
                    <section className="space-y-3 rounded-xl border border-border p-4" aria-label="审核队列">
                        <div className="flex flex-wrap items-center gap-2">
                            <Select
                                aria-label="审核状态筛选"
                                options={statusOptions}
                                value={status}
                                onChange={(value) => {
                                    setStatus(value);
                                    setPage(1);
                                }}
                            />
                            <Button loading={cases.isFetching} onClick={() => void cases.refetch()}>
                                刷新队列
                            </Button>
                        </div>
                        {cases.isPending ? <p role="status">正在读取审核队列…</p> : null}
                        {cases.isError ? <Alert type="error" title={cases.error.message} /> : null}
                        {cases.isSuccess && !cases.data.items.length ? <p>当前筛选下没有案件</p> : null}
                        {cases.data?.items.map((row) => (
                            <button
                                type="button"
                                key={row.id}
                                aria-pressed={selected === row.id}
                                onClick={() => setSelected(row.id)}
                                className="block w-full space-y-1 rounded-lg border border-border p-3 text-left aria-pressed:border-primary aria-pressed:bg-primary/5"
                            >
                                <strong>
                                    {categoryLabels[row.category] ?? row.category} · {statusLabels[row.status] ?? row.status}
                                </strong>
                                <span className="line-clamp-2 block break-words text-sm">{row.description}</span>
                                <span className="block text-xs text-foreground/60">{formatAbsoluteDateTime(row.createdAt)}</span>
                            </button>
                        ))}
                        {cases.data ? <Pagination current={page} pageSize={cases.data.limit} total={cases.data.total} showSizeChanger={false} onChange={setPage} /> : null}
                    </section>
                    {!selected ? <p className="rounded-xl border border-border p-4">选择案件后查看举报内容与处置记录。</p> : null}
                    {selected && detail.isPending ? <Spin aria-label="正在读取案件" /> : null}
                    {selected && detail.isError ? <Alert type="error" title={detail.error.message} action={<Button onClick={() => void detail.refetch()}>重试</Button>} /> : null}
                    {detail.isSuccess ? <ModerationCasePanel key={detail.data.case.id} detail={detail.data} refreshing={detail.isFetching} /> : null}
                </div>
            </div>
        </AdminPageFrame>
    );
}
