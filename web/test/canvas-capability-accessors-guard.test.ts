import { describe, expect, test } from "bun:test";

import manifestJson from "../src/lib/canvas/canvas-capability.generated.json";
import {
    CAPABILITY_MANIFEST_HASH,
    CAPABILITY_MANIFEST_SCHEMA_VERSION,
    getDocumentFieldSpec,
    getDocumentMergePolicy,
    getEditableFields,
    getFieldEnum,
    getFieldSpec,
    getManifestType,
    getStoryboardVisibleColumnEnum,
    getTaskContract,
    getVisibleFields,
    isTaskResultKey,
    isTaskResultPath,
} from "@/lib/canvas/capability-manifest";

type GoldenField = {
    path: string;
    order: number;
    projected?: boolean;
    summary?: boolean;
    editable: boolean;
    writable: boolean;
    enum?: string[];
    maxItems?: number;
};
type GoldenPatchField = { enum?: Array<string | null>; items?: { enum?: string[] } };
type GoldenType = {
    type: string;
    variant: string;
    summaryFields?: string[];
    detailFields?: string[];
    fields?: Record<string, GoldenField>;
    patchFields?: Record<string, GoldenPatchField>;
};

const golden = manifestJson as unknown as {
    schemaVersion: string;
    hash: string;
    documentFields: Record<string, { mergePolicy?: string; optional?: boolean }>;
    taskContract: {
        metadataPrefix: string;
        fencePath: string;
        timestampPath: string;
        prefix: string;
        resultKeys: string[];
        timestampMergePolicy: string;
        resultMergePolicy: string;
    };
    types: GoldenType[];
};

function goldenType(type: string, variant?: string): GoldenType {
    const entry = golden.types.find((item) => item.type === type && (variant === undefined || item.variant === variant));
    if (!entry) throw new Error(`golden 缺少类型 ${type}${variant ? `/${variant}` : ""}`);
    return entry;
}

function goldenField(entry: GoldenType, path: string): GoldenField {
    const field = Object.values(entry.fields ?? {}).find((item) => item.path === path);
    if (!field) throw new Error(`golden 类型 ${entry.type} 缺少字段 ${path}`);
    return field;
}

function fieldListed(key: string, field: GoldenField, listed?: string[]): boolean {
    const barePath = field.path.startsWith("metadata.") ? field.path.slice("metadata.".length) : field.path;
    return Boolean(
        listed?.some(
            (name) => name === key || name === barePath || name === field.path || name === `metadata.${key}` || name === `metadata.${field.path}`,
        ),
    );
}

/** 按 manifest 声明独立推导可见/可写字段面，避免拿访问器自己校验自己。 */
function goldenFields(entry: GoldenType, face: "visible" | "editable"): GoldenField[] {
    return Object.entries(entry.fields ?? {})
        .filter(([key, field]) =>
            face === "visible"
                ? Boolean(field.projected || field.summary || fieldListed(key, field, entry.summaryFields) || fieldListed(key, field, entry.detailFields))
                : field.editable && field.writable,
        )
        .sort(([leftKey, left], [rightKey, right]) => left.order - right.order || leftKey.localeCompare(rightKey))
        .map(([, field]) => field);
}

