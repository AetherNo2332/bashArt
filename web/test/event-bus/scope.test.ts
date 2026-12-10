import { describe, expect, test } from "bun:test";
import { createEpochGuard, isSameScope, scopeKey } from "@/lib/event-bus/scope";

describe("event-bus scopeKey", () => {
    test("字段含分隔符或空值时仍无碰撞", () => {
        const scopes = [
            { user: "a", domain: "b", id: "c", epoch: "d" },
            { user: "a:b", domain: "c", id: "d" },
            { user: "a", domain: "b:c", id: "d" },
            { user: "a", domain: "b", id: "c:d" },
            { user: "a", domain: "b", id: "c", epoch: "" },
            { user: "a", domain: "b", id: "", epoch: "d" },
            { user: "a", domain: "b", id: "", epoch: "" },
            { user: "a", domain: "b" },
            { user: '["a","b","c","d"]', domain: "" },
        ];
        const keys = scopes.map(scopeKey);
        expect(new Set(keys).size).toBe(scopes.length - 1);
        expect(scopeKey(scopes[7])).toBe(scopeKey(scopes[6]));
    });

    test("同一 scope 稳定生成相同 key", () => {
        const scope = { user: "user-1", domain: "canvas", id: "canvas-9", epoch: "2" };
        expect(scopeKey(scope)).toBe(scopeKey({ ...scope }));
        expect(scopeKey(scope)).toBe('["user-1","canvas","canvas-9","2"]');
    });
});

describe("event-bus isSameScope", () => {
    test("比较全部四个字段", () => {
        const base = { user: "u", domain: "task", id: "t1", epoch: "e1" };
        expect(isSameScope(base, { ...base })).toBe(true);
        expect(isSameScope(base, { ...base, user: "v" })).toBe(false);
        expect(isSameScope(base, { ...base, domain: "agent" })).toBe(false);
        expect(isSameScope(base, { ...base, id: "t2" })).toBe(false);
        expect(isSameScope(base, { ...base, epoch: "e2" })).toBe(false);
    });

    test("undefined 与空字符串等价", () => {
        expect(isSameScope({ user: "u", domain: "d" }, { user: "u", domain: "d", id: "", epoch: "" })).toBe(true);
        expect(isSameScope({ user: "u", domain: "d", id: "x" }, { user: "u", domain: "d", id: "x" })).toBe(true);
    });
});

describe("event-bus EpochGuard", () => {
    test("rotate 后旧代次回调不再触发", () => {
        const guard = createEpochGuard();
        const calls: string[] = [];
        const oldHandler = guard.wrap((value: string) => calls.push(value));

        expect(guard.current()).toBe(0);
        oldHandler("first");
        expect(guard.rotate()).toBe(1);
        expect(guard.current()).toBe(1);
        expect(guard.isCurrent(0)).toBe(false);
        expect(guard.isCurrent(1)).toBe(true);
        oldHandler("stale");

        const freshHandler = guard.wrap((value: string) => calls.push(value));
        freshHandler("fresh");
        expect(guard.rotate()).toBe(2);
        freshHandler("stale-again");

        expect(calls).toEqual(["first", "fresh"]);
    });
});
