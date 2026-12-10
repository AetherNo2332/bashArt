import { canonicalize } from "json-canonicalize";

// 上行字段补丁：单一事实源，镜像后端 commands.CanvasOperation.Patch/Before
// 与前端 user-data-sync.ts:1262 diffCanvasObject 的 {patch,previous} 形态。
// 迁移登记：user-data-sync.ts:1262 diffCanvasObject 为后续迁移项（并发热区本批不动），
// 迁移时删除其本地实现改 import 本模块。
// 本模块零副作用：只依赖 json-canonicalize 与纯函数，不 import services/react/store。

/** 上行字段补丁：patch/previous 均为 dotted-path 字段集合（镜像 CanvasOperation.Patch/Before）。 */
export type CanvasFieldPatch = {
    patch: Record<string, unknown>;
    previous: Record<string, unknown>;
};

function canvasOperationValue(value: unknown) {
    return value === undefined ? null : value;
}

function canvasOperationValueEqual(left: unknown, right: unknown) {
    return canonicalize(left) === canonicalize(right);
}

/**
 * 与 user-data-sync.ts:1262 diffCanvasObject 语义完全一致：递归对象、数组当标量、
 * key 排序、undefined→null、canonical 相等跳过。
 * canonical 一律用 json-canonicalize 包，与上行链路同源。
 */
export function diffCanvasFields(before: Record<string, unknown>, after: Record<string, unknown>, prefix = ""): CanvasFieldPatch {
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
            const nested = diffCanvasFields(oldValue as Record<string, unknown>, newValue as Record<string, unknown>, path);
            Object.assign(patch, nested.patch);
            Object.assign(previous, nested.previous);
            continue;
        }
        // undefined 在对象 JSON 中会被丢弃，导致 before 或 patch 为空。
        // 服务端用 null 表示不存在/删除；缺省字段与 undefined 之间不需要发送修改。
        if (canvasOperationValueEqual(canvasOperationValue(oldValue), canvasOperationValue(newValue))) continue;
        previous[path] = canvasOperationValue(oldValue);
        patch[path] = canvasOperationValue(newValue);
    }
    return { patch, previous };
}

/** 按 dotted-path 读取；不可变，不修改 source。 */
export function getByPath(source: Record<string, unknown>, path: string): unknown {
    return path.split(".").reduce<unknown>((value, key) => (value && typeof value === "object" ? (value as Record<string, unknown>)[key] : undefined), source);
}

/** 按 dotted-path 不可变写入；沿途浅拷贝对象节点，数组当标量整体替换。 */
export function setByPath<T extends Record<string, unknown>>(source: T, path: string, value: unknown): T {
    const keys = path.split(".");
    const root: Record<string, unknown> = { ...source };
    let cursor = root;
    for (let index = 0; index < keys.length - 1; index += 1) {
        const key = keys[index];
        const current = cursor[key];
        cursor[key] = current && typeof current === "object" && !Array.isArray(current) ? { ...current } : {};
        cursor = cursor[key] as Record<string, unknown>;
    }
    cursor[keys[keys.length - 1]] = value;
    return root as T;
}
