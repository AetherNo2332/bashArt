import { describe, expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import type { CanvasEventDto } from "@/services/api/canvas-events";
import type { applyRemoteCanvasOperations } from "@/services/api/user-data";
import type { submitCanvasMutationBatches } from "@/services/canvas-mutation-batches";

// 写响应 receipt 只复用事件公共 DTO（设计 §2.2 4-5）。下面类型断言在 tsc 下逐字校验；
// bun test 会擦除类型，故另配运行期源码结构断言，防止 CI 上出现"本地镜像字段表"漂移。
type Assert<T extends true> = T;
type IsEqual<A, B> = (<T>() => T extends A ? 1 : 2) extends <T>() => T extends B ? 1 : 2 ? true : false;

type WriteResponse = Awaited<ReturnType<typeof applyRemoteCanvasOperations>>;
type Receipt = NonNullable<WriteResponse["receipt"]>;
type BatchSend = Parameters<typeof submitCanvasMutationBatches>[1]["send"];
type BatchReceipt = NonNullable<Awaited<ReturnType<BatchSend>>["receipt"]>;

type AssertReceiptIsSharedDto = Assert<IsEqual<Receipt, CanvasEventDto>>;
type AssertBatchReceiptIsSharedDto = Assert<IsEqual<BatchReceipt, CanvasEventDto>>;

// §2.1：eventSeq/documentEpoch/revision/operationId/changes/occurredAt 必含，actorKind 可选；
// reset 在共享 DTO 中仍为可选（写路径不产出，后端 omitempty），不是写侧自带字段。
type DesignRequiredKeys = "eventSeq" | "documentEpoch" | "revision" | "operationId" | "changes" | "occurredAt";
type ForbiddenKeys = "protocolVersion" | "canvasId" | "clientId" | "actorId" | "entityVersions" | "entityGenerations" | "inverse";
type AssertRequiredKeys = Assert<DesignRequiredKeys extends keyof Receipt ? true : false>;
type AssertActorKindOptional = Assert<undefined extends Receipt["actorKind"] ? true : false>;
type AssertResetOptional = Assert<undefined extends Receipt["reset"] ? true : false>;
type AssertOccurredAtString = Assert<IsEqual<Receipt["occurredAt"], string>>;
type AssertNoForbiddenKeys = Assert<Extract<keyof Receipt, ForbiddenKeys> extends never ? true : false>;

const readSrc = (relativePath: string) => readFileSync(join(import.meta.dir, "..", relativePath), "utf8");
const forbiddenFields = ["protocolVersion", "canvasId", "clientId", "actorId", "entityVersions", "entityGenerations", "inverse"] as const;
const dtoFields = ["eventSeq", "documentEpoch", "revision", "operationId", "actorKind", "changes", "reset", "occurredAt"] as const;
const mirrorFieldPattern = /\b(eventSeq|documentEpoch|occurredAt|actorKind|protocolVersion|clientId|actorId|entityVersions|entityGenerations|inverse|reset|changes)\b/;

function sliceBetween(text: string, startMarker: string, endMarker: string) {
    const start = text.indexOf(startMarker);
    expect(start).toBeGreaterThanOrEqual(0);
    const end = text.indexOf(endMarker, start + startMarker.length);
    expect(end).toBeGreaterThan(start);
    return text.slice(start, end);
}

describe("写响应 receipt DTO 口径（S2 / 设计 §2.1、§2.2 4-5）", () => {
    const userDataSrc = readSrc("src/services/api/user-data.ts");
    const batchesSrc = readSrc("src/services/canvas-mutation-batches.ts");
    const eventsSrc = readSrc("src/services/api/canvas-events.ts");

    test("共享 CanvasEventDto 仅含 §2.1 字段；reset 可选，禁用字段不出域", () => {
        const dtoBlock = sliceBetween(eventsSrc, "export type CanvasEventDto = {", "\n};");
        const keys = [...dtoBlock.matchAll(/^\s{4}(\w+)\??:/gm)].map((match) => match[1]);
        expect(keys).toEqual([...dtoFields]);
        for (const key of ["eventSeq", "documentEpoch", "revision", "operationId", "changes", "occurredAt"] as const) {
            expect(dtoBlock).toMatch(new RegExp(`^\\s{4}${key}:`, "m"));
        }
        for (const key of ["actorKind", "reset"] as const) {
            expect(dtoBlock).toMatch(new RegExp(`^\\s{4}${key}\\?:`, "m"));
        }
        for (const field of forbiddenFields) expect(dtoBlock).not.toContain(field);
    });

    test("user-data 从 canvas-events 引入 receipt 类型，不复制字段表", () => {
        expect(userDataSrc).toMatch(/import type\s*\{\s*CanvasEventDto\s*\}\s*from\s*"@\/services\/api\/canvas-events"/);
        const applyFn = sliceBetween(userDataSrc, "export function applyRemoteCanvasOperations", "export function deleteRemoteCanvasProject");
        expect(applyFn).toContain("receipt?: CanvasEventDto");
        const patchGeneric = sliceBetween(applyFn, "http.patch<", ">(");
        for (const field of forbiddenFields) expect(patchGeneric).not.toContain(field);
        expect(patchGeneric).not.toMatch(mirrorFieldPattern);
        expect(userDataSrc).not.toMatch(/\b(type|interface)\s+CanvasWriteReceipt\b/);
        expect(userDataSrc).not.toMatch(/\b(type|interface)\s+CanvasEventDto\b/);
        expect(userDataSrc).not.toMatch(mirrorFieldPattern);
    });

    test("batch MutationResponse 只透传 receipt，不改变分片/基线纪律", () => {
        expect(batchesSrc).toMatch(/import type\s*\{[^}]*\bCanvasEventDto\b[^}]*\}\s*from\s*"@\/services\/api\/canvas-events"/);
        const response = sliceBetween(batchesSrc, "type MutationResponse =", "\n\n").trim();
        expect(response).toContain("receipt?: CanvasEventDto");
        expect((response.match(/;/g) ?? []).length).toBe(3); // project / mutationId / receipt 三段 + 结尾分号
        expect(response).not.toMatch(mirrorFieldPattern);
        expect(batchesSrc).toContain("const batchLimit = 500");
        expect(batchesSrc).toContain("baseRevision: response.project.revision");
        expect(batchesSrc).toContain("await deps.persist()");
    });
});
