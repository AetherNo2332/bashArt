/**
 * 前端会话隔离的唯一身份快照。
 *
 * 消费者必须在会话建立时捕获一次 SessionScope，并把它随异步任务一起传递。
 * 异步回调、锁内任务和持久化写回只能使用这份快照，不得调用
 * getActiveUserScope、读取用户 store 或重新读取 localStorage 来获取“当前账号”。
 *
 * 写回前必须把已捕获的 scope 与显式捕获的 activeScope 交给
 * assertSessionScopeCurrent；不一致时直接抛错并中止，旧 scope 写入不得降级为成功。
 * 所有派生键都包含编码后的 userId 和 generation，同一账号重新登录也会隔离。
 */

const SESSION_SCOPE_PREFIX = "yingce:session";
const DEFAULT_SYNC_LOCK_PURPOSE = "user-data-sync";
const DEFAULT_CANVAS_MUTATION_JOURNAL = "canvas-mutation-journal";

export interface SessionScope {
    readonly userId: string;
    readonly generation: number;
}

export type SessionPairingKeyKind = "checkpoint" | "baselines";

export class SessionScopeValidationError extends Error {
    constructor(message: string) {
        super(message);
        this.name = "SessionScopeValidationError";
    }
}

export class StaleSessionScopeError extends Error {
    constructor() {
        super("会话作用域已失效，拒绝旧会话写入");
        this.name = "StaleSessionScopeError";
    }
}

export function createSessionScope(input: { userId: string; generation: number }): SessionScope {
    return validateSessionScope(input);
}

export function validateSessionScope(value: unknown): SessionScope {
    if (!value || typeof value !== "object") {
        throw new SessionScopeValidationError("会话作用域必须是对象");
    }
    const { userId, generation } = value as { userId?: unknown; generation?: unknown };
    if (typeof userId !== "string" || userId.trim().length === 0) {
        throw new SessionScopeValidationError("会话作用域 userId 不能为空");
    }
    if (typeof generation !== "number" || !Number.isSafeInteger(generation) || generation <= 0) {
        throw new SessionScopeValidationError("会话作用域 generation 必须是正整数");
    }
    return Object.freeze({ userId, generation });
}

export function isSameSessionScope(left: SessionScope, right: SessionScope): boolean {
    const validatedLeft = validateSessionScope(left);
    const validatedRight = validateSessionScope(right);
    return validatedLeft.userId === validatedRight.userId && validatedLeft.generation === validatedRight.generation;
}

export function isSessionScopeCurrent(scope: SessionScope, activeScope: SessionScope): boolean {
    return isSameSessionScope(scope, activeScope);
}

export function assertSessionScopeCurrent(scope: SessionScope, activeScope: SessionScope): void {
    if (!isSessionScopeCurrent(scope, activeScope)) {
        throw new StaleSessionScopeError();
    }
}

export function sessionScopeLockName(scope: SessionScope, purpose = DEFAULT_SYNC_LOCK_PURPOSE): string {
    return `${sessionScopePrefix(scope)}:lock:${purpose}`;
}

export function sessionScopeStorageKey(scope: SessionScope, name: string): string {
    return `${sessionScopePrefix(scope)}:storage:${name}`;
}

export function sessionScopeJournalKey(scope: SessionScope, journal = DEFAULT_CANVAS_MUTATION_JOURNAL): string {
    return `${sessionScopePrefix(scope)}:journal:${journal}`;
}

export function sessionScopePairingKey(scope: SessionScope, kind: SessionPairingKeyKind): string {
    return `${sessionScopePrefix(scope)}:pairing:${kind}`;
}

function sessionScopePrefix(scope: SessionScope): string {
    const validatedScope = validateSessionScope(scope);
    return `${SESSION_SCOPE_PREFIX}:${encodeURIComponent(validatedScope.userId)}:generation:${validatedScope.generation}`;
}
