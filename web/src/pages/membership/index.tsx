import { App, Button, Select, Skeleton, Tag } from "antd";
import { useQueryClient } from "@tanstack/react-query";
import { BookOpen, Check, Crown, LockKeyhole, RefreshCw } from "lucide-react";
import { useCallback, useEffect, useRef, useState } from "react";
import { Link } from "react-router";
import { AppModal } from "@/components/ui/product/app-modal";
import { usePaymentOrderFlow } from "@/components/payment/use-payment-order-flow";
import { formatCredits } from "@/constant/credits";
import { accountFileStorageUsageQueryKey, formatStorageCapacity } from "@/lib/account-storage-usage";
import { MEMBERSHIP_OPEN } from "@/lib/membership-availability";
import { storageGrantsQueryKey } from "@/services/api/storage-grants";
import { getMembership, getMembershipContent, listMembershipContents, membershipTierName, type MembershipStatus, type MembershipContent } from "@/services/api/membership";
import { listPaymentProviders, listTopupProducts, type PaymentProvider, type TopupProduct } from "@/services/api/payments";
import { useUserStore } from "@/stores/use-user-store";
import "./membership.css";

const date = (value: string) => new Date(value).toLocaleString("zh-CN", { hour12: false });

export default function MembershipPage() {
    return MEMBERSHIP_OPEN ? <MembershipAvailablePage /> : <MembershipComingSoon />;
}

function MembershipComingSoon() {
    const user = useUserStore((state) => state.user);
    return (
        <div className="studio-membership studio-membership-coming-soon">
            <section className="studio-membership-coming-card" aria-labelledby="membership-coming-title">
                <span className="studio-membership-coming-icon" aria-hidden="true">
                    <Crown size={26} />
                </span>
                <span className="studio-membership-coming-label">STUDIO MEMBERSHIP</span>
                <h1 id="membership-coming-title">
                    会员服务
                    <br />
                    <span>敬请期待</span>
                </h1>
                <p>我们正在准备更好的创作权益，会员服务暂未开放。</p>
                <div className="studio-membership-coming-actions">
                    <Link className="studio-membership-coming-link" to="/create">
                        继续创作 <span aria-hidden="true">↗</span>
                    </Link>
                    {user?.role === "admin" ? (
                        <Link className="studio-membership-coming-admin" to="/admin/payments">
                            管理套餐与支付渠道
                        </Link>
                    ) : null}
                </div>
            </section>
        </div>
    );
}

