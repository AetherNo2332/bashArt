import { useState } from "react";
import { QrCode } from "lucide-react";
import "./contact-qr-code.css";

export function ContactQRCode({ src, loading = false }: { src: string; loading?: boolean }) {
    const [failedSource, setFailedSource] = useState("");
    const failed = Boolean(src) && failedSource === src;
    return (
        <div className="studio-contact-qr" data-configured={Boolean(src) && !failed}>
            {src && !failed ? (
                <img src={src} alt="Studio 联系二维码" width={240} height={240} onError={() => setFailedSource(src)} />
            ) : (
                <div className="studio-contact-qr-placeholder" role="status">
                    <QrCode size={44} strokeWidth={1.1} aria-hidden="true" />
                    <strong>{loading ? "正在加载联系方式" : failed ? "二维码暂时无法加载" : "二维码即将上线"}</strong>
                    <span>{loading ? "请稍候" : failed ? "请稍后刷新页面重试" : "这里将展示我们的联系二维码"}</span>
                </div>
            )}
        </div>
    );
}
