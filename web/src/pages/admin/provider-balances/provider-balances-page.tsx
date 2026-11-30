import { Alert, App, Button, Form, Input, InputNumber, Spin } from "antd";
import { ArrowUpRight, Clock3, RefreshCw, Settings2, Wallet } from "lucide-react";
import { useCallback, useEffect, useRef, useState } from "react";
import { Link } from "react-router";
import { listProviderBalances, refreshProviderBalance, saveProviderBalance, type ProviderBalance, type ProviderBalanceConfig } from "@/services/api/provider-balances";
import { AdminPageFrame } from "../components/admin-shell";
import { AdminCheckbox, AdminSelect, AdminSwitch } from "../ui/controls";
import { AdminModal } from "../ui/overlays";
import "./provider-balances.css";

const units = ["CNY", "USD", "KFC", "积分", "¥"].map((value) => ({ value, label: value === "¥" ? "¥（上游自定义单位）" : value }));
const amount = (value: number) => value.toLocaleString("zh-CN", { minimumFractionDigits: 3, maximumFractionDigits: 8 });
const time = (value: string | null) => (value ? new Date(value).toLocaleString("zh-CN", { hour12: false }) : "尚未查询");

export default function ProviderBalancesPage() {
    const [rows, setRows] = useState<ProviderBalance[]>([]);
    const [loading, setLoading] = useState(true);
    const [error, setError] = useState("");
    const [busy, setBusy] = useState<string[]>([]);
    const [failures, setFailures] = useState<Record<string, string>>({});
    const [auto, setAuto] = useState(true);
    const [now, setNow] = useState(Date.now);
    const [editing, setEditing] = useState<ProviderBalance | null>(null);
    const rowRef = useRef(rows);
    rowRef.current = rows;
    const editingRef = useRef(editing);
    editingRef.current = editing;
    const inflight = useRef(new Map<string, AbortController>());
    const refresh = useCallback(async (ids: string[]) => {
        await Promise.allSettled(
            ids.map(async (id) => {
                if (inflight.current.has(id)) return;
                const controller = new AbortController();
                inflight.current.set(id, controller);
                setBusy([...inflight.current.keys()]);
                try {
                    const updated = await refreshProviderBalance(id, controller.signal);
                    if (controller.signal.aborted) return;
                    setRows((current) => current.map((row) => (row.id === id ? updated : row)));
                    setFailures((current) => ({ ...current, [id]: "" }));
                } catch (e) {
                    if (!controller.signal.aborted) setFailures((current) => ({ ...current, [id]: e instanceof Error ? e.message : "查询失败，请稍后重试" }));
                } finally {
                    if (inflight.current.get(id) === controller) inflight.current.delete(id);
                    if (!controller.signal.aborted) setBusy([...inflight.current.keys()]);
                }
            }),
        );
    }, []);
    const load = useCallback(
        async (signal?: AbortSignal) => {
            setLoading(true);
            setError("");
            try {
                const data = await listProviderBalances(signal);
                if (signal?.aborted) return;
                setRows(data);
                void refresh(data.filter((r) => r.mode === "auto").map((r) => r.id));
            } catch (e) {
                if (!signal?.aborted) setError(e instanceof Error ? e.message : "加载失败");
            } finally {
                if (!signal?.aborted) setLoading(false);
            }
        },
        [refresh],
    );
    useEffect(() => {
        const controller = new AbortController();
        const requests = inflight.current;
        void load(controller.signal);
        return () => {
            controller.abort();
            requests.forEach((request) => request.abort());
            requests.clear();
        };
    }, [load]);
    useEffect(() => {
        const tick = () => {
            setNow(Date.now());
            if (!auto) return;
            if (document.visibilityState !== "visible" || editingRef.current) return;
            void refresh(rowRef.current.filter((r) => r.mode === "auto").map((r) => r.id));
        };
        const timer = window.setInterval(tick, 60000);
        document.addEventListener("visibilitychange", tick);
        return () => {
            window.clearInterval(timer);
            document.removeEventListener("visibilitychange", tick);
        };
    }, [auto, refresh]);
    const isStale = (row: ProviderBalance) => row.stale || Boolean(failures[row.id]) || !row.snapshot.checkedAt || now - Date.parse(row.snapshot.checkedAt) > 180000;
    const connected = rows.filter((r) => r.status === "ok" && r.snapshot.scope === "account" && !isStale(r));
    const low = rows.filter((r) => r.lowBalance);
    return (
        <AdminPageFrame
            title="上游账户余额"
            description="集中查看模型供应商账户，及时安排充值。各币种单独显示。"
            scroll
            actions={
                <Button icon={<RefreshCw size={15} />} disabled={Boolean(editing)} loading={busy.length > 0} onClick={() => (rows.length ? void refresh(rows.filter((r) => r.mode === "auto").map((r) => r.id)) : void load())}>
                    刷新余额
                </Button>
            }
        >
            <div className="provider-balances">
                <div className="provider-balances-summary">
                    <div>
                        <Wallet size={20} />
                        <span>
                            <strong>
                                {connected.length} / {rows.length}
                            </strong>{" "}
                            账户已自动同步
                        </span>
                    </div>
                    <div className={low.length ? "provider-balance-warning" : ""}>{low.length} 个账户余额低于提醒值</div>
                    <label className="provider-balances-auto">
                        <AdminSwitch checked={auto} onChange={setAuto} aria-label="每分钟自动刷新余额" />
                        每分钟刷新
                    </label>
                </div>
                {error ? <Alert type="error" showIcon title={error} action={<Button onClick={() => void load()}>重新加载</Button>} /> : null}
                {loading && !rows.length ? (
                    <div className="provider-balances-loading">
                        <Spin />
                        正在读取账户配置
                    </div>
                ) : null}
                <div className="provider-balances-grid">
                    {rows.map((row) => {
                        const hasBalance = row.snapshot.amount !== null;
                        const stale = isStale(row);
                        const status =
                            row.mode === "manual"
                                ? hasBalance
                                    ? "手动记录"
                                    : "待手动核对"
                                : row.status === "ok" && !stale
                                  ? "已同步"
                                  : row.status === "needs_account_token"
                                    ? "待授权账户查询"
                                    : row.status === "key_only"
                                      ? "仅有密钥额度"
                                      : row.status === "auth_required"
                                        ? "查询授权失效"
                                        : row.status === "unavailable" || row.status === "unsupported"
                                          ? "查询异常"
                                          : hasBalance
                                            ? "待更新"
                                            : "待连接";
                        return (
                            <article className={`provider-balance-card${row.lowBalance ? " is-low" : ""}`} key={row.id}>
                                <header>
                                    <h2>{row.name}</h2>
                                    <span className={`provider-balance-status${status === "已同步" ? " is-live" : ""}`}>{status}</span>
                                </header>
                                <div className="provider-balance-label">{row.mode === "manual" ? "手动记录的账户余额" : "账户剩余余额"}</div>
                                <div className="provider-balance-amount">
                                    <strong>{hasBalance ? amount(row.snapshot.amount!) : "—"}</strong>
                                    <span>{row.snapshot.unit || row.thresholdUnit}</span>
                                </div>
                                <div className="provider-balance-notice" role="status">
                                    {row.lowBalance ? <p className="provider-balance-warning">{stale ? "上次记录已低于提醒值，请核对后充值" : "余额偏低，建议前往平台充值"}</p> : null}
                                    <p>{failures[row.id] || row.message}</p>
                                    {hasBalance && stale && row.mode !== "manual" ? <p>上次成功记录，当前余额待核实。</p> : null}
                                    {row.snapshot.keyUnlimited ? (
                                        <p>API Key：不限额度（不代表账户有余额）</p>
                                    ) : row.snapshot.keyRemaining !== null ? (
                                        <p>
                                            API Key 剩余额度：{amount(row.snapshot.keyRemaining)} {row.snapshot.unit}（非账户余额）
                                        </p>
                                    ) : null}
                                </div>
                                <dl>
                                    <div>
                                        <dt>提醒阈值</dt>
                                        <dd>
                                            {amount(row.threshold)} {row.thresholdUnit}
                                            {row.snapshot.unit && row.snapshot.unit !== row.thresholdUnit ? " · 单位不同，未比较" : ""}
                                        </dd>
                                    </div>
                                    <div>
                                        <dt>数据来源</dt>
                                        <dd>{row.snapshot.source || "尚无余额记录"}</dd>
                                    </div>
                                    <div>
                                        <dt>
                                            <Clock3 size={12} />
                                            数据时间
                                        </dt>
                                        <dd>{time(row.snapshot.checkedAt)}</dd>
                                    </div>
                                    {row.lastAttemptAt ? (
                                        <div>
                                            <dt>最近查询</dt>
                                            <dd>{time(row.lastAttemptAt)}</dd>
                                        </div>
                                    ) : null}
                                </dl>
                                <footer>
                                    <Button icon={<Settings2 size={14} />} disabled={busy.includes(row.id)} onClick={() => setEditing(row)}>
                                        配置
                                    </Button>
                                    <Button disabled={row.mode !== "auto"} loading={busy.includes(row.id)} onClick={() => void refresh([row.id])}>
                                        查询
                                    </Button>
                                    <a href={row.consoleUrl} target="_blank" rel="noopener noreferrer">
                                        控制台 / 充值
                                        <ArrowUpRight size={15} />
                                    </a>
                                </footer>
                            </article>
                        );
                    })}
                </div>
                <p className="provider-balances-footnote">仅管理员可见。自动查询有 60 秒缓存；隐藏页面时暂停刷新。手动记录不会自动扣减，不同平台的积分、KFC 与人民币不合并计算。</p>
            </div>
            {editing ? (
                <BalanceConfigModal
                    row={editing}
                    onCancel={() => setEditing(null)}
                    onSaved={(updated) => {
                        setRows((current) => current.map((row) => (row.id === updated.id ? updated : row)));
                        setFailures((current) => ({ ...current, [updated.id]: "" }));
                        setEditing(null);
                        if (updated.mode === "auto") void refresh([updated.id]);
                    }}
                />
            ) : null}
        </AdminPageFrame>
    );
}