function MembershipAvailablePage() {
    const { message } = App.useApp();
    const queryClient = useQueryClient();
    const user = useUserStore((s) => s.user);
    const [data, setData] = useState<{ status: MembershipStatus; products: TopupProduct[]; providers: PaymentProvider[]; contents: MembershipContent[] } | null>(null);
    const [error, setError] = useState("");
    const [loading, setLoading] = useState(false);
    const [provider, setProvider] = useState("");
    const [content, setContent] = useState<(MembershipContent & { content: string }) | null>(null);
    const [reading, setReading] = useState("");
    const requestSequence = useRef(0);
    const actorId = useRef(user?.id);
    actorId.current = user?.id;
    const load = useCallback(async () => {
        const sequence = ++requestSequence.current;
        setLoading(true);
        setError("");
        try {
            const [status, products, providers, contents] = await Promise.all([getMembership(), listTopupProducts(), listPaymentProviders(), listMembershipContents()]);
            if (sequence !== requestSequence.current) return;
            const available = providers.providers.filter((p) => p.enabled && p.configured && p.pluginEnabled);
            setData({ status, products: products.products.filter((p) => p.kind === "membership"), providers: available, contents: contents.contents });
            setProvider((current) => (available.some((p) => p.id === current) ? current : available[0]?.id || ""));
        } catch (e) {
            if (sequence === requestSequence.current) setError(e instanceof Error ? e.message : "加载失败，请稍后重试");
        } finally {
            if (sequence === requestSequence.current) setLoading(false);
        }
    }, [user?.id]);
    useEffect(() => {
        setData(null);
        setContent(null);
        void load();
        const refresh = () => {
            void load();
        };
        window.addEventListener("wallet:updated", refresh);
        return () => {
            requestSequence.current++;
            window.removeEventListener("wallet:updated", refresh);
        };
    }, [load]);
    const payment = usePaymentOrderFlow({
        onGranted: async () => {
            window.dispatchEvent(new CustomEvent("wallet:updated"));
            await Promise.all([queryClient.invalidateQueries({ queryKey: accountFileStorageUsageQueryKey }), queryClient.invalidateQueries({ queryKey: storageGrantsQueryKey })]);
        },
    });
    const lastPurchase = useRef("");
    const purchase = (id: string) => {
        const key = `${id}:${provider}`;
        if (lastPurchase.current !== key) {
            payment.resetIdempotency();
            lastPurchase.current = key;
        }
        void payment.start(id, provider);
    };
    const read = async (id: string) => {
        const reader = actorId.current;
        setReading(id);
        try {
            const result = await getMembershipContent(id);
            if (actorId.current === reader) setContent(result);
        } catch (e) {
            if (actorId.current === reader) message.error(e instanceof Error ? e.message : "读取失败");
        } finally {
            if (actorId.current === reader) setReading("");
        }
    };
    const rank = { free: 0, creator: 1, pro: 2 };
    return (
        <div className="studio-membership">
            <header className="studio-membership-intro">
                <div>
                    <span className="studio-membership-emblem">
                        <Crown size={24} />
                    </span>
                    <h1>给创作，更多可能。</h1>
                    <p>选择适合你的创作节奏。会员权益与生成平台 Token，清晰分开。</p>
                </div>
                <Button icon={<RefreshCw size={15} />} loading={loading} onClick={() => void load()}>
                    刷新权益
                </Button>
            </header>
            {error ? (
                <div className="studio-membership-notice" role="alert">
                    {error}
                    <Button onClick={() => void load()}>重新加载</Button>
                </div>
            ) : !data ? (
                <Skeleton active paragraph={{ rows: 8 }} />
            ) : (
                <>
                    <section className="studio-membership-status" aria-label="当前会员">
                        <div>
                            <span>当前身份</span>
                            <strong>{membershipTierName(data.status.tier)}</strong>
                            <p>{data.status.expiresAt ? `有效至 ${date(data.status.expiresAt)}` : "基础画布与已有作品继续可用"}</p>
                        </div>
                        <Tag color="gold">手动续费 · 不自动扣款</Tag>
                    </section>
                    <div className="studio-membership-section-title">
                        <h2>会员套餐</h2>
                        {user?.role === "admin" ? <Link to="/admin/payments">管理套餐与支付渠道 →</Link> : null}
                    </div>
                    <div className="studio-membership-plans">
                        {data.products.length ? (
                            data.products.map((p) => (
                                <article className="studio-membership-plan" key={p.id}>
                                    <Crown size={23} />
                                    <h3>{p.name}</h3>
                                    <p>{p.description || `${membershipTierName(p.membershipTier || "creator")}，有效 ${p.membershipDays} 天`}</p>
                                    <div className="studio-membership-price">
                                        ¥{(p.amountFen / 100).toFixed(2)}
                                        <small>/ {p.membershipDays} 天</small>
                                    </div>
                                    <ul>
                                        <li>
                                            <Check size={15} />
                                            {membershipTierName(p.membershipTier || "creator")}内容访问
                                        </li>
                                        <li>
                                            <Check size={15} />
                                            {formatCredits(p.creditsMicrocredits)} 平台 Token，购买后一次性到账
                                        </li>
                                        <li>
                                            <Check size={15} />
                                            {formatStorageCapacity(p.storageBytes)} 有效期内额外存储
                                        </li>
                                    </ul>
                                    <Button block type="primary" loading={payment.creating} disabled={!p.canPurchase || !provider} onClick={() => purchase(p.id)}>
                                        {!provider ? "收款尚未开放" : !p.canPurchase ? "暂不可购买" : data.status.tier === p.membershipTier ? "购买并续期" : "购买会员"}
                                    </Button>
                                </article>
                            ))
                        ) : (
                            <div className="studio-membership-notice">会员套餐正在准备中，暂未上架。{user?.role === "admin" ? <Link to="/admin/payments">前往后台创建会员套餐</Link> : null}</div>
                        )}
                    </div>
                    {data.providers.length ? (
                        <label className="studio-membership-provider">
                            支付方式
                            <Select aria-label="会员支付方式" value={provider} onChange={setProvider} options={data.providers.map((p) => ({ value: p.id, label: p.name }))} />
                        </label>
                    ) : (
                        <p className="studio-membership-muted">支付渠道尚未配置完成，当前不接受付款。</p>
                    )}
                    <details className="studio-membership-rules">
                        <summary>购买与到期说明</summary>
                        <p>
                            同等级续费从原到期时间顺延；不同等级独立计时、不折抵，重叠时享受较高等级的内容权限。每次购买的平台 Token一次性到账，续费平台 Token也立即到账，已到账平台
                            Token不随会员到期清零。额外存储仅在对应会员时段生效，到期不自动删除作品；超额后按平台存储规则限制新增。模型生成仍按平台 Token计费。退款需联系平台人工核对，本站暂不支持自动原路退款。
                        </p>
                    </details>
                    <div className="studio-membership-section-title">
                        <h2>会员内容库</h2>
                        {user?.role === "admin" ? <Link to="/admin/membership">发布与管理内容 →</Link> : null}
                    </div>
                    <div className="studio-membership-library">
                        {data.contents.length ? (
                            data.contents.map((item) => (
                                <article className="studio-membership-content-card" key={item.id}>
                                    <BookOpen size={22} />
                                    <div>
                                        <Tag>{membershipTierName(item.tier)}</Tag>
                                        <h3>{item.title}</h3>
                                        <p>{item.summary}</p>
                                    </div>
                                    <Button
                                        icon={rank[data.status.tier] < rank[item.tier] && user?.role !== "admin" ? <LockKeyhole size={15} /> : undefined}
                                        loading={reading === item.id}
                                        disabled={rank[data.status.tier] < rank[item.tier] && user?.role !== "admin"}
                                        onClick={() => void read(item.id)}
                                    >
                                        {rank[data.status.tier] < rank[item.tier] && user?.role !== "admin" ? "需开通相应会员" : "阅读内容"}
                                    </Button>
                                </article>
                            ))
                        ) : (
                            <div className="studio-membership-notice">创作方法、提示词与模板将在这里发布，目前暂无已上架内容。</div>
                        )}
                    </div>
                    <h2>开通与续费记录</h2>
                    <div className="studio-membership-history">
                        {data.status.grants.length ? (
                            data.status.grants.map((g) => (
                                <div key={g.id}>
                                    <span>
                                        <strong>{g.productName}</strong>
                                        <small>
                                            {date(g.startsAt)} — {date(g.expiresAt)}
                                        </small>
                                    </span>
                                    <Tag>{new Date(g.expiresAt) <= new Date(data.status.serverTime) ? "已到期" : new Date(g.startsAt) > new Date(data.status.serverTime) ? "待生效" : "生效中"}</Tag>
                                    <Button size="small" onClick={() => void payment.showOrder(g.paymentOrderId)}>
                                        查看订单
                                    </Button>
                                </div>
                            ))
                        ) : (
                            <p className="studio-membership-muted">还没有会员购买记录。</p>
                        )}
                    </div>
                </>
            )}
            {payment.dialog}
            <AppModal open={!!content} title={content?.title} footer={<Button onClick={() => setContent(null)}>关闭</Button>} onCancel={() => setContent(null)} width={760}>
                <p>{content?.summary}</p>
                <pre className="studio-membership-reader">{content?.content}</pre>
            </AppModal>
        </div>
    );
}
