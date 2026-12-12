import { describe, expect, test } from "bun:test";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";

import { ImageParameterFields } from "../src/components/image-parameter-fields";
import { ImageSettingsPanel } from "../src/components/image-settings-panel";
import { canvasThemes } from "../src/lib/canvas-theme";
import { MAX_GENERATION_BATCH, batchQuoteTotal, currentGenerationBatchLimit, generationBatchLimit, normalizeGenerationCount } from "../src/lib/generation-batch-limit";
import { projectImageParameters, type ImageParameter } from "../src/lib/image-parameters";
import { defaultImageCapabilityConfig } from "../src/lib/model-capabilities";
import { workbenchBatchLimit } from "../src/pages/workbench/workbench-batches";
import type { AiConfig } from "../src/stores/use-config-store";
import { useUserStore } from "../src/stores/use-user-store";

// 单次只能出 1 张的模型：count 参数 max=1，画布和创作页按拆单数选择张数。
const declaredParameters: ImageParameter[] = [
    { name: "size", label: "画面比例", type: "string", values: ["1:1", "16:9"], default: "1:1", binding: "aspectRatio", enabled: true },
    { name: "count", label: "生成张数", type: "integer", min: 1, max: 1, step: 1, default: 1, binding: "imageCount", enabled: true, description: "固定 1 张" },
];

function declaredProfile() {
    const base = defaultImageCapabilityConfig();
    return projectImageParameters({ ...base, size: { ...base.size, parameter: "aspect_ratio" } }, declaredParameters);
}

function renderFields(count: string, countLimit?: number) {
    return renderToStaticMarkup(createElement(ImageParameterFields, { profile: declaredProfile(), config: { count } as AiConfig, countLimit, onChange: () => {} }));
}

// count 参数声明 max 可变的模型，用来区分「模型单次出图上限」与「画布拆单上限」两条分支。
function renderFieldsWithModelMax(count: string, modelMax: number, countLimit?: number) {
    const base = defaultImageCapabilityConfig();
    const profile = projectImageParameters({ ...base, size: { ...base.size, parameter: "aspect_ratio" } }, [{ ...declaredParameters[1], max: modelMax }, declaredParameters[0]]);
    return renderToStaticMarkup(createElement(ImageParameterFields, { profile, config: { count } as AiConfig, countLimit, onChange: () => {} }));
}

// 面板级用例用 gemini-image：它的模型单次出图上限是 4，能区分「模型上限」与「拆单硬上限 15」。
function panelConfig(count: string) {
    const model = "gemini-image-probe";
    return {
        imageModel: model,
        model,
        size: "1:1",
        count,
        transparentBackground: "false",
        channels: [
            {
                id: "ch-probe",
                scope: "system",
                enabled: true,
                name: "probe",
                baseUrl: "/api/ai/system/CHANNEL",
                apiFormat: "openai",
                concurrencyLimit: 0,
                models: [model],
                modelCosts: [{ model, protocol: "gemini-image", capability: "image", priceConfigured: true }],
                hasApiKey: true,
                hasSecretKey: false,
                createdAt: "",
                updatedAt: "",
            },
        ],
    } as unknown as AiConfig;
}

function renderPanel(count: string, countLimit?: number) {
    return renderToStaticMarkup(createElement(ImageSettingsPanel, { config: panelConfig(count), countLimit, onConfigChange: () => {}, theme: canvasThemes.dark }));
}

// 自定义张数输入框只在 count >= 4 时回显真实值；小于 4 时固定显示草稿 4，靠选中 pill 判断。
function panelStepperValue(html: string) {
    const tag = html.match(/<input[^>]*aria-label="自定义生成张数"[^>]*>/)?.[0] ?? "";
    return tag.match(/value="([^"]*)"/)?.[1] ?? "";
}

function selectedPillText(html: string) {
    const pill = html.match(/<button type="button" class="h-8 cursor-pointer[^"]*" style="background:rgba\(255,255,255,\.10\)[^"]*">([^<]*)<\/button>/);
    return pill?.[1];
}

