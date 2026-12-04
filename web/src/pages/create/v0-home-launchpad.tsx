import { App } from "antd";
import { motion, useReducedMotion } from "motion/react";
import { ArrowUp, ChevronDown, ChevronRight, Clapperboard, FileText, Film, Heart, Image as ImageIcon, LayoutGrid, LoaderCircle, MessageSquareText, Orbit, Paperclip, RefreshCw, Sparkles, X } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";

import { VoiceRecordingButton } from "@/components/conversation/voice-recording-button";
import { ModelPicker } from "@/components/model-picker";
import { StudioNavigation } from "@/components/layout/studio-navigation";
import { Button } from "@/components/ui/button";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { PromptInput, PromptInputAction, PromptInputActions, PromptInputTextarea } from "@/components/ui/prompt-input";
import { TextureButton } from "@/components/ui/texture-button";
import { TextureCard } from "@/components/ui/texture-card";
import { TooltipProvider } from "@/components/ui/tooltip";
import { catalogIdOf, curatedInspirations, inspirationSourceOf, type CreationInspiration } from "@/lib/inspirations/catalog";
import { orderInspirationsForToday, localDayKey } from "@/lib/inspirations/daily-order";
import { fillablePrompt, isCustomInspiration, resolveInspirations } from "@/lib/inspirations/resolve";
import type { ModelRequirements } from "@/lib/model-selection";
import { cn } from "@/lib/utils";
import { InspirationCover, InspirationDetailModal } from "@/pages/inspirations/inspiration-detail-modal";
import { InspirationEditorModal } from "@/pages/inspirations/inspiration-editor-modal";
import { loadInspirationCatalog, type InspirationCatalog } from "@/services/inspiration-catalog";
import type { AiConfig } from "@/stores/use-config-store";
import { useInspirationStore } from "@/stores/use-inspiration-store";
import { useUserStore } from "@/stores/use-user-store";
import { CreationAgentEntry } from "./creation-agent-entry";
import { HomeFooter } from "./home-footer";
import { HomeGreeting } from "./home-greeting";
import { InspirationAuthorAvatar } from "./inspiration-author-avatar";
import type { CreationAttachment, CreationMode } from "./creation-assets";
import "./v0-home-launchpad.css";

const HERO_SUGGESTIONS: Array<{ id: string; mode: CreationMode; icon: typeof Clapperboard; key: string }> = [
    {
        id: "neon-rooftop",
        mode: "video",
        icon: Clapperboard,
        key: "neonRooftop",
    },
    {
        id: "noir-portrait",
        mode: "image",
        icon: ImageIcon,
        key: "noirPortrait",
    },
    {
        id: "cyber-chase",
        mode: "video",
        icon: Sparkles,
        key: "cyberChase",
    },
    {
        id: "drama-script",
        mode: "text",
        icon: FileText,
        key: "dramaScript",
    },
    {
        id: "ink-mountain",
        mode: "image",
        icon: ImageIcon,
        key: "inkMountain",
    },
    {
        id: "hk-overpass",
        mode: "video",
        icon: Film,
        key: "hkOverpass",
    },
    {
        id: "wuxia-bamboo",
        mode: "video",
        icon: Clapperboard,
        key: "wuxiaBamboo",
    },
    {
        id: "sci-fi-bridge",
        mode: "image",
        icon: LayoutGrid,
        key: "sciFiBridge",
    },
];

type TemplateFilterId = "all" | "video" | "image" | "text" | "cinematic";

const TEMPLATE_FILTERS: Array<{ id: TemplateFilterId; label: string; icon: typeof Clapperboard }> = [
    { id: "video", label: "home.landing.filterVideo", icon: Clapperboard },
    { id: "image", label: "home.landing.filterImage", icon: ImageIcon },
    { id: "cinematic", label: "home.landing.filterCinematic", icon: Sparkles },
    { id: "text", label: "home.landing.filterText", icon: FileText },
];

