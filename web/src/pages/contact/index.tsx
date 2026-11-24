import { ArrowLeft, ArrowUpRight, MessageCircle } from "lucide-react";
import { Link } from "react-router";
import { ContactQRCode } from "@/components/contact/contact-qr-code";
import { SiteComplianceFooter } from "@/components/layout/site-compliance-footer";
import { appearanceLogoURL, useAppearanceStore } from "@/stores/use-appearance-store";
import { useUserStore } from "@/stores/use-user-store";
import "./contact.css";

export default function ContactPage() {
    const appearance = useAppearanceStore((state) => state.appearance);
    const resolved = useAppearanceStore((state) => state.resolved);
    const isAdmin = useUserStore((state) => state.user?.role === "admin");
    const brand = appearance.brandName || "Studio";
    return (
        <div className="studio-contact-page">
            <header className="studio-contact-header">
                <Link to="/" className="studio-contact-brand" aria-label={`${brand} 首页`}>
                    <img src={appearanceLogoURL(appearance, "dark")} alt="" width={36} height={42} />
                    <span>{brand}</span>
                </Link>
                <Link to="/create" className="studio-contact-workspace">
                    进入创作空间 <ArrowUpRight size={16} aria-hidden="true" />
                </Link>
            </header>
            <main className="studio-contact-main">
                <section className="studio-contact-copy" aria-labelledby="contact-heading">
                    <span className="studio-contact-eyebrow">
                        <span aria-hidden="true" /> LET’S CONNECT
                    </span>
                    <h1 id="contact-heading">
                        联系我们
                        <span>
                            让好想法，
                            <br />
                            有新的回响。
                        </span>
                    </h1>
                    <p>使用中的疑问、创作中的建议，或一个值得一起实现的想法。我们期待与你交流，让 {brand} 更贴近每一次创作。</p>
                    <ul className="studio-contact-topics" aria-label="交流方向">
                        <li>
                            <span>01</span> 使用帮助
                        </li>
                        <li>
                            <span>02</span> 产品反馈
                        </li>
                        <li>
                            <span>03</span> 合作交流
                        </li>
                    </ul>
                    <Link to="/" className="studio-contact-back">
                        <ArrowLeft size={15} aria-hidden="true" /> 返回首页
                    </Link>
                </section>
                <section className="studio-contact-card" aria-labelledby="contact-qr-heading">
                    <div className="studio-contact-card-heading">
                        <MessageCircle size={20} strokeWidth={1.4} aria-hidden="true" />
                        <span>{brand} · 与我们联系</span>
                    </div>
                    <ContactQRCode src={appearance.contactQrUrl} loading={!resolved} />
                    <h2 id="contact-qr-heading">{appearance.contactQrUrl ? "扫一扫，开启交流" : "联系入口，正在准备"}</h2>
                    <p>{appearance.contactQrUrl ? "请使用对应应用扫码。手机浏览时，可打开原图并长按保存后识别。" : "联系方式上线后，会在这里展示。感谢你对 Studio 的关注。"}</p>
                    {appearance.contactQrUrl ? (
                        <a className="studio-contact-image-link" href={appearance.contactQrUrl} target="_blank" rel="noopener noreferrer">
                            打开二维码原图 <ArrowUpRight size={14} aria-hidden="true" />
                        </a>
                    ) : null}
                    {isAdmin ? (
                        <Link to="/admin/settings/appearance?tab=contact" className="studio-contact-admin">
                            管理联系二维码 <ArrowUpRight size={14} aria-hidden="true" />
                        </Link>
                    ) : null}
                </section>
            </main>
            <SiteComplianceFooter className="studio-contact-footer" />
        </div>
    );
}
