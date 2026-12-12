import { describe, expect, test } from "bun:test";
import { canonicalize } from "json-canonicalize";

import { diffCanvasFields, type CanvasFieldPatch } from "@/lib/canvas/canvas-field-patch";

// 迁移前 user-data-sync.ts 私有 diffCanvasObject 的测试内对照实现。
// 保留在测试侧用于语义零变化断言，src 不再保留副本。
function referenceDiffCanvasObject(before: Record<string, unknown>, after: Record<string, unknown>, prefix = ""): CanvasFieldPatch {
    const patch: Record<string, unknown> = {};
    const previous: Record<string, unknown> = {};
    const keys = [...new Set([...Object.keys(before), ...Object.keys(after)])].sort();
    for (const key of keys) {
        const path = prefix ? `${prefix}.${key}` : key;
        const hasBefore = Object.prototype.hasOwnProperty.call(before, key);
        const hasAfter = Object.prototype.hasOwnProperty.call(after, key);
        const oldValue = before[key];
        const newValue = after[key];
        if (oldValue === undefined && newValue === undefined) continue;
        if (hasBefore && hasAfter && oldValue && newValue && typeof oldValue === "object" && typeof newValue === "object" && !Array.isArray(oldValue) && !Array.isArray(newValue)) {
            const nested = referenceDiffCanvasObject(oldValue as Record<string, unknown>, newValue as Record<string, unknown>, path);
            Object.assign(patch, nested.patch);
            Object.assign(previous, nested.previous);
            continue;
        }
        const operationValue = (value: unknown) => (value === undefined ? null : value);
        if (canonicalize(operationValue(oldValue)) === canonicalize(operationValue(newValue))) continue;
        previous[path] = operationValue(oldValue);
        patch[path] = operationValue(newValue);
    }
    return { patch, previous };
}

function expectConverged(before: Record<string, unknown>, after: Record<string, unknown>, expected: CanvasFieldPatch) {
    const actual = diffCanvasFields(before, after);
    expect(actual).toEqual(referenceDiffCanvasObject(before, after));
    expect(actual).toEqual(expected);
}

describe("上行字段 diff 收敛到 canvas-field-patch", () => {
    test("嵌套对象只产出变化叶子的 dotted-path", () => {
        expectConverged({ meta: { taskUpdatedAt: "t1", count: 7 }, title: "T" }, { meta: { taskUpdatedAt: "t2", count: 7 }, title: "T" }, {
            patch: { "meta.taskUpdatedAt": "t2" },
            previous: { "meta.taskUpdatedAt": "t1" },
        });
        expectConverged({ meta: { deep: { x: 1, y: 2 } } }, { meta: { deep: { x: 1, y: 9 } } }, {
            patch: { "meta.deep.y": 9 },
            previous: { "meta.deep.y": 2 },
        });
    });

    test("数组当标量，不做递归字段 diff", () => {
        expectConverged({ tags: ["a", "b"] }, { tags: ["b", "a"] }, {
            patch: { tags: ["b", "a"] },
            previous: { tags: ["a", "b"] },
        });
        expectConverged({ nested: { tags: [{ z: 1, a: 2 }] } }, { nested: { tags: [{ a: 2, z: 1 }] } }, { patch: {}, previous: {} });
    });

    test("undefined 与 null 语义、字段新增与删除", () => {
        expectConverged({ a: 1, b: 2 }, { a: 1, b: undefined }, { patch: { b: null }, previous: { b: 2 } });
        expectConverged({ a: 1 }, { a: 1, b: 5 }, { patch: { b: 5 }, previous: { b: null } });
        expectConverged({ a: undefined }, { a: null }, { patch: {}, previous: {} });
        expectConverged({ meta: { a: 1, b: 2 } }, { meta: { a: 1 } }, { patch: { "meta.b": null }, previous: { "meta.b": 2 } });
    });

    test("key 乱序但 canonical 相等时跳过，并保留 key 排序后的输出顺序", () => {
        expectConverged({ obj: { z: 1, a: 2 } }, { obj: { a: 2, z: 1 } }, { patch: {}, previous: {} });
        expectConverged({ z: 1, a: 1 }, { a: 2, z: 2 }, { patch: { a: 2, z: 2 }, previous: { a: 1, z: 1 } });
        expect(Object.keys(diffCanvasFields({ z: 1, a: 1 }, { a: 2, z: 2 }).patch)).toEqual(["a", "z"]);
    });
});