function BalanceConfigModal({ row, onCancel, onSaved }: { row: ProviderBalance; onCancel: () => void; onSaved: (row: ProviderBalance) => void }) {
    const { message } = App.useApp();
    const [form] = Form.useForm<ProviderBalanceConfig>();
    const mode = Form.useWatch("mode", form) ?? row.mode;
    const [saving, setSaving] = useState(false);
    const [error, setError] = useState("");
    const submit = async () => {
        let values: ProviderBalanceConfig;
        try {
            values = await form.validateFields();
        } catch {
            return;
        }
        setSaving(true);
        setError("");
        try {
            const updated = await saveProviderBalance(row.id, { ...values, channelId: values.channelId || "", accountUserId: values.accountUserId || "", manualAmount: values.mode === "manual" ? values.manualAmount : undefined });
            message.success("账户余额配置已保存");
            onSaved(updated);
        } catch (e) {
            setError(e instanceof Error ? e.message : "保存失败");
        } finally {
            setSaving(false);
        }
    };
    return (
        <AdminModal title={`${row.name} · 余额配置`} open onCancel={onCancel} onOk={() => void submit()} confirmLoading={saving} cancelButtonProps={{ disabled: saving }} closable={!saving} maskClosable={!saving} okText="保存配置" width={560}>
            <Form
                form={form}
                layout="vertical"
                initialValues={{
                    mode: row.mode,
                    channelId: row.channelId,
                    threshold: row.threshold,
                    thresholdUnit: row.thresholdUnit,
                    accountUserId: row.accountUserId,
                    manualAmount: row.mode === "manual" ? (row.snapshot.amount ?? undefined) : undefined,
                    manualUnit: row.snapshot.unit || row.thresholdUnit,
                }}
            >
                {error ? <Alert type="error" showIcon title={error} className="mb-4" /> : null}
                <Form.Item name="mode" label="余额来源" rules={[{ required: true }]}>
                    <AdminSelect
                        options={[
                            { value: "auto", label: "自动查询", disabled: !row.autoSupported },
                            { value: "manual", label: "手动记录" },
                        ]}
                    />
                </Form.Item>
                {!row.autoSupported ? <p className="provider-balance-config-help">{row.setupHint || "该平台尚未接通自动余额查询，请在控制台核对后手动记录。"}</p> : null}
                {mode === "auto" ? (
                    <>
                        <Form.Item name="channelId" label="关联已有渠道" rules={[{ required: true, message: "请选择同平台渠道" }]} extra={<Link to="/admin/channels">前往渠道与模型配置</Link>}>
                            <AdminSelect placeholder="选择账户对应的渠道" options={row.channels.map((c) => ({ value: c.id, label: `${c.name}${c.hasKey ? "" : "（未配置模型密钥）"}` }))} />
                        </Form.Item>
                        {row.accountTokenSupported ? (
                            <>
                                <p className="provider-balance-config-help">
                                    读取账户余额需要该平台「个人设置 / 个人信息」中的账户访问令牌。模型 API Key 只能查询密钥额度。令牌仅在服务器加密保存；更换渠道时需重新填写。如平台不提供账户令牌，可切换为手动记录。
                                </p>
                                <Form.Item name="accountToken" label="账户访问令牌" extra={row.hasAccountToken ? "已保存，留空保持原值" : "尚未配置"}>
                                    <Input.Password autoComplete="new-password" placeholder="留空不修改" maxLength={4096} />
                                </Form.Item>
                                <Form.Item name="accountUserId" label="平台用户 ID（部分平台要求）">
                                    <Input inputMode="numeric" maxLength={20} placeholder="平台个人信息中的数字 ID" />
                                </Form.Item>
                                {row.hasAccountToken ? (
                                    <Form.Item name="clearAccountToken" valuePropName="checked">
                                        <AdminCheckbox>清除已保存的账户查询令牌</AdminCheckbox>
                                    </Form.Item>
                                ) : null}
                            </>
                        ) : (
                            <p className="provider-balance-config-help">使用关联渠道已有的 API Key 查询余额，不发起模型生成。</p>
                        )}
                    </>
                ) : (
                    <div className="provider-balance-form-pair">
                        <Form.Item name="manualAmount" label="账户剩余余额" rules={[{ required: true, message: "请输入核对后的余额" }]}>
                            <InputNumber className="w-full" min={-1000000000} max={1000000000} precision={8} />
                        </Form.Item>
                        <Form.Item name="manualUnit" label="余额单位" rules={[{ required: true }]}>
                            <AdminSelect options={units} />
                        </Form.Item>
                    </div>
                )}
                <div className="provider-balance-form-pair">
                    <Form.Item name="threshold" label="低余额提醒值" rules={[{ required: true, message: "请输入提醒值" }]}>
                        <InputNumber className="w-full" min={0} max={1000000000} precision={3} />
                    </Form.Item>
                    <Form.Item name="thresholdUnit" label="提醒单位" rules={[{ required: true }]}>
                        <AdminSelect options={units} />
                    </Form.Item>
                </div>
                <p className="provider-balance-config-help">提醒显示在此看板。只有余额与提醒单位一致时才比较；¥ 保留上游定义，不自动换算成人民币。保存手动记录不会修改上游真实余额。</p>
            </Form>
        </AdminModal>
    );
}
