// 电商创作面板：模型与规格区块（模型选择、比例、清晰度、模特、张数）。
// 纯 UI host：状态、ref 与回调由 ecommerce/index.tsx 传入，逻辑保持不变。

import { App } from "antd";
import { Minus, Plus } from "lucide-react";
import { modelCapabilityConfigFor } from "@/lib/model-capabilities";
import { ModelPicker } from "@/components/model-picker";
import type { Dispatch, ReactNode, SetStateAction } from "react";
import type { EcommerceDraft } from "@/services/api/ecommerce";
import { modelDisplayName, type AiConfig } from "@/stores/use-config-store";
import { imageSizeLabel as ratioLabel } from "./catalog";
import { automaticMarketingSelections, parseMarketingSelections } from "./marketing-materials";
import { activeCommerceReferences } from "./model-context";

/** 创作面板里的一个区块：标题 + 可选说明，区块之间只用细分隔线，不再套卡片。 */
function ComposerBlock({ title, hint, children }: { title: string; hint?: string; children: ReactNode }) {
    return (
        <section className="ecs-block" aria-label={title}>
            <header>
                <h3>{title}</h3>
                {hint ? <span>{hint}</span> : null}
            </header>
            {children}
        </section>
    );
}

function ratioPreview(value: string) {
    const parts = value.split(/[:x×]/).map(Number);
    const ratio = parts.length === 2 && parts.every((part) => Number.isFinite(part) && part > 0) ? parts[0] / parts[1] : 1;
    return { width: Math.max(9, Math.round(ratio >= 1 ? 22 : 22 * ratio)), height: Math.max(9, Math.round(ratio >= 1 ? 22 / ratio : 22)) };
}

export function CommerceModelSettings({
    config,
    draft,
    setDraft,
    ratioDisplayChoices,
    resolutionChoices,
    countLocked,
    displayCount,
    update,
    changeQuickCount,
}: {
    config: AiConfig;
    draft: EcommerceDraft;
    setDraft: Dispatch<SetStateAction<EcommerceDraft>>;
    ratioDisplayChoices: Array<{ label: string; value: string }>;
    resolutionChoices: string[];
    countLocked: boolean;
    displayCount: number;
    update: <K extends keyof EcommerceDraft>(key: K, value: EcommerceDraft[K]) => void;
    changeQuickCount: (count: number) => void;
}) {
    const { message } = App.useApp();
    return (
        <ComposerBlock title="模型与规格" hint="比例与清晰度随模型变化">
            <ModelPicker
                config={config}
                capability="image"
                value={draft.imageModel}
                requirements={{ capability: "image", input: { textCount: 1, imageCount: activeCommerceReferences(draft).length, videoCount: 0, audioCount: 0, characterCount: 0 } }}
                fullWidth
                variant="creation"
                className="creation-model-picker ecs-model-picker"
                showSelectedPrice={false}
                showOptionPrices
                placeholder="选择图片模型"
                onMissingConfig={() => message.warning("当前没有可用于本次商品图片的模型")}
                onChange={(model) => {
                    const profile = modelCapabilityConfigFor(config, model).image;
                    setDraft((current) => ({
                        ...current,
                        imageModel: model,
                        ratio: profile?.size.default || "1:1",
                        resolution: profile?.resolution.supported ? profile.resolution.default : profile?.quality.default || "auto",
                        ...(current.imageType === "marketing"
                            ? { typeOptions: { ...current.typeOptions, materialPlan: JSON.stringify(automaticMarketingSelections(parseMarketingSelections(current), profile?.size.values || [], profile?.size.default)) } }
                            : {}),
                    }));
                }}
            />
            <div className="ecs-field">
                <span>
                    比例{" "}
                    <small>
                        {modelDisplayName(config, draft.imageModel)} 支持 {ratioDisplayChoices.length} 种
                    </small>
                </span>
                <div className="ecs-ratio-grid" key={draft.imageModel}>
                    {ratioDisplayChoices.map(({ label, value }) => (
                        <button type="button" key={label} className="ecs-choice" aria-pressed={ratioLabel(draft.ratio) === label} onClick={() => update("ratio", value)}>
                            <span className="ecs-ratio-icon" style={ratioPreview(value)} aria-hidden="true" />
                            {label}
                        </button>
                    ))}
                </div>
            </div>
            <div className="ecs-field-row">
                <div className="ecs-field">
                    <span>清晰度</span>
                    <div className="ecs-segment" role="group" aria-label="清晰度">
                        {resolutionChoices.map((value) => (
                            <button type="button" key={value} aria-pressed={draft.resolution === value} onClick={() => update("resolution", value)}>
                                {value.toUpperCase()}
                            </button>
                        ))}
                    </div>
                </div>
                <div className="ecs-field">
                    <span>模特</span>
                    <div className="ecs-segment" role="group" aria-label="画面模特">
                        <button type="button" aria-pressed={!draft.modelEnabled} onClick={() => update("modelEnabled", false)}>
                            智能匹配
                        </button>
                        <button type="button" aria-pressed={draft.modelEnabled} disabled={draft.imageType === "white"} onClick={() => update("modelEnabled", true)}>
                            统一模特
                        </button>
                    </div>
                </div>
            </div>
            <div className="ecs-field">
                <span>
                    张数 <small>{countLocked ? (draft.imageType === "marketing" ? "由物料配置决定" : draft.imageType === "single" ? "单图固定 1 张" : "由方案决定") : "最多 20 张"}</small>
                </span>
                <div className="ecs-stepper" role="group" aria-label="图片张数">
                    <button type="button" aria-label="减少一张" disabled={countLocked || displayCount <= 1} onClick={() => changeQuickCount(displayCount - 1)}>
                        <Minus size={14} />
                    </button>
                    <output aria-live="polite">{displayCount} 张</output>
                    <button type="button" aria-label="增加一张" disabled={countLocked || displayCount >= 20} onClick={() => changeQuickCount(displayCount + 1)}>
                        <Plus size={14} />
                    </button>
                </div>
            </div>
        </ComposerBlock>
    );
}