export interface V0HomeLaunchpadProps {
    mode: CreationMode;
    agentMode: boolean;
    onSelectMode: (mode: CreationMode) => void;
    onToggleAgentMode: (active: boolean) => void;
    prompt: string;
    onPromptChange: (value: string) => void;
    busy: boolean;
    attachments: CreationAttachment[];
    onRemoveAttachment: (id: string) => void;
    onOpenLibrary: () => void;
    config: AiConfig;
    model: string;
    modelRequirements: ModelRequirements;
    onModelChange: (value: string) => void;
    historyCount: number;
    onOpenHistory: () => void;
    onStartPrompt: (mode: CreationMode, prompt: string) => void;
    onSubmit: () => void;
}

export function V0HomeLaunchpad({
    mode,
    agentMode,
    onSelectMode,
    onToggleAgentMode,
    prompt,
    onPromptChange,
    busy,
    attachments,
    onRemoveAttachment,
    onOpenLibrary,
    config,
    model,
    modelRequirements,
    onModelChange,
    historyCount,
    onOpenHistory,
    onStartPrompt,
    onSubmit,
}: V0HomeLaunchpadProps) {
    const { t } = useTranslation();
    const reducedMotion = useReducedMotion();
    const { message, modal } = App.useApp();
    const showSources = useUserStore((state) => state.features.inspirationSourcesVisible);

    const custom = useInspirationStore((state) => state.custom);
    const overrides = useInspirationStore((state) => state.overrides);
    const hidden = useInspirationStore((state) => state.hidden);
    const favorites = useInspirationStore((state) => state.favorites);
    const toggleFavorite = useInspirationStore((state) => state.toggleFavorite);
    const updateEntry = useInspirationStore((state) => state.updateEntry);
    const removeEntry = useInspirationStore((state) => state.removeEntry);

    const [suggestionOffset, setSuggestionOffset] = useState(0);
    const [templateFilter, setTemplateFilter] = useState<TemplateFilterId>("all");
    const [showAllTemplates, setShowAllTemplates] = useState(false);
    const [catalog, setCatalog] = useState<InspirationCatalog | null>(null);
    const [detailItem, setDetailItem] = useState<CreationInspiration | null>(null);
    const [editingItem, setEditingItem] = useState<CreationInspiration | null>(null);
    const [scrolled, setScrolled] = useState(false);
    const launchpadRef = useRef<HTMLDivElement>(null);

    useEffect(() => {
        let cancelled = false;
        loadInspirationCatalog()
            .then((loaded) => {
                if (!cancelled) setCatalog(loaded);
            })
            .catch((error) => {
                console.warn("首页模板目录加载失败，展示内置精选模板", error);
            });
        return () => {
            cancelled = true;
        };
    }, []);

    const allTemplates = useMemo(() => {
        const baseEntries = catalog?.entries?.length ? catalog.entries : curatedInspirations;
        const resolved = resolveInspirations(baseEntries, { custom, overrides, hidden });
        return orderInspirationsForToday(resolved, localDayKey(), Date.now());
    }, [catalog, custom, hidden, overrides]);

    const filteredTemplates = useMemo(() => {
        if (templateFilter === "all") return allTemplates;
        if (templateFilter === "cinematic") {
            return allTemplates.filter((item) => Boolean(item.ratio && item.ratio !== "1:1"));
        }
        return allTemplates.filter((item) => item.mode === templateFilter);
    }, [allTemplates, templateFilter]);

    const visibleTemplates = useMemo(() => (showAllTemplates ? filteredTemplates.slice(0, 24) : filteredTemplates.slice(0, 6)), [filteredTemplates, showAllTemplates]);

    const visibleSuggestions = useMemo(() => Array.from({ length: 4 }, (_, index) => HERO_SUGGESTIONS[(index + suggestionOffset) % HERO_SUGGESTIONS.length]), [suggestionOffset]);

    const canSubmit = Boolean(prompt.trim()) && !busy;

    const copyPrompt = async (text: string, label: string) => {
        try {
            await navigator.clipboard.writeText(text);
            message.success(t("home.feedback.copied", { label }));
        } catch {
            message.error(t("home.feedback.copyFailed"));
        }
    };

    const startPrompt = (nextMode: CreationMode, nextPrompt: string) => {
        onStartPrompt(nextMode, nextPrompt);
        launchpadRef.current?.scrollTo({ top: 0, behavior: "instant" });
        window.requestAnimationFrame(() => launchpadRef.current?.querySelector("textarea")?.focus({ preventScroll: true }));
    };

    const categoryLabel = (item: CreationInspiration) => {
        if (item.category && catalog) {
            const sourceId = item.sourceId ?? "original";
            const matched = catalog.categoriesBySource[sourceId]?.find((opt) => opt.id === item.category);
            if (matched) return matched.label;
            return item.category;
        }
        return t(`create.mode.${item.mode}`);
    };

    const ModeIcon = mode === "video" ? Film : mode === "image" ? ImageIcon : MessageSquareText;

    return (
        <TooltipProvider delayDuration={150}>
            <div
                ref={launchpadRef}
                data-home-launchpad
                onScroll={(event) => setScrolled(event.currentTarget.scrollTop > 0)}
                className="dark flex min-h-0 w-full flex-1 flex-col overflow-y-auto bg-black text-zinc-50 antialiased selection:bg-zinc-800 selection:text-white"
            >
                <StudioNavigation
                    scrolled={scrolled}
                    onHome={() => {
                        onToggleAgentMode(false);
                        setTemplateFilter("all");
                    }}
                    onOpenHistory={onOpenHistory}
                    historyCount={historyCount}
                />

                {/* Center Hero Launchpad */}
                <section aria-label={t("create.page.launchpadLabel")} className="mx-auto mt-16 flex w-full max-w-[720px] shrink-0 flex-col items-center px-4 sm:mt-24">
                    <HomeGreeting />

                    {agentMode ? (
                        <div className="w-full overflow-hidden rounded-2xl border border-zinc-800 bg-zinc-950">
                            <div className="flex items-center justify-between border-b border-zinc-800/80 px-4 py-2">
                                <span className="font-mono text-xs text-zinc-400">{t("home.landing.agent")}</span>
                                <Button type="button" variant="ghost" size="xs" onClick={() => onToggleAgentMode(false)} className="text-xs text-zinc-400 hover:bg-zinc-900 hover:text-white">
                                    {t("home.landing.returnToPrompt")}
                                </Button>
                            </div>
                            <CreationAgentEntry />
                        </div>
                    ) : (
                        <TextureCard className="v0-home-prompt w-full transition-shadow focus-within:ring-1 focus-within:ring-zinc-500/50 motion-reduce:transition-none">
                            <PromptInput
                                value={prompt}
                                onValueChange={onPromptChange}
                                onSubmit={() => {
                                    if (canSubmit) onSubmit();
                                }}
                                isLoading={busy}
                                disabled={busy}
                                className="w-full rounded-xl border-0 bg-transparent p-3 shadow-none"
                            >
                                {attachments.length > 0 ? (
                                    <div className="mb-2 flex flex-wrap items-center gap-2 px-1">
                                        {attachments.map((item) => (
                                            <span key={item.id} className="inline-flex items-center gap-1.5 rounded-lg border border-zinc-800 bg-zinc-900 px-2 py-1 text-xs text-zinc-300">
                                                <span className="max-w-32 truncate">{item.name}</span>
                                                <button
                                                    type="button"
                                                    aria-label={t("home.landing.removeAttachment", { name: item.name })}
                                                    onClick={(e) => {
                                                        e.stopPropagation();
                                                        onRemoveAttachment(item.id);
                                                    }}
                                                    className="text-zinc-500 hover:text-zinc-200"
                                                >
                                                    <X className="size-3" />
                                                </button>
                                            </span>
                                        ))}
                                    </div>
                                ) : null}

                                <PromptInputTextarea
                                    aria-label={t("home.landing.promptLabel")}
                                    placeholder={t("home.landing.placeholder")}
                                    className="min-h-14 px-1.5 py-1 text-base leading-relaxed text-zinc-100 placeholder:text-zinc-500 dark:bg-transparent"
                                />

                                <PromptInputActions className="mt-2 flex items-center justify-between pt-1">
                                    <div className="flex flex-wrap items-center gap-1">
                                        <DropdownMenu>
                                            <DropdownMenuTrigger asChild>
                                                <Button type="button" variant="ghost" size="sm" onClick={(e) => e.stopPropagation()} className="h-7 gap-1.5 rounded-lg px-2 text-xs font-medium text-zinc-300 hover:bg-zinc-900 hover:text-white">
                                                    <ModeIcon className="size-3.5 text-zinc-400" />
                                                    <span>{t(`create.mode.${mode}`)}</span>
                                                    <ChevronDown className="size-3 text-zinc-500" />
                                                </Button>
                                            </DropdownMenuTrigger>
                                            <DropdownMenuContent align="start" className="dark w-40 border-zinc-800 bg-zinc-950 text-zinc-200">
                                                <DropdownMenuItem onClick={() => onSelectMode("image")} className="cursor-pointer gap-2 text-xs focus:bg-zinc-900 focus:text-white">
                                                    <ImageIcon className="size-3.5 text-zinc-400" />
                                                    <span>{t("home.landing.image")}</span>
                                                </DropdownMenuItem>
                                                <DropdownMenuItem onClick={() => onSelectMode("video")} className="cursor-pointer gap-2 text-xs focus:bg-zinc-900 focus:text-white">
                                                    <Film className="size-3.5 text-zinc-400" />
                                                    <span>{t("home.landing.video")}</span>
                                                </DropdownMenuItem>
                                                <DropdownMenuItem onClick={() => onSelectMode("text")} className="cursor-pointer gap-2 text-xs focus:bg-zinc-900 focus:text-white">
                                                    <MessageSquareText className="size-3.5 text-zinc-400" />
                                                    <span>{t("home.landing.text")}</span>
                                                </DropdownMenuItem>
                                                <DropdownMenuSeparator className="bg-zinc-800/80" />
                                                <DropdownMenuItem onClick={() => onToggleAgentMode(true)} className="cursor-pointer gap-2 text-xs focus:bg-zinc-900 focus:text-white">
                                                    <Orbit className="size-3.5 text-zinc-400" />
                                                    <span>{t("home.landing.agent")}</span>
                                                </DropdownMenuItem>
                                            </DropdownMenuContent>
                                        </DropdownMenu>

                                        <div onClick={(e) => e.stopPropagation()}>
                                            <ModelPicker
                                                config={config}
                                                value={model}
                                                onChange={onModelChange}
                                                capability={mode}
                                                requirements={modelRequirements}
                                                className="v0-home-model-picker"
                                                placeholder={t("home.landing.model", { mode: t(`create.mode.${mode}`) })}
                                                showSelectedPrice={false}
                                                showOptionPrices
                                                variant="creation"
                                            />
                                        </div>

                                        <PromptInputAction tooltip={t("home.landing.library")}>
                                            <Button type="button" variant="ghost" size="icon-sm" onClick={onOpenLibrary} aria-label={t("home.landing.library")} className="size-7 rounded-lg text-zinc-400 hover:bg-zinc-900 hover:text-zinc-200">
                                                <Paperclip className="size-3.5" />
                                            </Button>
                                        </PromptInputAction>
                                    </div>

                                    <div className="flex items-center gap-1.5" onClick={(e) => e.stopPropagation()}>
                                        <VoiceRecordingButton className="v0-home-voice-btn" disabled={busy} onTranscribed={(text) => onPromptChange(prompt.trim() ? `${prompt} ${text}` : text)} />
                                        <PromptInputAction tooltip={canSubmit ? t("create.page.launchpadLabel") : t("home.landing.sendHint")}>
                                            <Button
                                                type="button"
                                                size="icon-sm"
                                                disabled={busy || !canSubmit}
                                                aria-label={t("home.landing.send")}
                                                onClick={() => {
                                                    if (canSubmit) onSubmit();
                                                }}
                                                className={cn("size-7 rounded-lg transition-colors disabled:opacity-100", canSubmit ? "bg-white text-zinc-950 hover:bg-zinc-200" : "border border-zinc-800 bg-zinc-900 text-zinc-500")}
                                            >
                                                {busy ? <LoaderCircle className="size-3.5 animate-spin" /> : <ArrowUp className="size-3.5" />}
                                            </Button>
                                        </PromptInputAction>
                                    </div>
                                </PromptInputActions>
                            </PromptInput>
                        </TextureCard>
                    )}

                    {/* Quick Suggestion Pills + Refresh */}
                    <div className="v0-home-suggestions mt-5 flex flex-wrap items-center justify-center gap-2.5">
                        {visibleSuggestions.map((item, index) => {
                            const Icon = item.icon;
                            return (
                                <motion.span
                                    key={item.id}
                                    className="inline-flex"
                                    initial={reducedMotion || suggestionOffset === 0 ? false : { opacity: 0, y: 4 }}
                                    animate={{ opacity: 1, y: 0 }}
                                    transition={{ duration: reducedMotion ? 0 : 0.2, delay: reducedMotion ? 0 : index * 0.035, ease: "easeOut" }}
                                >
                                    <TextureButton
                                        variant="secondary"
                                        onClick={() => startPrompt(item.mode, t(`home.suggestions.${item.key}.prompt`))}
                                        className="v0-home-texture v0-home-suggestion h-10 w-auto text-zinc-300 hover:text-white"
                                        innerClassName="gap-2 px-3.5 text-sm font-medium"
                                    >
                                        <Icon className="size-4 text-zinc-400" />
                                        <span>{t(`home.suggestions.${item.key}.label`)}</span>
                                    </TextureButton>
                                </motion.span>
                            );
                        })}
                        <TextureButton
                            variant="secondary"
                            aria-label={t("home.landing.refresh")}
                            onClick={() => setSuggestionOffset((prev) => prev + 4)}
                            className="v0-home-texture v0-home-suggestion-refresh size-10 text-zinc-400 hover:text-white"
                            innerClassName="p-0"
                        >
                            <motion.span className="inline-flex" initial={false} animate={{ rotate: reducedMotion ? 0 : suggestionOffset * 90 }} transition={{ duration: reducedMotion ? 0 : 0.45, ease: "easeInOut" }}>
                                <RefreshCw className="size-[18px]" />
                            </motion.span>
                        </TextureButton>
                    </div>
                </section>

                {/* Start with a template Section */}
                <section aria-labelledby="v0-templates-heading" className="mx-auto mt-24 w-full max-w-[1264px] shrink-0 scroll-mt-20 px-6 pb-20 sm:mt-32">
                    <div className="mb-5 flex flex-wrap items-center justify-between gap-4">
                        <h2 id="v0-templates-heading" className="text-lg font-semibold tracking-tight text-white sm:text-xl">
                            {t("home.landing.templates")}
                        </h2>

                        <div className="flex flex-wrap items-center gap-2">
                            {TEMPLATE_FILTERS.map((filter) => {
                                const Icon = filter.icon;
                                const active = templateFilter === filter.id;
                                return (
                                    <TextureButton
                                        key={filter.id}
                                        variant="secondary"
                                        aria-pressed={active}
                                        onClick={() => setTemplateFilter((current) => (current === filter.id ? "all" : filter.id))}
                                        className={cn("v0-home-texture h-8 w-auto", active ? "text-white" : "text-zinc-300 hover:text-white")}
                                        innerClassName="gap-1.5 px-3 text-xs font-normal"
                                    >
                                        <Icon className="size-3.5 text-zinc-400" />
                                        <span>{t(filter.label)}</span>
                                    </TextureButton>
                                );
                            })}
                            <button
                                type="button"
                                aria-expanded={showAllTemplates}
                                onClick={() => {
                                    if (templateFilter !== "all") setTemplateFilter("all");
                                    setShowAllTemplates((prev) => !prev);
                                }}
                                className="ml-1 inline-flex items-center gap-1 text-xs font-medium text-zinc-300 transition-colors hover:text-white"
                            >
                                <span>{t(showAllTemplates ? "home.landing.collapse" : "home.landing.browse")}</span>
                                <ChevronRight className="size-3.5" />
                            </button>
                        </div>
                    </div>

                    <div className="grid grid-cols-1 gap-x-6 gap-y-8 sm:grid-cols-2 lg:grid-cols-3">
                        {visibleTemplates.map((item) => {
                            const id = catalogIdOf(item);
                            const isFav = favorites.includes(id);
                            return (
                                <article key={id} className="group flex flex-col">
                                    <button
                                        type="button"
                                        aria-label={t("home.landing.viewTemplate", { title: item.title })}
                                        onClick={() => setDetailItem(item)}
                                        className="w-full text-left outline-none focus-visible:ring-2 focus-visible:ring-zinc-600 rounded-xl"
                                    >
                                        <div className="aspect-video w-full overflow-hidden rounded-xl border border-zinc-800/90 bg-zinc-950 transition-colors duration-200 group-hover:border-zinc-700 [&_img]:h-full [&_img]:w-full [&_img]:object-cover">
                                            <InspirationCover key={item.image} image={item.image} />
                                        </div>
                                    </button>

                                    <div className="mt-3 flex items-center gap-3 px-0.5">
                                        <InspirationAuthorAvatar author={showSources ? item.credit || item.sourceId || "original" : item.mode} />
                                        <div className="min-w-0 flex-1">
                                            <button type="button" onClick={() => setDetailItem(item)} className="v0-home-template-title block max-w-full truncate text-left text-sm font-medium text-zinc-100 transition-colors hover:text-white">
                                                {item.title}
                                            </button>
                                            <div className="mt-0.5 flex items-center gap-2.5 text-xs text-zinc-500">
                                                <span className="truncate">{showSources ? item.credit || inspirationSourceOf(item).label : t(`create.mode.${item.mode}`)}</span>
                                                <button
                                                    type="button"
                                                    aria-pressed={isFav}
                                                    aria-label={`${t(isFav ? "home.landing.unfavorite" : "home.landing.favorite")}: ${item.title}`}
                                                    onClick={() => toggleFavorite(id)}
                                                    className="inline-flex shrink-0 items-center gap-1 transition-colors hover:text-zinc-300"
                                                >
                                                    <Heart className={cn("size-3", isFav && "fill-current text-zinc-200")} />
                                                    <span>{t(isFav ? "home.landing.favorited" : "home.landing.favorite")}</span>
                                                </button>
                                            </div>
                                        </div>
                                    </div>
                                </article>
                            );
                        })}
                    </div>
                    {visibleTemplates.length === 0 ? (
                        <p role="status" className="py-12 text-center text-sm text-zinc-500">
                            {t("home.landing.empty")}
                        </p>
                    ) : null}
                </section>

                <HomeFooter />

                <InspirationDetailModal
                    item={detailItem}
                    favorite={detailItem ? favorites.includes(catalogIdOf(detailItem)) : false}
                    categoryLabel={categoryLabel}
                    onClose={() => setDetailItem(null)}
                    onUse={(selected) => {
                        setDetailItem(null);
                        startPrompt(selected.mode, fillablePrompt(selected));
                    }}
                    onCopy={(text, label) => void copyPrompt(text, label)}
                    onToggleFavorite={(selected) => toggleFavorite(catalogIdOf(selected))}
                    onEdit={(item) => {
                        setDetailItem(null);
                        setEditingItem(item);
                    }}
                    onDelete={(item) => {
                        const id = catalogIdOf(item);
                        const custom = isCustomInspiration(id);
                        modal.confirm({
                            title: t(custom ? "home.feedback.deleteTitle" : "home.feedback.hideTitle"),
                            content: t(custom ? "home.feedback.deleteContent" : "home.feedback.hideContent", { title: item.title }),
                            okText: t(custom ? "common.delete" : "home.feedback.hide"),
                            okButtonProps: { danger: true },
                            cancelText: t("home.feedback.keep"),
                            onOk: () => {
                                removeEntry(id);
                                setDetailItem(null);
                            },
                        });
                    }}
                />
                <InspirationEditorModal
                    open={Boolean(editingItem)}
                    item={editingItem}
                    categoryOptions={editingItem && catalog ? (catalog.categoriesBySource[editingItem.sourceId ?? "original"] ?? []).map((category) => ({ label: category.label, value: category.id })) : []}
                    onClose={() => setEditingItem(null)}
                    onSubmit={(draft) => {
                        if (!editingItem) return;
                        updateEntry(catalogIdOf(editingItem), draft);
                        message.success(t("home.feedback.saved"));
                    }}
                />
            </div>
        </TooltipProvider>
    );
}
