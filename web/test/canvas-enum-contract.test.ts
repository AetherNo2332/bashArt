import { readFileSync } from "node:fs";
import { describe, expect, test } from "bun:test";

import { configEnumOptions, videoOperationOptions } from "@/components/canvas/canvas-config-node-panel";
import { DEFAULT_STORYBOARD_COLUMNS, STORYBOARD_COLUMN_OPTIONS, resolveStoryboardVisibleColumns, storyboardColumnLabel } from "@/lib/canvas/canvas-storyboard-columns";
import { getFieldEnum, getManifestType, getStoryboardColumnMetadata, getStoryboardVisibleColumnEnum } from "@/lib/canvas/capability-manifest";
import type { StoryboardColumn } from "@/types/canvas";

const EXPECTED_VIDEO_LABELS = ["文生视频", "图生视频", "全模态参考", "视频续写", "局部修改", "元素替换", "运镜调整", "风格迁移", "音频生视频", "版本对比", "视频拼接"];
const EXPECTED_COLUMN_LABELS = ["序号", "时长", "画面描述", "台词/旁白", "镜头意图", "观众视点", "表演调度", "景别", "情绪", "光影氛围", "音效", "镜头设计", "运镜", "时间节拍", "图片提示词", "视频提示词", "关联资产", "连续性出口", "负面要求"];
const LEGACY_COLUMN_SETS: StoryboardColumn[][] = [
    ["shotNumber", "durationSeconds", "videoMotionPrompt", "dialogue", "assets"],
    ["shotNumber", "durationSeconds", "plotDescription", "dialogue"],
    ["shotNumber", "plotDescription", "videoMotionPrompt", "dialogue"],
    ["shotNumber", "durationSeconds", "videoMotionPrompt", "dialogue", "assets", "shotSize", "narrativeIntent", "viewerPOV", "performanceBlocking", "camera", "motion", "timeBeats", "lightingAndAtmosphere", "continuityOut", "negativePrompt"],
];

describe("配置面板枚举控件来自 capability manifest", () => {
    test("三类选项值与 manifest enum 逐项一致", () => {
        expect(videoOperationOptions.map((option) => option.value)).toEqual(getFieldEnum("video", "metadata.videoEditOperation"));
        expect(videoOperationOptions.map((option) => option.label)).toEqual(EXPECTED_VIDEO_LABELS);
        expect(configEnumOptions(true).generationModeOptions.map((option) => option.value)).toEqual(["image", "video", "audio"]);
        expect(configEnumOptions(true).workflowProviderOptions.map((option) => option.value)).toEqual(getFieldEnum("config", "metadata.workflowProvider"));
        expect(configEnumOptions(false).workflowProviderOptions.map((option) => option.value)).toEqual(["model"]);
    });

    test("manifest 暂缺 enum 的项不删控件，面板不再手写枚举数组", () => {
        const panel = readFileSync(new URL("../src/components/canvas/canvas-config-node-panel.tsx", import.meta.url), "utf8");
        expect(panel).toContain("manifest 暂缺 enum videoEditOperation=enhance，待后端声明");
        expect(panel).toContain('getFieldEnum("video", "metadata.videoEditOperation")');
        expect(panel).toContain('getFieldEnum("config", "metadata.generationMode")');
        expect(panel).toContain('getFieldEnum("config", "metadata.workflowProvider")');
        expect(panel).not.toContain('{ label: "文生视频", value: "text_to_video" }');
        expect(panel).not.toContain('{ label: "生图", value: "image" }');
        expect(panel).not.toContain('{ label: "模型", value: "model" }');
    });
});

describe("剧情列集合收口到 manifest，UI 专有元数据不丢", () => {
    test("列值集合与顺序来自 script manifest enum", () => {
        const values = getStoryboardVisibleColumnEnum();
        expect(values).toHaveLength(19);
        expect(STORYBOARD_COLUMN_OPTIONS.map((option) => option.value)).toEqual(values);
        expect(STORYBOARD_COLUMN_OPTIONS.map((option) => option.label)).toEqual(EXPECTED_COLUMN_LABELS);
        expect(STORYBOARD_COLUMN_OPTIONS.length).toBeLessThanOrEqual(getStoryboardColumnMetadata().visibleColumnsField?.maxItems ?? 0);
    });

    test("默认列与 legacy 集都是 manifest 列集合的子集，迁移行为不变", () => {
        const values = getStoryboardVisibleColumnEnum()!;
        for (const column of DEFAULT_STORYBOARD_COLUMNS) expect(values).toContain(column);
        for (const legacy of LEGACY_COLUMN_SETS) {
            for (const column of legacy) expect(values, column).toContain(column);
            expect(resolveStoryboardVisibleColumns(legacy)).toEqual([...DEFAULT_STORYBOARD_COLUMNS]);
        }
        expect(DEFAULT_STORYBOARD_COLUMNS.map(storyboardColumnLabel)).toEqual(["序号", "时长", "画面描述", "景别", "运镜", "关联资产"]);
    });

    test("manifest 暂缺的默认/legacy/标签声明仍由 UI 协议保留并注释", () => {
        const source = readFileSync(new URL("../src/lib/canvas/canvas-storyboard-columns.ts", import.meta.url), "utf8");
        expect(source).toContain("manifest 暂缺 enum storyboardColumnLabels/DefaultColumnNames/LegacyDefaultColumnSets");
        expect(source).toContain("getStoryboardVisibleColumnEnum");
    });
});

describe("收口不退化且生成链不合并", () => {
    test("character variant、visualOnly 与 plugin 扩展保持 M1 口径", () => {
        expect(getManifestType("character", "character")).toMatchObject({ type: "character", variant: "character", baseType: "text" });
        expect(getFieldEnum("character", "metadata.generationMode", "character")).toBeUndefined();
        expect(getManifestType("script")?.visualOnly).toBe(true);
        expect(getStoryboardVisibleColumnEnum()).toHaveLength(19);
        expect(getFieldEnum("vendor:custom-node", "metadata.content")).toBeUndefined();
        expect(getStoryboardVisibleColumnEnum()?.every((value) => typeof value === "string")).toBe(true);
    });

    test("generation-contract.generated.ts 保持独立事实源", () => {
        const source = readFileSync(new URL("../src/lib/canvas/capability-manifest.ts", import.meta.url), "utf8");
        expect(source).toContain("generation-contract.generated.ts");
        expect(source).not.toContain('from "./generation-contract"');
    });
});
