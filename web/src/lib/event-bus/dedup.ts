/**
 * Bounded FIFO dedup window. This is explicitly a window, not permanent
 * deduplication: once a key is evicted it can be accepted again. An empty id
 * is never remembered and always passes through.
 */
export class DedupWindow {
    private readonly capacity: number;
    private readonly seen = new Set<string>();

    constructor(capacity = 1024) {
        this.capacity = typeof capacity === "number" && Number.isFinite(capacity) && capacity >= 1 ? Math.floor(capacity) : 1024;
    }

    accept(eventId: string): boolean {
        if (!eventId) return true;
        if (this.seen.has(eventId)) return false;
        this.seen.add(eventId);
        while (this.seen.size > this.capacity) {
            const oldest = this.seen.values().next().value;
            if (oldest === undefined) break;
            this.seen.delete(oldest);
        }
        return true;
    }

    get size(): number {
        return this.seen.size;
    }

    clear(): void {
        this.seen.clear();
    }
}
