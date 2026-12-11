import { readFileSync } from "node:fs";
import { describe, expect, test } from "bun:test";

import manifestJson from "@/lib/canvas/canvas-capability.generated.json";
import {
    getFieldEnum,
    getFieldSpec,
    getManifestType,
    getVisibleFields,
    isFieldEditable,
    isFieldVisible,
} from "@/lib/canvas/capability-manifest";

type ManifestField = {
    path: string;
    kind: string;
    label: string;
    order: number;
    enum?: string[];
    element?: Record<string, ManifestField>;
    bounds?: { min: number; max: number; exclusiveMin: boolean };
    writable: boolean;
    editable: boolean;
    projected: boolean;
    summary: boolean;
};

const golden = manifestJson as unknown as {
    types: Array<{ type: string; variant: string; fields?: Record<string, ManifestField> }>;
};

function goldenSpec(type: string, key: string): ManifestField {
    const entry = golden.types.find((item) => item.type === type && item.variant === "")!;
    return entry.fields![key];
}

describe("browser facade 字段契约来自 capability manifest", () => {
    test("CanvasCapabilityField 覆盖 golden 全字段且类型可读", () => {
        const content = getFieldSpec("text", "metadata.content")!;
        expect(content).toMatchObject({
            path: "metadata.content",
            kind: "string",
            label: "正文",
            description: "节点正文",
            order: 20,
            maxRunes: 16000,
            writable: false,
            editable: true,
            duplicable: false,
            projected: true,
            summary: true,
            searchable: true,
            secret: false,
            reference: false,
            wrap: true,
        });
        expect(getFieldSpec("text", "title")!.description).toBe("节点标题");
        expect(getFieldSpec("image", "metadata.assetTags")!.maxItems).toBe(goldenSpec("image", "assetTags").maxItems ?? 100);
        expect(getFieldSpec("count", "metadata.count")).toBeUndefined();
        expect(getFieldSpec("text", "metadata.count")!.bounds).toEqual(goldenSpec("text", "count").bounds);
    });

    test("可见字段按 summary/detail 列表与 Projected/Summary 口径", () => {
        const text = getVisibleFields("text").map((field) => field.path);
        expect(text).toContain("metadata.content");
        expect(text).toContain("metadata.composerContent");
        expect(text).not.toContain("title");

        const image = getVisibleFields("image").map((field) => field.path);
        expect(image).toContain("metadata.prompt");
        expect(image).toContain("metadata.composerContent");
        expect(image).toContain("metadata.pluginId"); // detailFields 列出但 golden 未标 projected，列表口径仍可见

        expect(getVisibleFields("script").map((field) => field.path)).toContain("metadata.storyboard.visibleColumns");
        expect(getVisibleFields("batch-table").map((field) => field.path)).toContain("metadata.batchTable.globalPrompt");
        expect(isFieldVisible("config", "metadata.generationMode")).toBe(true);
        expect(isFieldVisible("config", "workflowProvider")).toBe(true);
    });

    test("可编辑判定严格是 Editable && Writable", () => {
        // getEditableFields 的 editable && writable 过滤把 UI 就地编辑的 text/markdown.content 排除在外，
        // 与 isFieldEditable 同一份判据却口径不同，已删除；可编辑面统一读 isFieldEditable。
        expect(isFieldEditable("text", "metadata.composerContent")).toBe(true);
        expect(isFieldEditable("text", "metadata.content")).toBe(false); // content 可就地编辑但 writable=false，仅 patch 通道不可写
        expect(isFieldEditable("config", "metadata.generationMode")).toBe(true);
        expect(isFieldEditable("config", "metadata.workflowProvider")).toBe(true);
        for (const [type, field] of [["config", "metadata.generationMode"], ["video", "metadata.videoEditOperation"]] as const) {
            const spec = getFieldSpec(type, field)!;
            expect(spec.editable && spec.writable).toBe(true);
        }
        expect(getFieldSpec("text", "metadata.content")!.editable).toBe(true); // UI 就地编辑读 Fields.Editable
    });

    test("枚举值逐项来自 golden，访问器返回副本", () => {
        expect(getFieldEnum("config", "metadata.generationMode")).toEqual(goldenSpec("config", "generationMode").enum);
        expect(getFieldEnum("config", "workflowProvider")).toEqual(goldenSpec("config", "workflowProvider").enum);
        expect(getFieldEnum("video", "metadata.videoEditOperation")).toContain("concat");
        expect(getFieldEnum("text", "metadata.content")).toBeUndefined();
        const copy = getFieldEnum("config", "workflowProvider")!;
        copy.push("vendor");
        expect(getFieldEnum("config", "workflowProvider")).not.toContain("vendor");
    });

    test("集合元素 path、character variant、visualOnly 与 plugin 类型不退化", () => {
        const nested = getFieldSpec("video", "metadata.subtitleEntries.startMs")!;
        expect(nested).toMatchObject({ path: "startMs", kind: "number" });
        expect(nested.bounds).toEqual(goldenSpec("video", "subtitleEntries").element!.startMs.bounds);

        expect(getManifestType("character")).toMatchObject({ variant: "character", baseType: "text" });
        expect(getVisibleFields("character", "character").map((field) => field.path)).toEqual(["metadata.locked"]);
        expect(isFieldEditable("character", "metadata.locked", "character")).toBe(false);
        expect(getManifestType("script")?.visualOnly).toBe(true);

        const pluginType = "vendor:custom-node";
        expect(getFieldSpec(pluginType, "metadata.content")).toBeUndefined();
        expect(getVisibleFields(pluginType)).toEqual([]);
        expect(isFieldEditable(pluginType, "metadata.content")).toBe(false);
        expect(getFieldEnum(pluginType, "metadata.content")).toBeUndefined();
    });

    test("两个 UI 门面改为调用访问器，不再手写字段枚举表", () => {
        const panel = readFileSync(new URL("../src/components/canvas/canvas-config-node-panel.tsx", import.meta.url), "utf8");
        const node = readFileSync(new URL("../src/components/canvas/canvas-node.tsx", import.meta.url), "utf8");
        expect(panel).toContain('getFieldEnum("config", "metadata.generationMode")');
        expect(panel).toContain('getFieldEnum("config", "metadata.workflowProvider")');
        expect(panel).not.toContain('{ label: "生图", value: "image" }');
        expect(node).toContain('getFieldSpec(data.type, "metadata.content")');
    });
});
