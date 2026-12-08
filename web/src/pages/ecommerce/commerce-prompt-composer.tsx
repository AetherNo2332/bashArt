// 电商创作面板：画面描述区块（输入框、示例、描述短语）。
// 纯 UI host：状态、ref 与回调由 ecommerce/index.tsx 传入，逻辑保持不变。

import { Input } from "antd";
import { LightbulbIcon } from "@/components/ui/ecommerce-icons";
import { promptHasPhrase, togglePromptPhrase } from "@/lib/prompt-phrases";
import type { ClipboardEvent as ReactClipboardEvent, Dispatch, DragEvent as ReactDragEvent, KeyboardEvent as ReactKeyboardEvent, MutableRefObject, ReactNode, RefObject, SetStateAction } from "react";
import type { EcommerceDraft } from "@/services/api/ecommerce";
import { mightContainCommerceImage } from "./image-transfer";
import type { CommercePhraseGroup } from "./scenes";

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

export function CommercePromptComposer({
    composerDropping,
    promptBox,
    composerDragEnter,
    composerDragLeave,
    restoring,
    uploadLock,
    hasQueuedProductImport,
    composerDropDepth,
    setComposerDropping,
    dropComposerImages,
    composerText,
    changeComposerInstruction,
    submitComposerOnEnter,
    pasteComposerImages,
    selectedQuickType,
    setComposerTextOverride,
    update,
    activePhraseGroup,
    phraseGroups,
    setPhraseGroup,
}: {
    composerDropping: boolean;
    promptBox: RefObject<HTMLDivElement | null>;
    composerDragEnter: (event: ReactDragEvent<HTMLDivElement>) => void;
    composerDragLeave: () => void;
    restoring: boolean;
    uploadLock: MutableRefObject<boolean>;
    hasQueuedProductImport: () => boolean;
    composerDropDepth: MutableRefObject<number>;
    setComposerDropping: Dispatch<SetStateAction<boolean>>;
    dropComposerImages: (event: ReactDragEvent<HTMLDivElement>) => void;
    composerText: string;
    changeComposerInstruction: (instruction: string) => void;
    submitComposerOnEnter: (event: ReactKeyboardEvent<HTMLTextAreaElement>) => void;
    pasteComposerImages: (event: ReactClipboardEvent<HTMLTextAreaElement>) => void;
    selectedQuickType: string;
    setComposerTextOverride: Dispatch<SetStateAction<string | null>>;
    update: <K extends keyof EcommerceDraft>(key: K, value: EcommerceDraft[K]) => void;
    activePhraseGroup: CommercePhraseGroup | undefined;
    phraseGroups: CommercePhraseGroup[];
    setPhraseGroup: Dispatch<SetStateAction<string>>;
}) {
    return (
        <ComposerBlock title="画面描述" hint="点选短语会写入描述，可继续修改">
            <div
                className={`ecs-prompt${composerDropping ? " is-dropping" : ""}`}
                ref={promptBox}
                onClick={(event) => {
                    if (!(event.target as HTMLElement).closest("button,label,input,textarea")) promptBox.current?.querySelector("textarea")?.focus();
                }}
                onDragEnter={composerDragEnter}
                onDragLeave={composerDragLeave}
                onDragOver={(event) => {
                    if (!mightContainCommerceImage(event.dataTransfer)) return;
                    event.preventDefault();
                    event.dataTransfer.dropEffect = restoring || (uploadLock.current && !hasQueuedProductImport()) ? "none" : "copy";
                }}
                onDropCapture={(event) => {
                    composerDropDepth.current = 0;
                    setComposerDropping(false);
                    if (hasQueuedProductImport()) dropComposerImages(event);
                }}
                onDrop={dropComposerImages}
            >
                {composerDropping ? (
                    <div className="ecs-prompt-drop" aria-hidden="true">
                        松开即可添加商品图
                    </div>
                ) : null}
                <Input.TextArea
                    aria-label="电商创作输入"
                    variant="borderless"
                    value={composerText}
                    autoSize={{ minRows: 4, maxRows: 10 }}
                    enterKeyHint="send"
                    onChange={(event) => changeComposerInstruction(event.target.value)}
                    onKeyDown={submitComposerOnEnter}
                    onPaste={pasteComposerImages}
                    placeholder={`描述这组${selectedQuickType}：商品、场景、光线与要强调的细节。也可以直接粘贴或拖入商品图。`}
                />
                <div className="ecs-prompt-meta">
                    <div className="commerce-example-wrap">
                        <button
                            type="button"
                            className="ecs-text-button"
                            aria-label="填入示例描述"
                            onClick={() => {
                                const example = "为参考图中的商品设计一套高级电商图，包含商品主视觉、真实使用场景和可见细节。保留产品外观，不添加未经确认的参数或功效。";
                                setComposerTextOverride(example);
                                update("instruction", example);
                            }}
                        >
                            <LightbulbIcon size={14} />
                            示例
                        </button>
                        <div className="commerce-example-preview" role="note">
                            <img src="/commerce/examples/diffuser-white-v1.png" alt="白底商品图案例" />
                            <span>示例商品仅供预览；生成时以你的商品图为准。</span>
                        </div>
                    </div>
                    <span>Enter 发送 · Shift + Enter 换行</span>
                </div>
            </div>
            {activePhraseGroup ? (
                <div className="ecs-phrases">
                    <div className="ecs-phrase-tabs" role="tablist" aria-label="描述短语分类">
                        {phraseGroups.map((group) => (
                            <button type="button" key={group.key} role="tab" aria-selected={group.key === activePhraseGroup.key} onClick={() => setPhraseGroup(group.key)}>
                                {group.label}
                            </button>
                        ))}
                    </div>
                    <div className="ecs-phrase-chips" role="group" aria-label={`${activePhraseGroup.label}短语，点击加入或移出描述`}>
                        {activePhraseGroup.phrases.map((phrase) => (
                            <button type="button" key={phrase} className="ecs-chip" aria-pressed={promptHasPhrase(composerText, phrase)} onClick={() => changeComposerInstruction(togglePromptPhrase(composerText, phrase))}>
                                {phrase}
                            </button>
                        ))}
                    </div>
                </div>
            ) : null}
        </ComposerBlock>
    );
}
