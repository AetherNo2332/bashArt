import { ExternalLink } from "lucide-react";
import { Link } from "react-router";
import { useTranslation } from "react-i18next";
import { BrandLogo } from "@/components/brand/brand-logo";
import { SiteComplianceFooter } from "@/components/layout/site-compliance-footer";
import { useAppearanceStore } from "@/stores/use-appearance-store";
import { useUserStore } from "@/stores/use-user-store";

export function HomeFooter() {
    const { t } = useTranslation();
    const brandName = useAppearanceStore((state) => state.appearance.brandName);
    const features = useUserStore((state) => state.features);
    const groups = [
        {
            title: t("home.footer.products"),
            links: [
                { to: "/", label: t("home.footer.home") },
                { to: "/canvas", label: t("home.nav.canvas") },
                ...(features.shortDramaEnabled ? [{ to: "/projects", label: t("nav.tools.projects") }] : []),
                ...(features.shortplayEnabled ? [{ to: "/shortplays", label: t("nav.tools.shortplays") }] : []),
            ],
        },
        {
            title: t("home.footer.creation"),
            links: [
                { to: "/skills", label: t("nav.sidebar.skills") },
                ...(features.pluginCenterEnabled ? [{ to: "/plugins", label: t("nav.sidebar.plugins") }] : []),
                { to: "/assets", label: t("nav.sidebar.assets") },
                ...(features.taskCenterEnabled ? [{ to: "/tasks", label: t("home.nav.history") }] : []),
            ],
        },
    ];

    return (
        <footer className="v0-home-footer mx-auto mt-12 w-full max-w-[1264px] shrink-0 px-6 pb-8 pt-12 sm:mt-20 sm:pt-16" aria-label={t("home.footer.label")}>
            <div className="grid grid-cols-2 gap-x-8 gap-y-10 pb-12 sm:grid-cols-[2fr_1fr_1fr_1fr] sm:pb-16">
                <Link to="/" aria-label={brandName} className="col-span-2 inline-flex w-fit items-start text-zinc-100 sm:col-span-1">
                    <BrandLogo className="h-9 w-auto max-w-36 object-contain" fallback={<span className="v0-home-footer-logo" aria-hidden="true" />} />
                </Link>
                {groups.map((group) => (
                    <nav key={group.title} aria-label={t("home.footer.group", { title: group.title })}>
                        <h2 className="mb-5 text-sm font-medium text-zinc-100">{group.title}</h2>
                        <ul className="flex list-none flex-col gap-4 p-0 text-sm text-zinc-500">
                            {group.links.map(({ to, label }) => (
                                <li key={to}>
                                    <Link to={to} className="transition-colors hover:text-zinc-100">
                                        {label}
                                    </Link>
                                </li>
                            ))}
                        </ul>
                    </nav>
                ))}
                <nav aria-label={t("home.footer.group", { title: t("home.footer.resources") })}>
                    <h2 className="mb-5 text-sm font-medium text-zinc-100">{t("home.footer.resources")}</h2>
                    <ul className="flex list-none flex-col gap-4 p-0 text-sm text-zinc-500">
                        <li>
                            <a href="/docs" className="transition-colors hover:text-zinc-100">
                                {t("shell.documentation")}
                            </a>
                        </li>
                        <li>
                            <a href="https://github.com/ddcat-ai/open-ai-canvas" target="_blank" rel="noopener noreferrer" className="inline-flex items-center gap-1.5 transition-colors hover:text-zinc-100">
                                GitHub
                                <ExternalLink aria-hidden="true" className="size-3" />
                            </a>
                        </li>
                    </ul>
                </nav>
            </div>
            <SiteComplianceFooter variant="home" className="v0-home-compliance" />
        </footer>
    );
}