describe("三面访问器与 capability golden 对齐", () => {
    test("版本、hash 与声明存在性对齐 v7 golden", () => {
        expect(golden.schemaVersion).toBe("canvas-capabilities/v7");
        expect(golden.hash).toBe("4f742cb200c07d2b4cf8af7ac2fd7d074364aebcabdb8712eaad0fe7f16d5387");
        expect(CAPABILITY_MANIFEST_SCHEMA_VERSION).toBe(golden.schemaVersion);
        expect(CAPABILITY_MANIFEST_HASH).toBe(golden.hash);
        expect(golden.documentFields.idCounters?.mergePolicy).toBe("high-water");
        expect(golden.taskContract.timestampMergePolicy).toBe("lww-timestamp");
        expect(golden.taskContract.resultMergePolicy).toBe("task-fence");
    });

    test("document field 与 task contract 三面访问器从 golden 读取声明", () => {
        expect(getDocumentFieldSpec("idCounters")?.mergePolicy).toBe(golden.documentFields.idCounters?.mergePolicy);
        expect(getDocumentMergePolicy("idCounters")).toBe("high-water");
        expect(getDocumentMergePolicy("title")).toBe("exact-cas");
        expect(getDocumentFieldSpec("edgePresentation")?.optional).toBe(true);
        expect(getDocumentFieldSpec("title")?.optional).toBeUndefined();

        expect(getTaskContract()).toEqual(golden.taskContract);
        const contract = getTaskContract();

        for (const key of contract.resultKeys) expect(isTaskResultKey(key)).toBe(true);
        expect(isTaskResultKey(`${contract.prefix}Anything`)).toBe(true);
        expect(isTaskResultKey("custom")).toBe(false);
        expect(isTaskResultPath(`${contract.metadataPrefix}status`)).toBe(true);
        expect(isTaskResultPath("title")).toBe(false);

        contract.resultKeys.push("__guard_mutation__");
        expect(getTaskContract().resultKeys).toEqual(golden.taskContract.resultKeys);
    });

    test("普通类型 video：可见/可写字段面与 videoEditOperation 枚举逐字段一致", () => {
        const entry = goldenType("video");
        expect(getVisibleFields("video")).toEqual(goldenFields(entry, "visible"));
        expect(getEditableFields("video")).toEqual(goldenFields(entry, "editable"));

        const field = goldenField(entry, "metadata.videoEditOperation");
        expect(field.enum).toBeDefined();
        expect(field.enum!.length).toBeGreaterThan(0);
        expect(getFieldEnum("video", "metadata.videoEditOperation")).toEqual(field.enum);
        expect(getFieldSpec("video", "metadata.videoEditOperation")).toEqual(field);
        expect(getVisibleFields("video").some((item) => item.path === field.path)).toBe(true);
        expect(getEditableFields("video").some((item) => item.path === field.path)).toBe(true);

        const copy = getFieldEnum("video", "metadata.videoEditOperation")!;
        copy.push("__guard_mutation__");
        expect(getFieldEnum("video", "metadata.videoEditOperation")).toEqual(field.enum);
    });

    test("variant character：三面访问器按 variant 读取与 golden 一致", () => {
        const entry = goldenType("character", "character");
        expect(entry.variant).toBe("character");
        expect(getManifestType("character", "character")?.variant).toBe("character");
        expect(getVisibleFields("character", "character")).toEqual(goldenFields(entry, "visible"));
        expect(getEditableFields("character", "character")).toEqual(goldenFields(entry, "editable"));

        const field = goldenField(entry, "metadata.locked");
        expect(field.enum).toBeUndefined();
        expect(getFieldSpec("character", "metadata.locked", "character")).toEqual(field);
        expect(getFieldEnum("character", "metadata.locked", "character")).toBeUndefined();
    });

    test("普通类型 config：generationMode/workflowProvider 枚举与 golden 一致", () => {
        const entry = goldenType("config");
        expect(getVisibleFields("config")).toEqual(goldenFields(entry, "visible"));
        expect(getEditableFields("config")).toEqual(goldenFields(entry, "editable"));

        for (const path of ["metadata.generationMode", "metadata.workflowProvider"]) {
            const field = goldenField(entry, path);
            expect(field.enum, path).toBeDefined();
            expect(getFieldEnum("config", path)).toEqual(field.enum);
            expect(getFieldSpec("config", path)).toEqual(field);
        }
    });

    test("script：visibleColumns 字段面与 patchFields 枚举回退口径一致", () => {
        const entry = goldenType("script");
        expect(getVisibleFields("script")).toEqual(goldenFields(entry, "visible"));
        expect(getEditableFields("script")).toEqual(goldenFields(entry, "editable"));

        const field = goldenField(entry, "metadata.storyboard.visibleColumns");
        expect(field.path).toBe("metadata.storyboard.visibleColumns");
        expect(field.enum).toBeUndefined();
        expect(getFieldSpec("script", field.path)).toEqual(field);
        expect(getFieldEnum("script", field.path)).toBeUndefined();

        const patchEnum = entry.patchFields?.visibleColumns?.items?.enum;
        expect(patchEnum).toBeDefined();
        expect(getStoryboardVisibleColumnEnum()).toEqual(patchEnum);
        expect(getVisibleFields("script").some((item) => item.path === field.path)).toBe(true);
        expect(getEditableFields("script").some((item) => item.path === field.path)).toBe(false);
    });
});
