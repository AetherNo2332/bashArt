import { useState, type FormEvent } from "react";
import { Link } from "react-router";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Button, Input, App, Alert } from "antd";
import { ShieldCheck, ArrowLeft, Upload } from "lucide-react";
import { useUserStore } from "@/stores/use-user-store";
import { categoryLabels, statusLabels, getReportContact, getMyReports, submitReport, uploadReportEvidence } from "@/services/api/moderation";
import "./safety.css";

export default function SafetyPage() {
    const user = useUserStore((s) => s.user);
    const contact = useQuery({ queryKey: ["report-contact"], queryFn: getReportContact, retry: false });
    return (
        <main className="studio-safety-page">
            <div className="studio-safety-wrap">
                <Link to="/create" className="studio-safety-back">
                    <ArrowLeft size={16} /> 返回 Studio
                </Link>
                <header className="studio-safety-heading">
                    <ShieldCheck size={32} />
                    <div>
                        <h1>举报与申诉</h1>
                        <p>共同维护一个安心创作的空间。</p>
                    </div>
                </header>
                <section className="studio-safety-card space-y-3" aria-label="举报联系方式">
                    <h2>联系我们</h2>
                    {contact.isError ? (
                        <Alert type="error" title="联系方式暂时读取失败" action={<Button onClick={() => void contact.refetch()}>重试</Button>} />
                    ) : contact.isPending ? (
                        <p>正在读取联系方式…</p>
                    ) : (
                        <>
                            <p>举报邮箱：{contact.data.reportEmail ? <a href={`mailto:${contact.data.reportEmail}`}>{contact.data.reportEmail}</a> : "待配置"}</p>
                            {contact.data.reportPhone && <p>举报电话：{contact.data.reportPhone}</p>}
                        </>
                    )}
                    <p className="studio-safety-muted">请说明问题所在页面或任务编号、具体情况及相关证据。不要提交密码、验证码、密钥或无关个人信息。未登录也可以通过邮箱举报。</p>
                </section>
                {user ? (
                    <ReportForm />
                ) : (
                    <section className="studio-safety-card">
                        <p>登录后可在线提交，并查看处理结果。</p>
                        <Link to="/login?next=%2Fsafety" className="studio-safety-back">
                            登录并提交举报
                        </Link>
                    </section>
                )}
            </div>
        </main>
    );
}