function countQuickButtons(html: string) {
    return (html.match(/class="flex h-8 items-center justify-center rounded-full[^"]*"/g) || []).length;
}

// 只取「增加 1 张」按钮的 disabled 属性；类名里含 Tailwind 的 disabled: 变体，不能直接搜字符串。
function stepUpButton(html: string) {
    const tag = html.match(/<button[^>]*aria-label="增加 1 张"[^>]*>/)?.[0] ?? "";
    return /\sdisabled(?:="")?[\s>]/.test(tag) ? "disabled" : "";
}

describe("generationBatchLimit", () => {
    test("按账号同时任务数取上限，至少 1", () => {
        expect(generationBatchLimit(10)).toBe(10);
        expect(generationBatchLimit(5)).toBe(5);
        expect(generationBatchLimit(2.9)).toBe(2);
        expect(generationBatchLimit(1)).toBe(1);
        expect(generationBatchLimit(0)).toBe(1);
        expect(generationBatchLimit(Number.NaN)).toBe(1);
    });
});

describe("currentGenerationBatchLimit", () => {
    test("读取当前账号的同时任务数", () => {
        useUserStore.getState().setRuntimeLimits({ activeTaskLimit: 10, resourceUploadMB: 50 });
        expect(currentGenerationBatchLimit()).toBe(10);
        useUserStore.getState().setRuntimeLimits({ activeTaskLimit: 3, resourceUploadMB: 50 });
        expect(currentGenerationBatchLimit()).toBe(3);
        useUserStore.getState().setRuntimeLimits({ activeTaskLimit: 0, resourceUploadMB: 50 });
        expect(currentGenerationBatchLimit()).toBe(1);
    });
});

describe("MAX_GENERATION_BATCH 与 normalizeGenerationCount", () => {
    test("拆单数的硬上限只有一处定义", () => {
        expect(MAX_GENERATION_BATCH).toBe(15);
        // 账号并发高于硬上限时收敛到 15，不再各自写死。
        expect(generationBatchLimit(100)).toBe(15);
        expect(generationBatchLimit(15)).toBe(15);
        expect(generationBatchLimit(16)).toBe(15);
    });

    test("非法输入回落到 1，负数不取绝对值", () => {
        expect(normalizeGenerationCount(undefined, 15)).toBe(1);
        expect(normalizeGenerationCount("", 15)).toBe(1);
        expect(normalizeGenerationCount("abc", 15)).toBe(1);
        expect(normalizeGenerationCount(0, 15)).toBe(1);
        expect(normalizeGenerationCount(-3, 15)).toBe(1);
        expect(normalizeGenerationCount(Number.NaN, 15)).toBe(1);
    });

    test("按上限收敛并保留合法拆单数", () => {
        expect(normalizeGenerationCount(3, 15)).toBe(3);
        expect(normalizeGenerationCount("4", 15)).toBe(4);
        expect(normalizeGenerationCount(2.9, 15)).toBe(2);
        expect(normalizeGenerationCount(99, 15)).toBe(15);
        // 账号并发低于硬上限时以账号并发为准。
        expect(normalizeGenerationCount(9, 3)).toBe(3);
        expect(normalizeGenerationCount(2, 0)).toBe(1);
    });
});

describe("batchQuoteTotal", () => {
    test("单单报价按实际提交单数累加，至少按 1 单", () => {
        expect(batchQuoteTotal(500_000, 1)).toBe(0.5);
        expect(batchQuoteTotal(500_000, 5)).toBe(2.5);
        expect(batchQuoteTotal(0, 5)).toBe(0);
        expect(batchQuoteTotal(1_000_000, 0)).toBe(1);
        expect(batchQuoteTotal(1_000_000, Number.NaN)).toBe(1);
    });
});

describe("workbenchBatchLimit", () => {
    test("图片工作台仍按账号同时任务数取上限", () => {
        expect(workbenchBatchLimit("image", 1, 10)).toBe(10);
        expect(workbenchBatchLimit("video", 1, 10)).toBe(8);
    });

    test("视频不超过 8，图片不超过 12，并发很小时至少 1", () => {
        expect(workbenchBatchLimit("video", 1, 100)).toBe(8);
        expect(workbenchBatchLimit("image", 1, 100)).toBe(12);
        expect(workbenchBatchLimit("image", 4, 100)).toBe(12);
        expect(workbenchBatchLimit("image", 1, 0)).toBe(1);
        expect(workbenchBatchLimit("video", 1, 0)).toBe(1);
    });
});

describe("ImageParameterFields 的张数上限", () => {
    test("传 countLimit 时单次只能出 1 张的模型也能选张数，并用拆单数取值", () => {
        const limited = renderFields("3", 4);
        expect(limited).toContain("生成张数");
        expect(limited).toContain(">3<");
        // 张数是拆单数，模型单次张数说明不再适用。
        expect(limited).not.toContain("固定 1 张");
    });

    test("不传 countLimit 时保持原逻辑，单次 1 张的模型不显示张数", () => {
        expect(renderFields("3")).not.toContain("生成张数");
    });

    test("传 countLimit 时上限是硬上限与 countLimit 取小，不受模型 maxOutputs 影响", () => {
        // 模型单次只能出 1 张，但拆单上限为 4：取值被收敛到 4。
        expect(renderFieldsWithModelMax("9", 1, 4)).toContain('value="4"');
        // countLimit 高于硬上限时收敛到 15，不再各自写死。
        expect(renderFieldsWithModelMax("9", 1, 99)).toContain('value="9"');
        expect(renderFieldsWithModelMax("9", 1, MAX_GENERATION_BATCH)).toContain('value="9"');
        expect(countQuickButtons(renderFieldsWithModelMax("9", 1, 2))).toBe(2);
    });

    test("不传 countLimit 时上限仍是模型单次出图上限，不套用拆单硬上限", () => {
        // 模型声明 max=20：18 张仍可继续增加，说明这里没有被拆单硬上限 15 收敛。
        const wide = renderFieldsWithModelMax("18", 20);
        expect(wide).toContain('value="18"');
        expect(stepUpButton(wide)).toBe("");
        // 模型声明 max=15：到 15 张就停住，说明上限来自模型单次出图上限。
        expect(stepUpButton(renderFieldsWithModelMax("15", 15))).toBe("disabled");
        // 模型只能出 2 张时仍按模型上限渲染，不因拆单上限变成 3 档以上。
        expect(countQuickButtons(renderFieldsWithModelMax("2", 2))).toBe(2);
    });
});

describe("ImageSettingsPanel 的张数上限", () => {
    test("传 countLimit 时按拆单上限收敛，负数回落 1 且不取绝对值", () => {
        // 负数按非法输入处理：-3 回落到 1，不被静默解释成生成 3 张。
        expect(selectedPillText(renderPanel("-3", 6))).toBe("1");
        expect(panelStepperValue(renderPanel("-3", 6))).toBe("4");
        // 超过拆单上限时截断到上限。
        expect(panelStepperValue(renderPanel("99", 6))).toBe("6");
        // countLimit 高于硬上限时按 MAX_GENERATION_BATCH 收敛。
        expect(panelStepperValue(renderPanel("99", 20))).toBe(String(MAX_GENERATION_BATCH));
        expect(panelStepperValue(renderPanel("99", MAX_GENERATION_BATCH))).toBe(String(MAX_GENERATION_BATCH));
    });

    test("不传 countLimit 时上限是模型单次出图上限，不套用拆单硬上限", () => {
        // gemini-image 单次最多 4 张：输入 99 收敛到 4 而不是 15。
        expect(panelStepperValue(renderPanel("99"))).toBe("4");
        // 到模型上限后不能再加，说明上限来自 maxOutputs。
        expect(stepUpButton(renderPanel("99"))).toBe("disabled");
        expect(stepUpButton(renderPanel("9", 6))).toBe("disabled");
    });
});
