import { describe, expect, test } from "bun:test";
import { canonicalize } from "json-canonicalize";

import { diffCanvasFields, getByPath, setByPath, type CanvasFieldPatch } from "../src/lib/canvas/canvas-field-patch";

// 参考实现：逐行镜像 user-data-sync.ts:1262-1286 的私有 diffCanvasObject（并发热区本批不动）。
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
        const valueEqual = (left: unknown, right: unknown) => canonicalize(left) === canonicalize(right);
        const operationValue = (value: unknown) => (value === undefined ? null : value);
        if (valueEqual(operationValue(oldValue), operationValue(newValue))) continue;
        previous[path] = operationValue(oldValue);
        patch[path] = operationValue(newValue);
    }
    return { patch, previous };
}

function expectSameShape(before: Record<string, unknown>, after: Record<string, unknown>) {
    expect(diffCanvasFields(before, after)).toEqual(referenceDiffCanvasObject(before, after));
}

describe("canvas-field-patch pure functions", () => {
    test("diffCanvasFields matches diffCanvasObject on typical inputs", () => {
        // 嵌套对象：只产出变化叶子的 dotted-path
        expectSameShape({ meta: { a: 1, b: 2 }, title: "T" }, { meta: { a: 1, b: 3 }, title: "T" });
        expectSameShape({ meta: { deep: { x: 1, y: 2 } } }, { meta: { deep: { x: 1, y: 9 } } });

        // 数组当标量：顺序不同即视为变化，不做递归字段 diff
        expectSameShape({ tags: ["a", "b"] }, { tags: ["b", "a"] });
        expectSameShape({ nested: { tags: ["a", "b"] } }, { nested: { tags: ["a", "b", "c"] } });

        // undefined→null：新增/删除字段
        expectSameShape({ a: 1, b: undefined }, { a: 1 });
        expectSameShape({ a: 1 }, { a: 1, b: undefined });
        expectSameShape({ a: undefined }, { a: null });

        // key 乱序但内容相等：canonical 相等跳过
        expectSameShape({ obj: { z: 1, a: 2 } }, { obj: { a: 2, z: 1 } });
        expectSameShape({ arr: [{ z: 1, a: 2 }] }, { arr: [{ a: 2, z: 1 }] });

        // 全等输入：空补丁
        expectSameShape({ a: 1, b: { c: 2 } }, { b: { c: 2 }, a: 1 });
    });

    test("diffCanvasFields concrete dotted-path and undefined→null semantics", () => {
        expect(diffCanvasFields({ meta: { taskUpdatedAt: "t1", count: 7 } }, { meta: { taskUpdatedAt: "t2", count: 7 } })).toEqual({
            patch: { "meta.taskUpdatedAt": "t2" },
            previous: { "meta.taskUpdatedAt": "t1" },
        });
        expect(diffCanvasFields({ a: 1, b: 2 }, { a: 1, b: undefined })).toEqual({
            patch: { b: null },
            previous: { b: 2 },
        });
        expect(diffCanvasFields({ obj: { z: 1, a: 2 } }, { obj: { a: 2, z: 1 } })).toEqual({ patch: {}, previous: {} });
    });

    test("getByPath reads dotted paths without mutation", () => {
        const source = { a: { b: { c: 5 } }, arr: [1, 2] };
        const snapshot = structuredClone(source);
        expect(getByPath(source, "a.b.c")).toBe(5);
        expect(getByPath(source, "arr")).toEqual([1, 2]);
        expect(getByPath(source, "missing.key")).toBeUndefined();
        expect(source).toEqual(snapshot);
    });

    test("setByPath is immutable along the whole path and treats arrays as scalars", () => {
        const nested = { b: { c: 5 }, keep: 1 };
        const source = { a: nested, arr: [1, 2] };
        const result = setByPath(source, "a.b.c", 9);

        expect(result).not.toBe(source);
        expect(result.a).not.toBe(nested);
        expect(result.a.b).not.toBe(nested.b);
        expect(result.a.b.c).toBe(9);
        expect(result.a.keep).toBe(1);
        expect(source.a.b.c).toBe(5);

        const overwritten = setByPath(source, "arr.0", 99);
        expect(overwritten.arr).toEqual({ 0: 99 });
        expect(source.arr).toEqual([1, 2]);
    });
});
