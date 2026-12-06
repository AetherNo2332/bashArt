import { StaleSessionScopeError, createSessionScope, isSameSessionScope, type SessionScope } from "@/lib/session-scope";

const ACTIVE_USER_SCOPE_KEY = "yingce:active-user-scope";
const GUEST_SCOPE = "guest";
let userScopedPersistenceSuppressionDepth = 0;
let sessionGeneration = 0;
let activeSessionScope: SessionScope | null = null;

export function withUserScopedPersistenceSuppressed<T>(operation: () => T) {
    userScopedPersistenceSuppressionDepth += 1;
    try {
        return operation();
    } finally {
        userScopedPersistenceSuppressionDepth -= 1;
    }
}

export function isUserScopedPersistenceSuppressed() {
    return userScopedPersistenceSuppressionDepth > 0;
}

export function getActiveUserScope() {
    if (typeof window === "undefined") return GUEST_SCOPE;
    return window.localStorage.getItem(ACTIVE_USER_SCOPE_KEY) || GUEST_SCOPE;
}

export function setActiveUserScope(userId?: string | null) {
    if (typeof window === "undefined") return;
    window.localStorage.setItem(ACTIVE_USER_SCOPE_KEY, userId || GUEST_SCOPE);
}

/**
 * 会话建立时捕获一次身份快照。generation 只用于内存中的迟到写回判定，
 * 不参与持久化分区：刷新页面后同一账号仍必须能读到上一页的 journal。
 */
export function beginUserSession(userId?: string | null): SessionScope {
    sessionGeneration += 1;
    activeSessionScope = createSessionScope({ userId: userId || GUEST_SCOPE, generation: sessionGeneration });
    return activeSessionScope;
}

export function getActiveSessionScope(): SessionScope | null {
    return activeSessionScope;
}

export function isSessionScopeActive(scope: SessionScope): boolean {
    return activeSessionScope !== null && isSameSessionScope(scope, activeSessionScope);
}

export function assertActiveSessionScope(scope: SessionScope): void {
    if (!isSessionScopeActive(scope)) throw new StaleSessionScopeError();
}

/** 兼容测试/无会话上下文：只有已建立会话时才用 generation 拦截迟到写回。 */
export function assertSessionScopeNotStale(scope: SessionScope): void {
    if (activeSessionScope && !isSameSessionScope(scope, activeSessionScope)) throw new StaleSessionScopeError();
}

export function activeUserPartition(): string {
    return activeSessionScope?.userId || getActiveUserScope();
}

export function scopedStorageKey(name: string, scope = getActiveUserScope()) {
    return `${name}:user:${scope}`;
}

export const scopedLocalStorage = {
    getItem: (name: string) => {
        if (typeof window === "undefined") return null;
        return window.localStorage.getItem(scopedStorageKey(name));
    },
    setItem: (name: string, value: string) => {
        if (typeof window === "undefined") return;
        if (isUserScopedPersistenceSuppressed()) return;
        window.localStorage.setItem(scopedStorageKey(name), value);
    },
    removeItem: (name: string) => {
        if (typeof window === "undefined") return;
        if (isUserScopedPersistenceSuppressed()) return;
        window.localStorage.removeItem(scopedStorageKey(name));
    },
};