export function ReportForm() {
    const user = useUserStore((s) => s.user);
    const { message } = App.useApp();
    const client = useQueryClient();
    const [category, setCategory] = useState("other");
    const [description, setDescription] = useState("");
    const [location, setLocation] = useState("");
    const [resourceId, setResourceId] = useState("");
    const [contact, setContact] = useState("");
    const [attachments, setAttachments] = useState<Array<{ id: string; name: string }>>([]);
    const [busy, setBusy] = useState(false);
    const [uploading, setUploading] = useState(false);
    const [error, setError] = useState("");
    const [receipt, setReceipt] = useState("");
    const [page, setPage] = useState(1);
    const reports = useQuery({ queryKey: ["my-reports", user?.id, page], queryFn: () => getMyReports(page), enabled: !!user, retry: false });
    const submit = async (event: FormEvent) => {
        event.preventDefault();
        if (busy || uploading) return;
        setError("");
        setReceipt("");
        if (description.trim().length < 5 || (!location.trim() && !resourceId.trim())) {
            setError("请填写问题位置及至少 5 字的详细说明");
            return;
        }
        setBusy(true);
        try {
            const row = await submitReport({ category, description, location, contact, resourceId, evidenceIds: attachments.map((a) => a.id) });
            setReceipt(row.id);
            setDescription("");
            setAttachments([]);
            await client.invalidateQueries({ queryKey: ["my-reports"] });
        } catch (e) {
            setError(`${e instanceof Error ? e.message : "提交失败"}。若网络中断，请先查看下方记录再重试。`);
        } finally {
            setBusy(false);
        }
    };
    const upload = async (file?: File) => {
        if (!file || uploading || busy) return;
        if (attachments.length >= 6 || file.size > 20 * 1024 * 1024 || !/\.(png|jpe?g|webp|gif|bmp|mp4|webm|mov|avi|mkv)$/i.test(file.name)) {
            message.error("最多 6 份图片或视频，每份不超过 20MB");
            return;
        }
        setUploading(true);
        setError("");
        try {
            const row = await uploadReportEvidence(file);
            setAttachments((items) => [...items, row]);
        } catch (e) {
            setError(e instanceof Error ? e.message : "证据上传失败");
        } finally {
            setUploading(false);
        }
    };
    return (
        <>
            <form className="studio-safety-card space-y-4" onSubmit={submit}>
                <h2>提交举报 / 申诉</h2>
                <label className="studio-safety-field">
                    问题类型
                    <select value={category} onChange={(e) => setCategory(e.target.value)} disabled={busy}>
                        {Object.entries(categoryLabels).map(([value, label]) => (
                            <option key={value} value={value}>
                                {label}
                            </option>
                        ))}
                    </select>
                </label>
                <label className="studio-safety-field">
                    问题位置
                    <Input aria-label="问题位置" maxLength={1000} value={location} onChange={(e) => setLocation(e.target.value)} placeholder="页面地址、作品或任务编号" disabled={busy} />
                </label>
                <details>
                    <summary>关联自己的资源（可选）</summary>
                    <Input className="mt-3" aria-label="关联资源编号" maxLength={36} value={resourceId} onChange={(e) => setResourceId(e.target.value)} placeholder="资源编号；他人的内容请填写上方问题位置" disabled={busy} />
                </details>
                <label className="studio-safety-field">
                    详细说明
                    <Input.TextArea aria-label="举报详细说明" value={description} onChange={(e) => setDescription(e.target.value)} rows={5} maxLength={4000} showCount disabled={busy} />
                </label>
                <label className="studio-safety-field">
                    回复联系方式（可选）
                    <Input aria-label="回复联系方式" maxLength={200} value={contact} onChange={(e) => setContact(e.target.value)} placeholder="邮箱或电话；处理结果也会显示在下方" disabled={busy} />
                </label>
                <label className="studio-safety-upload">
                    <Upload size={16} />
                    {uploading ? "正在上传…" : "添加图片或视频证据"}
                    <input
                        type="file"
                        aria-label="上传举报证据"
                        accept="image/png,image/jpeg,image/webp,image/gif,image/bmp,video/mp4,video/webm,video/quicktime,.avi,.mkv"
                        disabled={busy || uploading || attachments.length >= 6}
                        onChange={(e) => {
                            void upload(e.target.files?.[0]);
                            e.target.value = "";
                        }}
                    />
                </label>
                <ul>
                    {attachments.map((a) => (
                        <li key={a.id} className="flex items-center justify-between gap-3">
                            <span className="truncate">{a.name}</span>
                            <Button disabled={busy} size="small" onClick={() => setAttachments((items) => items.filter((item) => item.id !== a.id))}>
                                移除
                            </Button>
                        </li>
                    ))}
                </ul>
                <p className="studio-safety-muted">提交后会保留举报说明和关联证据供人工核查，证据文件暂不能删除。举报记录仅本人及授权管理员可见。</p>
                {error && <Alert role="alert" type="error" title={error} />}
                {receipt && <Alert role="status" type="success" title="已收到举报，将由管理员人工核查" description={`记录编号：${receipt}`} />}
                <Button htmlType="submit" type="primary" loading={busy} disabled={uploading}>
                    提交举报
                </Button>
            </form>
            <section className="studio-safety-card space-y-4">
                <h2>我的举报记录</h2>
                {reports.isError ? (
                    <Alert type="error" title="举报记录读取失败" action={<Button onClick={() => void reports.refetch()}>重试</Button>} />
                ) : reports.isPending ? (
                    <p>正在读取…</p>
                ) : !reports.data.items.length ? (
                    <p className="studio-safety-muted">暂无举报记录</p>
                ) : (
                    reports.data.items.map((r) => (
                        <article key={r.id} className="studio-safety-record">
                            <strong>
                                {statusLabels[r.status] || r.status} · {categoryLabels[r.category]}
                            </strong>
                            <p className="whitespace-pre-wrap break-words">{r.description}</p>
                            <p className="studio-safety-muted break-all">
                                {new Date(r.createdAt).toLocaleString()} · {r.id}
                            </p>
                            {r.publicReply && <p className="whitespace-pre-wrap">处理回复：{r.publicReply}</p>}
                        </article>
                    ))
                )}
                <div className="flex items-center gap-3">
                    <Button disabled={page === 1} onClick={() => setPage((p) => p - 1)}>
                        上一页
                    </Button>
                    <span>第 {page} 页</span>
                    <Button disabled={!reports.data || page * 20 >= reports.data.total} onClick={() => setPage((p) => p + 1)}>
                        下一页
                    </Button>
                </div>
            </section>
        </>
    );
}
