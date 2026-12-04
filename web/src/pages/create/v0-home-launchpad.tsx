import { App } from "antd";
import { motion, useReducedMotion } from "motion/react";
import { ArrowUp, ChevronDown, ChevronRight, Clapperboard, FileText, Film, Heart, Image as ImageIcon, LayoutGrid, LoaderCircle, MessageSquareText, Orbit, Paperclip, RefreshCw, Sparkles, X } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";

import { VoiceRecordingButton } from "@/components/conversation/voice-recording-button";
import { ModelPicker } from "@/components/model-picker";
import { Avatar, AvatarFallback } from "@/components/ui/avatar";
import { StudioNavigation } from "@/components/layout/studio-navigation";
import { Button } from "@/components/ui/button";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { PromptInput, PromptInputAction, PromptInputActions, PromptInputTextarea } from "@/components/ui/prompt-input";
import { PromptSuggestion } from "@/components/ui/prompt-suggestion";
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
import type { CreationAttachment, CreationMode } from "./creation-assets";
import { modeLabels } from "./creation-types";
import "./v0-home-launchpad.css";

const HERO_SUGGESTIONS: Array<{ id: string; mode: CreationMode; icon: typeof Clapperboard; label: string; prompt: string }> = [
    {
        id: "neon-rooftop",
        mode: "video",
        icon: Clapperboard,
        label: "雨夜霓虹首镜",
        prompt: "雨夜天台，镜头缓缓推近霓虹灯牌下的主角，她回眸看向镜头，强对比电影感布光",
    },
    {
        id: "noir-portrait",
        mode: "image",
        icon: ImageIcon,
        label: "黑色电影定妆",
        prompt: "昏暗侦探办公室，百叶窗斜射进来的硬光切割人物半张脸，桌上散落旧照片，35mm 胶片质感",
    },
    {
        id: "cyber-chase",
        mode: "video",
        icon: Sparkles,
        label: "赛博街头跟拍",
        prompt: "低机位跟拍雨夜街头奔跑的身影，霓虹灯牌在积水路面折射出青紫色光斑，电影级动态模糊",
    },
    {
        id: "drama-script",
        mode: "text",
        icon: FileText,
        label: "短剧反转对白",
        prompt: "续写第三集天台摊牌戏：男主发现录音笔早已掉包，用克制但带压迫感的短句对白推进",
    },
    {
        id: "ink-mountain",
        mode: "image",
        icon: ImageIcon,
        label: "水墨群山意境",
        prompt: "水墨写意群山云海，一叶孤舟穿过薄雾，大面积宣纸留白与极克制的朱红印章点缀",
    },
    {
        id: "hk-overpass",
        mode: "video",
        icon: Film,
        label: "复古港风天桥",
        prompt: "香港九十年代天桥夜景，暖黄钠灯下女主披风衣回眸，微微摇晃的手持胶片摄影",
    },
    {
        id: "wuxia-bamboo",
        mode: "video",
        icon: Clapperboard,
        label: "雨竹拔剑升格",
        prompt: "竹林细雨中剑客拔剑出鞘，刀锋震落悬停雨珠，120fps 升格慢动作特写",
    },
    {
        id: "sci-fi-bridge",
        mode: "image",
        icon: LayoutGrid,
        label: "深空星舰概念图",
        prompt: "宏大的深空星舰指挥舰桥全景，全息星图投射在舰长脸上，冷暖双色电影级体积光",
    },
];

type TemplateFilterId = "all" | "video" | "image" | "text" | "cinematic";

const TEMPLATE_FILTERS: Array<{ id: TemplateFilterId; label: string; icon: typeof Clapperboard }> = [
    { id: "video", label: "影视镜头", icon: Clapperboard },
    { id: "image", label: "分镜画面", icon: ImageIcon },
    { id: "cinematic", label: "风格样片", icon: Sparkles },
    { id: "text", label: "剧本故事", icon: FileText },
];

function avatarMonogram(item: CreationInspiration): string {
    const raw = (item.credit || item.category || modeLabels[item.mode] || "YC").replace(/^@/, "").trim();
    return raw.slice(0, 2).toUpperCase();
}

export interface V0HomeLaunchpadProps {
    brandName: string;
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
    brandName,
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
    const displayBrand = brandName?.trim() || "影策";

