import { lazy, Suspense, useEffect, useRef } from "react";
import { App } from "antd";

import { AppModal } from "@/components/ui/product/app-modal";
import { getTool, type ToolSummary } from "@/services/api/tools";
import { CanvasNodeType } from "@/types/canvas";

const FilmCardDesk = lazy(() => import("./film-cards/film-card-desk"));
const CanvasWorkspaceToolPanel = lazy(() => import("@/components/canvas/canvas-workspace-tool-panel").then((module) => ({ default: module.CanvasWorkspaceToolPanel })));

const PET_PROMPT = "一张片场萌友卡。一只戴着迷你导演帽的可爱小动物，手绘线稿与轻柔的彩色铅笔质感，轮廓清晰，干净的背景，无文字。";

export type CanvasStudioAssetView = "cards" | "album" | "motion";

export function CanvasStudioAssets({ kind, owner, close, insert }: {
    kind: CanvasStudioAssetView;
    owner: string;
    close: () => void;
    insert: (title: string, prompt: string, type: typeof CanvasNodeType.Text | typeof CanvasNodeType.Image) => void;
}) {
    const request = useRef<AbortController | null>(null);
    const { message } = App.useApp();
    useEffect(() => () => request.current?.abort(), []);

    async function insertTool(tool: ToolSummary) {
        request.current?.abort();
        const controller = new AbortController();
        request.current = controller;
        try {
            const item = await getTool(tool.id, { signal: controller.signal });
            if (controller.signal.aborted) return;
            const prompt = item.prompt.trim();
            if (!prompt) {
                message.warning("这个工具暂无可插入的提示词");
                return;
            }
            insert(item.label, prompt, CanvasNodeType.Text);
        } catch (error) {
            if (!controller.signal.aborted) message.error(error instanceof Error ? error.message : "工具读取失败");
        }
    }

    const dismiss = () => {
        request.current?.abort();
        close();
    };
    return (
        <Suspense fallback={<AppModal open title="正在加载" footer={null} onCancel={dismiss}><p role="status">请稍候…</p></AppModal>}>
            {kind !== "motion" ? (
                <FilmCardDesk initialTab={kind === "album" ? "album" : "packs"} owner={owner} close={dismiss}
                    onInsert={(card) => insert(card.title, card.prompt, CanvasNodeType.Text)}
                    onCreatePet={() => insert("片场萌友", PET_PROMPT, CanvasNodeType.Image)} />
            ) : (
                <AppModal open title="运镜预览" onCancel={dismiss} footer={null} width={760}>
                    <div className="flex h-[min(640px,67dvh)] min-h-0 flex-col" data-canvas-no-zoom data-canvas-wheel-scroll>
                        <CanvasWorkspaceToolPanel initialTab="motion" onInsert={(tool) => void insertTool(tool)} />
                    </div>
                </AppModal>
            )}
        </Suspense>
    );
}
