// Fair, short-lived admission slots and event wakeups. A model/tool completion
// promise never enters this queue. Ported behaviour from the old worker: one
// queue per group, round-robin across groups, abortable waiters that clean up
// their listeners.

type Step = {
  run: () => Promise<unknown>;
  resolve: (value: unknown) => void;
  reject: (error: unknown) => void;
  signal?: AbortSignal;
  dequeue: () => void;
};

/** Fair, bounded admission scheduler. No state leaves the Worker on disposal. */
export class EventScheduler {
  private queues = new Map<string, Step[]>();
  private projects: string[] = [];
  active = 0;
  peak = 0;

  constructor(public concurrency = 4) {
    if (!Number.isSafeInteger(concurrency) || concurrency < 1 || concurrency > 64) {
      throw new Error("invalid scheduler concurrency");
    }
  }

  setConcurrency(value: number): void {
    if (!Number.isSafeInteger(value) || value < 1 || value > 64) throw new Error("invalid scheduler concurrency");
    this.concurrency = value;
    this.pump();
  }

  get queued(): number {
    let n = 0;
    for (const queue of this.queues.values()) n += queue.length;
    return n;
  }

  step<T>(project: string, run: () => Promise<T>, signal?: AbortSignal): Promise<T> {
    return new Promise<T>((resolve, reject) => {
      if (signal?.aborted) {
        reject(signal.reason);
        return;
      }
      let queue = this.queues.get(project);
      if (!queue) {
        queue = [];
        this.queues.set(project, queue);
        this.projects.push(project);
      }
      const item: Step = {
        run,
        resolve: resolve as (value: unknown) => void,
        reject,
        signal,
        dequeue: () => signal?.removeEventListener("abort", cancel),
      };
      const cancel = () => {
        const pending = this.queues.get(project);
        const index = pending?.indexOf(item) ?? -1;
        if (index < 0) return;
        pending?.splice(index, 1);
        if (pending && pending.length === 0) {
          this.queues.delete(project);
          this.projects = this.projects.filter((value) => value !== project);
        }
        item.dequeue();
        reject(signal?.reason);
      };
      queue.push(item);
      signal?.addEventListener("abort", cancel, { once: true });
      if (signal?.aborted) cancel();
      this.pump();
    });
  }

  private pump(): void {
    while (this.active < this.concurrency && this.projects.length > 0) {
      const project = this.projects.shift() as string;
      const queue = this.queues.get(project);
      if (!queue || queue.length === 0) {
        this.queues.delete(project);
        continue;
      }
      const item = queue.shift() as Step;
      item.dequeue();
      if (queue.length > 0) this.projects.push(project);
      else this.queues.delete(project);
      if (item.signal?.aborted) {
        item.reject(item.signal.reason);
        continue;
      }
      this.active += 1;
      this.peak = Math.max(this.peak, this.active);
      void Promise.resolve()
        .then(item.run)
        .then(item.resolve, item.reject)
        .finally(() => {
          this.active -= 1;
          this.pump();
        });
    }
  }
}

/** Notifications are hints; durable state is always read after waking. */
export class RunEvents {
  private listeners = new Map<string, Set<() => void>>();

  wake(key: string): void {
    for (const listener of [...(this.listeners.get(key) ?? [])]) listener();
  }

  wakeAll(): void {
    for (const key of [...this.listeners.keys()]) this.wake(key);
  }

  subscribe(key: string, listener: () => void): () => void {
    let set = this.listeners.get(key);
    if (!set) {
      set = new Set();
      this.listeners.set(key, set);
    }
    set.add(listener);
    return () => {
      const current = this.listeners.get(key);
      if (!current) return;
      current.delete(listener);
      if (current.size === 0) this.listeners.delete(key);
    };
  }

  /**
   * Wait for a wake, an abort or a timeout. Resolves on all three so callers
   * just re-check state; it never rejects. Listeners and timers are always
   * removed before returning.
   */
  wait(key: string, milliseconds: number, signal?: AbortSignal): Promise<void> {
    if (signal?.aborted || milliseconds <= 0) return Promise.resolve();
    return new Promise<void>((resolve) => {
      let done = false;
      const finish = () => {
        if (done) return;
        done = true;
        clearTimeout(timer);
        unsubscribe();
        signal?.removeEventListener("abort", finish);
        resolve();
      };
      const unsubscribe = this.subscribe(key, finish);
      const timer = setTimeout(finish, milliseconds);
      signal?.addEventListener("abort", finish, { once: true });
      if (signal?.aborted) finish();
    });
  }

  /** Number of live listeners across all keys (used by disposal tests). */
  get size(): number {
    let n = 0;
    for (const set of this.listeners.values()) n += set.size;
    return n;
  }
}
