// P2：前端水位 DTO 单一来源与扁平键形状守卫。
import { expect, test } from "bun:test";
import type {
    CanvasEventDto,
    CanvasEventResetDto,
    CanvasEventWatermarkDto,
    CanvasEventPageDto,
    CanvasWatermarkDto,
} from "../src/services/api/canvas-events";
import type { CanvasProject } from "../src/stores/canvas/use-canvas-store";

test("canvas event DTO 水位扁平、复用单一类型且字段名不漂移", () => {
    const eventWatermark: CanvasEventWatermarkDto = { eventSeq: 3, documentEpoch: "epoch", revision: 2 };
    const canvasWatermark: CanvasWatermarkDto = { canvasId: "canvas", documentEpoch: "epoch", revision: 2, eventSeq: 3 };
    const event: CanvasEventDto = {
        ...eventWatermark,
        operationId: "op",
        changes: { entities: [] },
        occurredAt: "2026-01-01T00:00:00.000Z",
    };
    const reset: CanvasEventResetDto = { ...canvasWatermark, document: {} as unknown as CanvasProject };
    const page: CanvasEventPageDto = {
        ...canvasWatermark,
        events: [event],
        nextCursor: null,
        catchUpState: "contiguous",
        reset,
    };

    expect(Object.keys(eventWatermark)).toEqual(["eventSeq", "documentEpoch", "revision"]);
    expect(Object.keys(canvasWatermark)).toEqual(["canvasId", "documentEpoch", "revision", "eventSeq"]);
    expect(Object.keys(event)).toEqual(["eventSeq", "documentEpoch", "revision", "operationId", "changes", "occurredAt"]);
    expect(Object.keys(reset)).toEqual(["canvasId", "documentEpoch", "revision", "eventSeq", "document"]);
    expect(Object.keys(page)).toEqual([
        "canvasId", "documentEpoch", "revision", "eventSeq", "events", "nextCursor", "catchUpState", "reset",
    ]);
});
