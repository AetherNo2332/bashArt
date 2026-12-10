import { describe, expect, test } from "bun:test";
import { compareCursor, cursorFromEnvelope, isAfterCursor, mergeCursorMax, normalizeCursor } from "@/lib/event-bus/cursor";
import type { EventEnvelope } from "@/lib/event-bus/contracts";

function envelope(seq: number, revision?: number, eventId = `event-${seq}`): EventEnvelope {
    return { eventId, type: "delta", scope: { user: "u", domain: "task" }, seq, ...(revision !== undefined ? { revision } : {}), payload: null };
}

describe("event-bus cursor normalize", () => {
    test("缺失或非法输入归一化为 0，不抛异常", () => {
        expect(normalizeCursor()).toEqual({ seq: 0 });
        expect(normalizeCursor(null)).toEqual({ seq: 0 });
        expect(normalizeCursor({ seq: -1, revision: -2 })).toEqual({ seq: 0 });
        expect(normalizeCursor({ seq: 1.5 })).toEqual({ seq: 0 });
        expect(normalizeCursor({ seq: Number.NaN, revision: Number.POSITIVE_INFINITY })).toEqual({ seq: 0 });
        expect(normalizeCursor({ seq: Number.MAX_SAFE_INTEGER + 1 })).toEqual({ seq: 0 });
        expect(normalizeCursor({ seq: "9" as unknown as number })).toEqual({ seq: 0 });
    });

    test("保留合法 revision 与非空 eventId", () => {
        expect(normalizeCursor({ seq: 4, revision: 0, eventId: "e-4" })).toEqual({ seq: 4, revision: 0, eventId: "e-4" });
        expect(normalizeCursor({ seq: 4, revision: -1, eventId: "" })).toEqual({ seq: 4 });
    });
});

describe("event-bus cursor compare", () => {
    test("先比较 seq，再比较 revision", () => {
        expect(compareCursor({ seq: 2 }, { seq: 1 })).toBeGreaterThan(0);
        expect(compareCursor({ seq: 1 }, { seq: 2 })).toBeLessThan(0);
        expect(compareCursor({ seq: 2 }, { seq: 2 })).toBe(0);
        expect(compareCursor({ seq: 2, revision: 1 }, { seq: 2, revision: 2 })).toBeLessThan(0);
        expect(compareCursor({ seq: 2, revision: 3 }, { seq: 2, revision: 2 })).toBeGreaterThan(0);
        expect(compareCursor({ seq: 2 }, { seq: 2, revision: 1 })).toBeLessThan(0);
    });

    test("eventId 不参与新旧判断", () => {
        expect(compareCursor({ seq: 3, eventId: "a" }, { seq: 3, eventId: "b" })).toBe(0);
    });
});

describe("event-bus cursor merge", () => {
    test("取较新者并保留其 eventId", () => {
        expect(mergeCursorMax({ seq: 4, eventId: "old" }, { seq: 5, revision: 1, eventId: "new" })).toEqual({ seq: 5, revision: 1, eventId: "new" });
        expect(mergeCursorMax({ seq: 5, eventId: "a" }, { seq: 5, eventId: "b" })).toEqual({ seq: 5, eventId: "a" });
        expect(mergeCursorMax({ seq: 5, revision: 2, eventId: "a" }, { seq: 5, revision: 2, eventId: "b" })).toEqual({ seq: 5, revision: 2, eventId: "a" });
    });

    test("较旧的参数不会覆盖较新的游标", () => {
        const current = { seq: 9, revision: 3, eventId: "latest" };
        expect(mergeCursorMax(current, { seq: 8, revision: 99, eventId: "older" })).toEqual(current);
    });
});

describe("event-bus cursor from envelope", () => {
    test("提取 seq、revision 与去重 eventId", () => {
        expect(cursorFromEnvelope(envelope(7, 2, "evt-7"))).toEqual({ seq: 7, revision: 2, eventId: "evt-7" });
        expect(cursorFromEnvelope(envelope(7))).toEqual({ seq: 7, eventId: "event-7" });
        expect(cursorFromEnvelope({ ...envelope(7), seq: -5 })).toEqual({ eventId: "event-7", seq: 0 });
    });

    test("isAfterCursor 只接受严格更新的信封", () => {
        expect(isAfterCursor(envelope(5), { seq: 4 })).toBe(true);
        expect(isAfterCursor(envelope(5), { seq: 5 })).toBe(false);
        expect(isAfterCursor(envelope(5, 1), { seq: 5, revision: 0 })).toBe(true);
        expect(isAfterCursor(envelope(5, 1), { seq: 5, revision: 2 })).toBe(false);
        expect(isAfterCursor(envelope(4), { seq: 5 })).toBe(false);
    });
});
