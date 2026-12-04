import { Clapperboard, Film, History, Images, Menu, MessageSquareText, PencilRuler, Plug, Sparkles } from "lucide-react";
import { Link, useLocation, useNavigate } from "react-router";
import { useTranslation } from "react-i18next";
import { BrandLogoFrame } from "@/components/brand/brand-logo";
import { Button } from "@/components/ui/button";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { WorkspaceAccountMenu } from "@/components/layout/workspace-account-menu";
import { LanguageMenu } from "@/components/layout/language-menu";
import { useAuthEntry } from "@/hooks/use-auth-entry";
import { useAppearanceStore } from "@/stores/use-appearance-store";
import { useUserStore } from "@/stores/use-user-store";
import "./studio-navigation.css";

export function StudioNavigation({ onHome, onOpenHistory, historyCount = 0, scrolled = true }: { onHome?: () => void; onOpenHistory?: () => void; historyCount?: number; scrolled?: boolean }) {
    const { t, i18n } = useTranslation();
    const { pathname } = useLocation();
    const navigate = useNavigate();
    const { openAuth } = useAuthEntry();
    const brandName = useAppearanceStore((state) => state.appearance.brandName);
    const user = useUserStore((state) => state.user);
    const shortDramaEnabled = useUserStore((state) => state.features.shortDramaEnabled);
    const links = [
        { to: "/canvas", label: t("home.nav.canvas"), icon: PencilRuler },
        ...(shortDramaEnabled
            ? [
                  { to: "/projects", label: t("nav.tools.projects"), icon: Film },
                  { to: "/shortplays", label: t("nav.tools.shortplays"), icon: Clapperboard },
              ]
            : []),
        { to: "/skills", label: t("nav.sidebar.skills"), icon: Sparkles },
        { to: "/plugins", label: t("nav.sidebar.plugins"), icon: Plug },
        { to: "/assets", label: t("nav.sidebar.assets"), icon: Images },
        { to: "/tasks", label: t("home.nav.history"), icon: History },
    ];
    const historyLabel = onOpenHistory ? `${t("home.nav.conversations")}${historyCount ? ` (${historyCount.toLocaleString(i18n.resolvedLanguage || i18n.language)})` : ""}` : null;

    return (
        <header className="studio-navigation" data-scrolled={scrolled}>
            <div className="studio-navigation-inner">
                <Link to="/" className="studio-navigation-brand" onClick={onHome}>
                    <BrandLogoFrame className="studio-navigation-logo" logoClassName="size-5 object-contain" fallback={<span className="studio-navigation-logo-glyph" aria-hidden="true" />} />
                    <span>{brandName?.trim() || "影策"}</span>
                </Link>
                <nav className="studio-navigation-links" aria-label={t("home.nav.main")}>
                    {links.map(({ to, label }) => (
                        <Link key={to} to={to} className="studio-navigation-link" aria-current={pathname === to || pathname.startsWith(to + "/") ? "page" : undefined}>
                            {label}
                        </Link>
                    ))}
                </nav>
                <div className="studio-navigation-account">
                    <LanguageMenu className="studio-navigation-language" />
                    {historyLabel ? (
                        <Button variant="ghost" size="sm" className="studio-navigation-history" onClick={onOpenHistory}>
                            {historyLabel}
                        </Button>
                    ) : null}
                    <DropdownMenu>
                        <DropdownMenuTrigger asChild>
                            <Button variant="ghost" size="icon-sm" className="studio-navigation-mobile" aria-label={t("home.nav.open")}>
                                <Menu className="size-4" />
                            </Button>
                        </DropdownMenuTrigger>
                        <DropdownMenuContent align="end" className="dark w-48 border-zinc-800 bg-zinc-950 text-zinc-200">
                            {links.map(({ to, label, icon: Icon }) => (
                                <DropdownMenuItem key={to} onSelect={() => navigate(to)} className="cursor-pointer gap-2 text-xs focus:bg-zinc-900 focus:text-white">
                                    <Icon className="size-3.5 text-zinc-400" />
                                    <span>{label}</span>
                                </DropdownMenuItem>
                            ))}
                            {historyLabel ? (
                                <>
                                    <DropdownMenuSeparator className="bg-zinc-800/80" />
                                    <DropdownMenuItem onSelect={onOpenHistory} className="cursor-pointer gap-2 text-xs focus:bg-zinc-900 focus:text-white">
                                        <MessageSquareText className="size-3.5 text-zinc-400" />
                                        <span>{historyLabel}</span>
                                    </DropdownMenuItem>
                                </>
                            ) : null}
                        </DropdownMenuContent>
                    </DropdownMenu>
                    {user ? (
                        <WorkspaceAccountMenu />
                    ) : (
                        <>
                            <Button variant="outline" size="sm" onClick={() => openAuth({ view: "login", preferDialog: true })}>
                                {t("shell.login")}
                            </Button>
                            <Button size="sm" onClick={() => openAuth({ view: "register", preferDialog: true })}>
                                {t("auth.register.submit")}
                            </Button>
                        </>
                    )}
                </div>
            </div>
        </header>
    );
}
