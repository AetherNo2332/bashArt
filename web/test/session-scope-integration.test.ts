import { beforeEach, describe, expect, test } from "bun:test";
import { StaleSessionScopeError } from "../src/lib/session-scope";
import { activeUserPartition, assertActiveSessionScope, assertSessionScopeNotStale, beginUserSession, getActiveSessionScope, isSessionScopeActive } from "../src/lib/user-scope";

describe("用户会话 scope 捕获", () => {
    beforeEach(() => {
        beginUserSession("bootstrap");
    });

    test("切号后旧 scope 立即失效并拒绝迟到写回", () => {
        const oldScope = beginUserSession("user-a");
        const newScope = beginUserSession("user-b");

        expect(isSessionScopeActive(oldScope)).toBe(false);
        expect(isSessionScopeActive(newScope)).toBe(true);
        expect(() => assertActiveSessionScope(oldScope)).toThrow(StaleSessionScopeError);
        expect(() => assertSessionScopeNotStale(oldScope)).toThrow(StaleSessionScopeError);
        expect(() => assertActiveSessionScope(newScope)).not.toThrow();
    });

    test("同账号重新建立会话也不复用旧 generation", () => {
        const first = beginUserSession("user-a");
        const second = beginUserSession("user-a");

        expect(first.generation).not.toBe(second.generation);
        expect(isSessionScopeActive(first)).toBe(false);
        expect(isSessionScopeActive(second)).toBe(true);
    });

    test("持久化分区始终使用当前 userId，而不是 generation", () => {
        const scope = beginUserSession("user-a");

        expect(scope.userId).toBe("user-a");
        expect(activeUserPartition()).toBe("user-a");
        expect(getActiveSessionScope()).toBe(scope);
    });

    test("空账号按 guest 分区捕获，不能生成空 scope", () => {
        const scope = beginUserSession("");

        expect(scope.userId).toBe("guest");
        expect(activeUserPartition()).toBe("guest");
    });
});
