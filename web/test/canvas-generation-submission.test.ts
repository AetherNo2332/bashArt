import { describe, expect, test } from "bun:test";

import { buildGenerationSubmission, canvasGenerationPromptMetadata, canvasGenerationRequestFingerprint, renderWirePayload, runCanvasGenerationSubmissionOnce } from "@/lib/canvas/canvas-generation-submission";
import type { CanvasNodeData } from "@/types/canvas";

function fingerprint(overrides: Partial<Parameters<typeof canvasGenerationRequestFingerprint>[0]> = {}) {
    return canvasGenerationRequestFingerprint({
        nodeId: "node-1",
        mode: "video",
        prompt: "夜晚的城市",
        model: "video-model",
        options: { size: "16:9", videoSeconds: 10, vquality: "768p" },
        context: {
            referenceImages: [{ id: "image-1", name: "reference.png", type: "image/png", dataUrl: "", storageKey: "resource:image-1" }],
            referenceVideos: [],
            referenceAudios: [],
            characterReferences: [],
            resolvedCharacterVersions: [],
            resolvedCharacterVoices: [],
        },
        ...overrides,
    });
}

describe("canvas generation submission", () => {
    test("画布只保留带槽位的草稿 prompt", () => {
        expect(canvasGenerationPromptMetadata("自我介绍 @图片1")).toEqual({ prompt: "自我介绍 @图片1" });
    });

    test("同一节点的并发提交只执行一次", async () => {
        const locks = new Map<string, Promise<unknown>>();
        let executions = 0;
        let duplicates = 0;
        let release!: () => void;
        const pending = new Promise<void>((resolve) => {
            release = resolve;
        });
        const run = () =>
            runCanvasGenerationSubmissionOnce(
                locks,
                "node-1",
                async () => {
                    executions += 1;
                    await pending;
                    return "done";
                },
                () => {
                    duplicates += 1;
                },
            );

        const submissions = [run(), run(), run()];
        await Promise.resolve();
        expect(executions).toBe(1);
        expect(duplicates).toBe(2);
        release();
        expect(await Promise.all(submissions)).toEqual(["done", "done", "done"]);

        await run();
        expect(executions).toBe(2);
    });

    test("冻结函数：草稿经 skill/style 冻结、设定域深拷贝，wire 渲染平铺键但不写画布", () => {
        const node = {
            id: "image-1",
            type: "image",
            width: 400,
            height: 500,
            position: { x: 0, y: 0 },
            metadata: {
                prompt: "自我介绍 @图片1",
                count: 3,
                inputBindings: [{ id: "node:img", nodeId: "img", mediaType: "image", role: "reference", order: 0, resolution: "latest" }],
                generationSettings: {
                    version: 1,
                    mode: "image",
                    prompt: "",
                    options: { size: "9:16", quality: "high", transparentBackground: false },
                    referenceBindings: [],
                    textInputMode: "append-sources",
                },
            },
        } as CanvasNodeData;
        const submission = buildGenerationSubmission(node, { applySkillStyle: (draft) => `${draft.trim()} · styled` });
        expect(submission.frozenPrompt).toBe("自我介绍 @图片1 · styled");
        expect(submission.count).toBe(3);
        expect(submission.settings.mode).toBe("image");
        // wire 渲染平铺键（后端未迁移消费者 / 双字段 payload）。
        expect(submission.wire).toMatchObject({ size: "9:16", quality: "high", transparentBackground: false, count: 3 });
        // 冻结函数只读画布：原节点不含任何平铺键。
        expect((node.metadata as Record<string, unknown>).size).toBeUndefined();
        expect((node.metadata as Record<string, unknown>).quality).toBeUndefined();
        expect(node.metadata?.generationSettings?.options.size).toBe("9:16");
    });

    test("冻结指纹：同一设定稳定，设定或声明变化即改变", () => {
        const node = {
            id: "image-1",
            type: "image",
            width: 400,
            height: 500,
            position: { x: 0, y: 0 },
            metadata: {
                prompt: "一只猫",
                generationSettings: { version: 1, mode: "image", prompt: "", options: { size: "1:1" }, referenceBindings: [], textInputMode: "append-sources" },
            },
        } as CanvasNodeData;
        const build = () => buildGenerationSubmission(node, { applySkillStyle: (draft) => draft });
        expect(build().fingerprint).toBe(build().fingerprint);
        const changed = { ...node, metadata: { ...node.metadata, inputBindings: [{ id: "node:x", nodeId: "x", mediaType: "image" as const, role: "reference" as const, order: 0, resolution: "latest" as const }] } } as CanvasNodeData;
        expect(buildGenerationSubmission(changed, { applySkillStyle: (draft) => draft }).fingerprint).not.toBe(build().fingerprint);
    });

    test("renderWirePayload 只映射合同镜像键，不产生画布回写", () => {
        const settings = { version: 1, mode: "video" as const, prompt: "", options: { resolution: "768p", durationSeconds: 10 }, referenceBindings: [], textInputMode: "prompt-only" as const };
        const wire = renderWirePayload({ settings, count: 2 });
        expect(wire).toMatchObject({ vquality: "768p", seconds: 10, count: 2 });
        expect((wire as Record<string, unknown>).resolution).toBeUndefined();
        expect((wire as Record<string, unknown>).durationSeconds).toBeUndefined();
    });

    test("相同输入生成稳定指纹，关键内容变化会改变指纹", () => {
        expect(fingerprint({ options: { vquality: "768p", videoSeconds: 10, size: "16:9" } })).toBe(fingerprint());
        expect(fingerprint({ prompt: "白天的城市" })).not.toBe(fingerprint());
        expect(fingerprint({ model: "another-model" })).not.toBe(fingerprint());
        expect(fingerprint({ options: { size: "9:16", videoSeconds: 10, vquality: "768p" } })).not.toBe(fingerprint());
        expect(
            fingerprint({
                context: {
                    referenceImages: [{ id: "image-2", name: "other.png", type: "image/png", dataUrl: "", storageKey: "resource:image-2" }],
                    referenceVideos: [],
                    referenceAudios: [],
                    characterReferences: [],
                    resolvedCharacterVersions: [],
                    resolvedCharacterVoices: [],
                },
            }),
        ).not.toBe(fingerprint());
    });
});