    const copyPrompt = async (text: string, label: string) => {
        try {
            await navigator.clipboard.writeText(text);
            message.success(`${label}已复制`);
        } catch {
            message.error("复制失败，请允许浏览器访问剪贴板后重试");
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
        return modeLabels[item.mode];
    };

    const ModeIcon = mode === "video" ? Film : mode === "image" ? ImageIcon : MessageSquareText;

    return (
        <TooltipProvider delayDuration={150}>
            <div ref={launchpadRef} data-home-launchpad className="dark flex min-h-0 w-full flex-1 flex-col overflow-y-auto bg-black font-sans text-zinc-50 antialiased selection:bg-zinc-800 selection:text-white">
                <StudioNavigation
                    onHome={() => {
                        onToggleAgentMode(false);
                        setTemplateFilter("all");
                    }}
                    onOpenHistory={onOpenHistory}
                    historyCount={historyCount}
                />

                {/* Center Hero Launchpad */}
                <section aria-label="开始创作" className="mx-auto mt-16 flex w-full max-w-[720px] shrink-0 flex-col items-center px-4 sm:mt-24">
                    <button
                        type="button"
                        aria-pressed={agentMode}
                        onClick={() => onToggleAgentMode(!agentMode)}
                        className="mb-5 inline-flex h-8 items-center gap-2 rounded-full border border-zinc-800/90 bg-zinc-950 px-3.5 text-xs text-zinc-300 transition-colors hover:border-zinc-700 hover:bg-zinc-900"
                    >
                        <Orbit className="size-3.5 text-zinc-400" />
                        <span>
                            在 {displayBrand} 中启用 <strong className="font-semibold text-white">导演 Agent</strong> 协同拆镜
                        </span>
                        <ChevronRight className="size-3.5 text-zinc-500" />
                    </button>

                    <h1 className="mb-6 text-center text-3xl font-bold tracking-tight text-white sm:text-[32px]">您想创建什么？</h1>

                    {agentMode ? (
                        <div className="w-full overflow-hidden rounded-2xl border border-zinc-800 bg-zinc-950">
                            <div className="flex items-center justify-between border-b border-zinc-800/80 px-4 py-2">
                                <span className="font-mono text-xs text-zinc-400">DIRECTOR AGENT</span>
                                <Button type="button" variant="ghost" size="xs" onClick={() => onToggleAgentMode(false)} className="text-xs text-zinc-400 hover:bg-zinc-900 hover:text-white">
                                    返回提示词输入
                                </Button>
                            </div>
                            <CreationAgentEntry />
                        </div>
                    ) : (
                        <PromptInput
                            value={prompt}
                            onValueChange={onPromptChange}
                            onSubmit={() => {
                                if (canSubmit) onSubmit();
                            }}
                            isLoading={busy}
                            disabled={busy}
                            className="w-full rounded-xl border border-zinc-800/90 bg-[#111111] p-3 shadow-none transition-colors focus-within:border-zinc-700"
                        >
                            {attachments.length > 0 ? (
                                <div className="mb-2 flex flex-wrap items-center gap-2 px-1">
                                    {attachments.map((item) => (
                                        <span key={item.id} className="inline-flex items-center gap-1.5 rounded-lg border border-zinc-800 bg-zinc-900 px-2 py-1 text-xs text-zinc-300">
                                            <span className="max-w-32 truncate">{item.name}</span>
                                            <button
                                                type="button"
                                                aria-label={`移除 ${item.name}`}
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

                            <PromptInputTextarea aria-label="创作提示词" placeholder="描述您想创作的画面、镜头或故事..." className="min-h-14 px-1.5 py-1 text-sm leading-relaxed text-zinc-100 placeholder:text-zinc-500 dark:bg-transparent" />

                            <PromptInputActions className="mt-2 flex items-center justify-between pt-1">
                                <div className="flex flex-wrap items-center gap-1">
                                    <DropdownMenu>
                                        <DropdownMenuTrigger asChild>
                                            <Button type="button" variant="ghost" size="sm" onClick={(e) => e.stopPropagation()} className="h-7 gap-1.5 rounded-lg px-2 text-xs font-medium text-zinc-300 hover:bg-zinc-900 hover:text-white">
                                                <ModeIcon className="size-3.5 text-zinc-400" />
                                                <span>{modeLabels[mode]}</span>
                                                <ChevronDown className="size-3 text-zinc-500" />
                                            </Button>
                                        </DropdownMenuTrigger>
                                        <DropdownMenuContent align="start" className="dark w-40 border-zinc-800 bg-zinc-950 text-zinc-200">
                                            <DropdownMenuItem onClick={() => onSelectMode("image")} className="cursor-pointer gap-2 text-xs focus:bg-zinc-900 focus:text-white">
                                                <ImageIcon className="size-3.5 text-zinc-400" />
                                                <span>图片生成</span>
                                            </DropdownMenuItem>
                                            <DropdownMenuItem onClick={() => onSelectMode("video")} className="cursor-pointer gap-2 text-xs focus:bg-zinc-900 focus:text-white">
                                                <Film className="size-3.5 text-zinc-400" />
                                                <span>视频镜头</span>
                                            </DropdownMenuItem>
                                            <DropdownMenuItem onClick={() => onSelectMode("text")} className="cursor-pointer gap-2 text-xs focus:bg-zinc-900 focus:text-white">
                                                <MessageSquareText className="size-3.5 text-zinc-400" />
                                                <span>剧本文本</span>
                                            </DropdownMenuItem>
                                            <DropdownMenuSeparator className="bg-zinc-800/80" />
                                            <DropdownMenuItem onClick={() => onToggleAgentMode(true)} className="cursor-pointer gap-2 text-xs focus:bg-zinc-900 focus:text-white">
                                                <Orbit className="size-3.5 text-zinc-400" />
                                                <span>导演 Agent</span>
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
                                            placeholder={`${modeLabels[mode]}模型`}
                                            showSelectedPrice={false}
                                            showOptionPrices
                                            variant="creation"
                                        />
                                    </div>

                                    <PromptInputAction tooltip="从素材库添加参考内容">
                                        <Button type="button" variant="ghost" size="icon-sm" onClick={onOpenLibrary} aria-label="从素材库添加参考内容" className="size-7 rounded-lg text-zinc-400 hover:bg-zinc-900 hover:text-zinc-200">
                                            <Paperclip className="size-3.5" />
                                        </Button>
                                    </PromptInputAction>
                                </div>

                                <div className="flex items-center gap-1.5" onClick={(e) => e.stopPropagation()}>
                                    <VoiceRecordingButton className="v0-home-voice-btn" disabled={busy} onTranscribed={(text) => onPromptChange(prompt.trim() ? `${prompt} ${text}` : text)} />
                                    <PromptInputAction tooltip={canSubmit ? "开始创作" : "输入提示词后发送"}>
                                        <Button
                                            type="button"
                                            size="icon-sm"
                                            disabled={busy || !canSubmit}
                                            aria-label="发送提示词"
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
                    )}

                    {/* Quick Suggestion Pills + Refresh */}
                    <div className="mt-4 flex flex-wrap items-center justify-center gap-2">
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
                                    <PromptSuggestion
                                        variant="outline"
                                        size="sm"
                                        onClick={() => startPrompt(item.mode, item.prompt)}
                                        className="h-7 gap-1.5 rounded-full border-zinc-800/90 bg-zinc-950/70 px-2.5 text-xs font-normal text-zinc-300 hover:border-zinc-700 hover:bg-zinc-900 hover:text-white"
                                    >
                                        <Icon className="size-3.5 text-zinc-400" />
                                        <span>{item.label}</span>
                                    </PromptSuggestion>
                                </motion.span>
                            );
                        })}
                        <Button
                            type="button"
                            variant="outline"
                            size="icon-sm"
                            aria-label="换一批示例"
                            onClick={() => setSuggestionOffset((prev) => prev + 4)}
                            className="size-7 rounded-full border-zinc-800/90 bg-zinc-950/70 text-zinc-400 hover:border-zinc-700 hover:bg-zinc-900 hover:text-white"
                        >
                            <motion.span className="inline-flex" initial={false} animate={{ rotate: reducedMotion ? 0 : suggestionOffset * 90 }} transition={{ duration: reducedMotion ? 0 : 0.45, ease: "easeInOut" }}>
                                <RefreshCw className="size-3.5" />
                            </motion.span>
                        </Button>
                    </div>
                </section>

                {/* Start with a template Section */}
                <section aria-labelledby="v0-templates-heading" className="mx-auto mt-24 w-full max-w-[1264px] shrink-0 scroll-mt-20 px-6 pb-20 sm:mt-32">
                    <div className="mb-5 flex flex-wrap items-center justify-between gap-4">
                        <h2 id="v0-templates-heading" className="text-lg font-semibold tracking-tight text-white sm:text-xl">
                            从模板开始创作
                        </h2>

                        <div className="flex flex-wrap items-center gap-2">
                            {TEMPLATE_FILTERS.map((filter) => {
                                const Icon = filter.icon;
                                const active = templateFilter === filter.id;
                                return (
                                    <PromptSuggestion
                                        key={filter.id}
                                        variant="outline"
                                        size="sm"
                                        aria-pressed={active}
                                        onClick={() => setTemplateFilter((current) => (current === filter.id ? "all" : filter.id))}
                                        className={cn(
                                            "h-8 gap-1.5 rounded-full px-3.5 text-xs font-normal transition-colors",
                                            active ? "border-zinc-600 bg-zinc-900 text-white" : "border-zinc-800/90 bg-zinc-950/70 text-zinc-300 hover:border-zinc-700 hover:bg-zinc-900 hover:text-white",
                                        )}
                                    >
                                        <Icon className="size-3.5 text-zinc-400" />
                                        <span>{filter.label}</span>
                                    </PromptSuggestion>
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
                                <span>{showAllTemplates ? "收起列表" : "Browse all"}</span>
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
                                    <button type="button" aria-label={`查看模板：${item.title}`} onClick={() => setDetailItem(item)} className="w-full text-left outline-none focus-visible:ring-2 focus-visible:ring-zinc-600 rounded-xl">
                                        <div className="aspect-video w-full overflow-hidden rounded-xl border border-zinc-800/90 bg-zinc-950 transition-colors duration-200 group-hover:border-zinc-700 [&_img]:h-full [&_img]:w-full [&_img]:object-cover">
                                            <InspirationCover key={item.image} image={item.image} />
                                        </div>
                                    </button>

                                    <div className="mt-3 flex items-center gap-3 px-0.5">
                                        <Avatar className="size-7 shrink-0 border border-zinc-800 bg-zinc-900">
                                            <AvatarFallback className="bg-zinc-900 font-mono text-xs font-medium text-zinc-300">{avatarMonogram(item)}</AvatarFallback>
                                        </Avatar>
                                        <div className="min-w-0 flex-1">
                                            <button type="button" onClick={() => setDetailItem(item)} className="block max-w-full truncate text-left text-xs font-medium text-zinc-100 transition-colors hover:text-white">
                                                {item.title}
                                            </button>
                                            <div className="mt-0.5 flex items-center gap-2.5 text-xs text-zinc-500">
                                                <span className="truncate">{showSources ? item.credit || inspirationSourceOf(item).label : modeLabels[item.mode]}</span>
                                                <button
                                                    type="button"
                                                    aria-pressed={isFav}
                                                    aria-label={`${isFav ? "取消收藏" : "收藏"}：${item.title}`}
                                                    onClick={() => toggleFavorite(id)}
                                                    className="inline-flex shrink-0 items-center gap-1 transition-colors hover:text-zinc-300"
                                                >
                                                    <Heart className={cn("size-3", isFav && "fill-current text-zinc-200")} />
                                                    <span>{isFav ? "已收藏" : "收藏"}</span>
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
                            暂无此类模板，试试其他分类。
                        </p>
                    ) : null}
                </section>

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
                            title: custom ? "删除这条灵感？" : "隐藏这条灵感？",
                            content: custom ? `「${item.title}」会从本地灵感库移除。` : `隐藏「${item.title}」后，可在灵感库的已隐藏视图恢复。`,
                            okText: custom ? "删除" : "隐藏",
                            okButtonProps: { danger: true },
                            cancelText: "保留",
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
                        message.success("已保存修改");
                    }}
                />
            </div>
        </TooltipProvider>
    );
}
