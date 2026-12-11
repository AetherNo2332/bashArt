import assert from "node:assert/strict";
import test from "node:test";

import * as baseCursor from "../event-bus/cursor";
import * as syncCursor from "./cursor";

test("event-sync cursor 直接复用 event-bus 基座，不重写语义", () => {
    for (const name of ["compareCursor", "cursorFromEnvelope", "mergeCursorMax", "normalizeCursor", "isAfterCursor"] as const) {
        assert.equal(syncCursor[name], baseCursor[name], `${name} 必须是同一个函数引用`);
    }
});

test("位点比较 seq 优先、revision 次之，非法输入归零", () => {
    assert.ok(syncCursor.compareCursor({ seq: 4 }, { seq: 9 }) < 0);
    assert.ok(syncCursor.compareCursor({ seq: 9, revision: 1 }, { seq: 9, revision: 2 }) < 0);
    assert.equal(syncCursor.compareCursor({ seq: 9 }, { seq: 9 }), 0);
    assert.deepEqual(syncCursor.normalizeCursor({ seq: Number.NaN }), { seq: 0 });
    assert.deepEqual(syncCursor.normalizeCursor(null), { seq: 0 });
});

test("mergeCursorMax 永不倒退", () => {
    const a = { seq: 4, revision: 2 };
    const b = { seq: 4 };
    assert.deepEqual(syncCursor.mergeCursorMax(a, b), a);
    assert.deepEqual(syncCursor.mergeCursorMax(b, a), a);
    assert.deepEqual(syncCursor.mergeCursorMax({ seq: 1 }, { seq: 9 }), { seq: 9 });
});

test("cursorFromEnvelope 取 envelope 的 seq/revision/eventId", () => {
    const cursor = syncCursor.cursorFromEnvelope({
        eventId: "evt-1",
        type: "delta",
        scope: { user: "u", domain: "d" },
        seq: 7,
        revision: 3,
        payload: null,
    });
    assert.deepEqual(cursor, { seq: 7, revision: 3, eventId: "evt-1" });
});
