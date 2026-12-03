import { Clapperboard, Film, History, Images, Menu, MessageSquareText, PencilRuler, Plug, Sparkles } from "lucide-react";
import { Link, useLocation, useNavigate } from "react-router";
import { BrandLogoFrame } from "@/components/brand/brand-logo";
import { Button } from "@/components/ui/button";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { WorkspaceAccountMenu } from "@/components/layout/workspace-account-menu";
import { useAuthEntry } from "@/hooks/use-auth-entry";
import { useAppearanceStore } from "@/stores/use-appearance-store";
import { useUserStore } from "@/stores/use-user-store";
import "./studio-navigation.css";

export function StudioNavigation({ onHome, onOpenHistory, historyCount = 0 }: { onHome?: () => void; onOpenHistory?: () => void; historyCount?: number }) {
    const { pathname } = useLocation();
    const navigate = useNavigate();
    const { openAuth } = useAuthEntry();
    const brandName = useAppearanceStore((state) => state.appearance.brandName);
    const user = useUserStore((state) => state.user);
    const shortDramaEnabled = useUserStore((state) => state.features.shortDramaEnabled);
    const links = [
        { to: "/canvas", label: "自由画布", icon: PencilRuler },
        ...(shortDramaEnabled
            ? [
                  { to: "/projects", label: "短剧", icon: Film },
                  { to: "/shortplays", label: "短剧工作台", icon: Clapperboard },
              ]
            : []),
        { to: "/skills", label: "技能", icon: Sparkles },
        { to: "/plugins", label: "插件", icon: Plug },
        { to: "/assets", label: "资产", icon: Images },
        { to: "/tasks", label: "创作历史", icon: History },
    ];
    const historyLabel = onOpenHistory ? `会话历史${historyCount ? ` (${historyCount})` : ""}` : null;

    return (
        <header className="studio-navigation">
            <div className="studio-navigation-inner">
                <Link to="/" className="studio-navigation-brand" onClick={onHome}>
                    <BrandLogoFrame className="studio-navigation-logo" logoClassName="size-5 object-contain" fallback={<span className="studio-navigation-logo-glyph" aria-hidden="true" />} />
                    <span>{brandName?.trim() || "影策"}</span>
                </Link>
                <nav className="studio-navigation-links" aria-label="主导航">
                    {links.map(({ to, label }) => (
                        <Link key={to} to={to} className="studio-navigation-link" aria-current={pathname === to || pathname.startsWith(to + "/") ? "page" : undefined}>
                            {label}
                        </Link>
                    ))}
                </nav>
                <div className="studio-navigation-account">
                    {historyLabel ? (
                        <Button variant="ghost" size="sm" className="studio-navigation-history" onClick={onOpenHistory}>
                            {historyLabel}
                        </Button>
                    ) : null}
                    <DropdownMenu>
                        <DropdownMenuTrigger asChild>
                            <Button variant="ghost" size="icon-sm" className="studio-navigation-mobile" aria-label="打开主导航">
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
                                登录
                            </Button>
                            <Button size="sm" onClick={() => openAuth({ view: "register", preferDialog: true })}>
                                注册
                            </Button>
                        </>
                    )}
                </div>
            </div>
        </header>
    );
}
