import { describe, expect, test } from "bun:test";

import { canonicalCommerceSubmissionSignature, parseCommerceEditReceipt, resolveCommerceTaskIdempotencyKey } from "../src/pages/ecommerce/workflow";

function memoryStorage(initial: Record<string, string> = {}) {
    const map = new Map(Object.entries(initial));
    return {
        getItem: (key: string) => map.get(key) ?? null,
        setItem: (key: string, value: string) => {
            map.set(key, value);
        },
        dump: () => Object.fromEntries(map.entries()),
    };
}

describe("ecommerce task idempotency signature", () => {
    const basePayload = {
        ecommerceProjectId: "proj-1",
        kind: "image" as const,
        prompt: "same product prompt",
        model: "model-a",
        logicalModelId: "logical-a",
        parameters: { size: "3:4", imageResolution: "2k", quality: "high", count: 1 },
        references: [{ resourceId: "res-1", kind: "image" as const, role: "reference" as const }],
    };

    test("reuses stored idempotencyKey when full submission signature matches (regardless of parameter key order)", () => {
        const storage = memoryStorage();
        let seq = 0;
        const first = resolveCommerceTaskIdempotencyKey(storage, "op-1", basePayload, () => `uuid-${++seq}`);
        expect(first).toBe("ecommerce:uuid-1");

        const reorderedParamsPayload = {
            ...basePayload,
            parameters: { count: 1, quality: "high", imageResolution: "2k", size: "3:4" },
        };
        const second = resolveCommerceTaskIdempotencyKey(storage, "op-1", reorderedParamsPayload, () => `uuid-${++seq}`);
        expect(second).toBe(first);
        expect(canonicalCommerceSubmissionSignature(basePayload)).toBe(canonicalCommerceSubmissionSignature(reorderedParamsPayload));
    });

    test("rotates idempotencyKey when model, parameters, or references change even with identical prompt", () => {
        const storage = memoryStorage();
        let seq = 0;
        const first = resolveCommerceTaskIdempotencyKey(storage, "op-1", basePayload, () => `uuid-${++seq}`);

        const changedModel = resolveCommerceTaskIdempotencyKey(storage, "op-1", { ...basePayload, model: "model-b" }, () => `uuid-${++seq}`);
        expect(changedModel).toBe("ecommerce:uuid-2");
        expect(changedModel).not.toBe(first);

        const changedParams = resolveCommerceTaskIdempotencyKey(storage, "op-1", { ...basePayload, parameters: { ...basePayload.parameters, imageResolution: "4k" } }, () => `uuid-${++seq}`);
        expect(changedParams).toBe("ecommerce:uuid-3");

        const changedRefs = resolveCommerceTaskIdempotencyKey(storage, "op-1", { ...basePayload, references: [{ resourceId: "res-2", kind: "image", role: "reference" }] }, () => `uuid-${++seq}`);
        expect(changedRefs).toBe("ecommerce:uuid-4");
    });

    test("safely recovers from corrupted JSON or legacy prompt-only storage values", () => {
        let seq = 0;
        const corrupted = memoryStorage({ "op-1": "{not-valid-json" });
        const fromCorrupted = resolveCommerceTaskIdempotencyKey(corrupted, "op-1", basePayload, () => `uuid-${++seq}`);
        expect(fromCorrupted).toBe("ecommerce:uuid-1");

        const legacyPromptOnly = memoryStorage({ "op-1": JSON.stringify({ key: "ecommerce:old", prompt: basePayload.prompt }) });
        const fromLegacy = resolveCommerceTaskIdempotencyKey(legacyPromptOnly, "op-1", basePayload, () => `uuid-${++seq}`);
        expect(fromLegacy).toBe("ecommerce:uuid-2");

        const nonObject = memoryStorage({ "op-1": "[]" });
        const fromArray = resolveCommerceTaskIdempotencyKey(nonObject, "op-1", basePayload, () => `uuid-${++seq}`);
        expect(fromArray).toBe("ecommerce:uuid-3");
    });

    test("safely parses ecommerce edit receipts and ignores malformed storage", () => {
        expect(parseCommerceEditReceipt(null)).toBeNull();
        expect(parseCommerceEditReceipt("{bad-json")).toBeNull();
        expect(parseCommerceEditReceipt("[]")).toBeNull();
        expect(parseCommerceEditReceipt(JSON.stringify({ projectId: "p1" }))).toBeNull();
        expect(parseCommerceEditReceipt(JSON.stringify({ projectId: "p1", signature: "sig-1", idempotencyKey: "k1", taskId: "t1", submitting: true }))).toEqual({
            projectId: "p1",
            signature: "sig-1",
            idempotencyKey: "k1",
            taskId: "t1",
            submitting: true,
        });
    });
});
