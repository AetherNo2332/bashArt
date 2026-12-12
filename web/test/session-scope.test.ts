import { describe, expect, test } from "bun:test";
import {
    StaleSessionScopeError,
    SessionScopeValidationError,
    assertSessionScopeCurrent,
    createSessionScope,
    isSameSessionScope,
    isSessionScopeCurrent,
    sessionScopeJournalKey,
    sessionScopeLockName,
    sessionScopePairingKey,
    sessionScopeStorageKey,
    validateSessionScope,
    type SessionScope,
} from "../src/lib/session-scope";

function derivedKeys(scope: SessionScope) {
    return {
        lock: sessionScopeLockName(scope),
        storage: sessionScopeStorageKey(scope, "canvas-store"),
        journal: sessionScopeJournalKey(scope),
        checkpoint: sessionScopePairingKey(scope, "checkpoint"),
        baselines: sessionScopePairingKey(scope, "baselines"),
    };
}

describe("SessionScope 创建与校验", () => {
    test("创建后不可变，空 userId 拒绝", () => {
        const scope = createSessionScope({ userId: "user-a", generation: 1 });

        expect(scope).toEqual({ userId: "user-a", generation: 1 });
        expect(Object.isFrozen(scope)).toBe(true);
        expect(() => createSessionScope({ userId: "", generation: 1 })).toThrow(SessionScopeValidationError);
        expect(() => createSessionScope({ userId: "   ", generation: 1 })).toThrow(SessionScopeValidationError);
    });

    test("非法 generation 与畸形输入拒绝", () => {
        for (const generation of [0, -1, 1.5, Number.NaN, Number.POSITIVE_INFINITY, Number.MAX_SAFE_INTEGER + 1]) {
            expect(() => createSessionScope({ userId: "user-a", generation })).toThrow(SessionScopeValidationError);
        }
        for (const value of [null, undefined, {}, { userId: "user-a" }, { generation: 1 }, { userId: "user-a", generation: "1" }]) {
            expect(() => validateSessionScope(value)).toThrow(SessionScopeValidationError);
        }
    });

    test("校验返回冻结的规范快照", () => {
        const scope = validateSessionScope({ userId: "user-a", generation: 2, ignored: true });

        expect(scope).toEqual({ userId: "user-a", generation: 2 });
        expect(Object.isFrozen(scope)).toBe(true);
    });
});

describe("SessionScope 比较与失效", () => {
    test("同账号不同 generation 不相等", () => {
        const first = createSessionScope({ userId: "user-a", generation: 7 });
        const second = createSessionScope({ userId: "user-a", generation: 8 });
        const otherUser = createSessionScope({ userId: "user-b", generation: 7 });

        expect(isSameSessionScope(first, createSessionScope({ userId: "user-a", generation: 7 }))).toBe(true);
        expect(isSameSessionScope(first, second)).toBe(false);
        expect(isSameSessionScope(first, otherUser)).toBe(false);
    });

    test("切号后旧 scope 失效并拒绝写回", () => {
        const captured = createSessionScope({ userId: "user-a", generation: 7 });
        const switchedUser = createSessionScope({ userId: "user-b", generation: 8 });
        const reauthenticated = createSessionScope({ userId: "user-a", generation: 8 });

        expect(isSessionScopeCurrent(captured, switchedUser)).toBe(false);
        expect(isSessionScopeCurrent(captured, reauthenticated)).toBe(false);
        expect(() => assertSessionScopeCurrent(captured, switchedUser)).toThrow(StaleSessionScopeError);
        expect(() => assertSessionScopeCurrent(captured, reauthenticated)).toThrow(StaleSessionScopeError);
        expect(() => assertSessionScopeCurrent(captured, createSessionScope({ userId: "user-a", generation: 7 }))).not.toThrow();
    });
});

describe("SessionScope 派生键", () => {
    test("同类派生稳定并可直接用于同步层", () => {
        const scope = createSessionScope({ userId: "user-a", generation: 7 });

        expect(derivedKeys(scope)).toEqual(derivedKeys(createSessionScope({ userId: "user-a", generation: 7 })));
        expect(sessionScopeLockName(scope)).toBe("yingce:session:user-a:generation:7:lock:user-data-sync");
        expect(sessionScopeLockName(scope, "canvas-pairing")).toBe("yingce:session:user-a:generation:7:lock:canvas-pairing");
        expect(sessionScopeStorageKey(scope, "canvas-store")).toBe("yingce:session:user-a:generation:7:storage:canvas-store");
        expect(sessionScopeJournalKey(scope)).toBe("yingce:session:user-a:generation:7:journal:canvas-mutation-journal");
        expect(sessionScopePairingKey(scope, "checkpoint")).toBe("yingce:session:user-a:generation:7:pairing:checkpoint");
        expect(sessionScopePairingKey(scope, "baselines")).toBe("yingce:session:user-a:generation:7:pairing:baselines");
        expect(sessionScopePairingKey(scope, "checkpoint")).not.toBe(sessionScopePairingKey(scope, "baselines"));
    });

    test("用户或 generation 变化时全部派生键隔离", () => {
        const first = createSessionScope({ userId: "user-a", generation: 7 });
        const otherUser = createSessionScope({ userId: "user-b", generation: 7 });
        const nextGeneration = createSessionScope({ userId: "user-a", generation: 8 });
        const firstKeys = derivedKeys(first);
        const otherUserKeys = derivedKeys(otherUser);
        const nextGenerationKeys = derivedKeys(nextGeneration);
        const kinds = ["lock", "storage", "journal", "checkpoint", "baselines"] as const;

        for (const kind of kinds) {
            expect(otherUserKeys[kind]).not.toBe(firstKeys[kind]);
            expect(nextGenerationKeys[kind]).not.toBe(firstKeys[kind]);
        }
    });

    test("userId 中的分隔符被编码，不能伪造 scope 段", () => {
        const scope = createSessionScope({ userId: "team:user/a", generation: 2 });

        expect(derivedKeys(scope).lock).toBe("yingce:session:team%3Auser%2Fa:generation:2:lock:user-data-sync");
    });
});
