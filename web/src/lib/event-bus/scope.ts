import type { EventScope } from "./contracts";

/**
 * Build an unambiguous key for a scope. A JSON tuple keeps the four fields
 * separated even when a caller embeds separators inside a user or id.
 * `undefined` and `""` are treated as the same empty slot.
 */
export function scopeKey(scope: EventScope): string {
    return JSON.stringify([scope.user, scope.domain, scope.id ?? "", scope.epoch ?? ""]);
}

export function isSameScope(a: EventScope, b: EventScope): boolean {
    return a.user === b.user && a.domain === b.domain && (a.id ?? "") === (b.id ?? "") && (a.epoch ?? "") === (b.epoch ?? "");
}

export type EpochGuard = {
    current(): number;
    rotate(): number;
    isCurrent(token: number): boolean;
    wrap<T extends unknown[]>(fn: (...args: T) => void): (...args: T) => void;
};

/**
 * Session generation guard. Handlers wrapped in an older generation become
 * no-ops after `rotate`, so account/canvas/session switches cannot write back
 * through stale callbacks.
 */
export function createEpochGuard(): EpochGuard {
    let generation = 0;
    const guard: EpochGuard = {
        current() {
            return generation;
        },
        rotate() {
            generation += 1;
            return generation;
        },
        isCurrent(token) {
            return token === generation;
        },
        wrap<T extends unknown[]>(fn: (...args: T) => void): (...args: T) => void {
            const token = generation;
            return (...args: T) => {
                if (token !== generation) return;
                fn(...args);
            };
        },
    };
    return guard;
}
