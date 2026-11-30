import { useEffect, useState } from "react";

import { BrandLogoFrame } from "@/components/brand/brand-logo";
import studioMark from "@/assets/studio-agent/studio-mark.png";
import { translate } from "@/i18n";
import { cn } from "@/lib/utils";

type FullScreenLoaderProps = {
    label?: string;
    detail?: string;
    className?: string;
};

export function FullScreenLoader({ label = translate("account.ui.loader.label"), detail = translate("account.ui.loader.detail"), className }: FullScreenLoaderProps) {
    return (
        <div data-full-screen-loader role="status" aria-live="polite" aria-busy="true" aria-label={`${label}，${detail}`} className={cn("full-screen-loader", className)}>
            <div className="full-screen-loader-panel">
                <div className="full-screen-loader-scene" aria-hidden="true">
                    <span className="full-screen-loader-viewfinder">
                        <i />
                        <i />
                        <i />
                        <i />
                    </span>
                    <span className="full-screen-loader-mark">
                        <img src={studioMark} className="full-screen-loader-mark-image" alt="" width={104} height={104} draggable={false} fetchPriority="high" />
                    </span>
                </div>
                <span className="full-screen-loader-wordmark" aria-hidden="true">
                    Studio
                </span>
                <p className="full-screen-loader-copy">
                    <strong>{label}</strong>
                    <span>{detail}</span>
                </p>
                <LoadingRule />
            </div>
        </div>
    );
}

export function WorkspaceRouteLoader({ label = translate("account.ui.loader.route") }: { label?: string }) {
    const [visible, setVisible] = useState(false);

    useEffect(() => {
        const timer = window.setTimeout(() => setVisible(true), 140);
        return () => window.clearTimeout(timer);
    }, []);

    return (
        <section data-workspace-route-loader className={cn("workspace-route-loader", visible && "is-visible")} role="status" aria-live="polite" aria-label={label}>
            <div className="workspace-route-loader-content">
                <span className="workspace-route-loader-mark">
                    <BrandLogoFrame className="workspace-route-loader-logo" logoClassName="size-4" alt="" fallback={<span className="full-screen-loader-mark-fallback" />} />
                </span>
                <span className="workspace-route-loader-label">{label}</span>
            </div>
            <LoadingRule />
        </section>
    );
}

function LoadingRule() {
    return (
        <span className="loading-rule" aria-hidden="true">
            <i />
        </span>
    );
}
