// Lease wrapper: renews the fenced lease while the run is active, aborts local
// work the moment the lease is lost or the server requests cancellation, and
// releases every timer/listener on stop.

import { BridgeError } from "../bridge.js";
import type { Lease, RenewResult } from "../frames.js";

export interface RenewingBridge {
  renew(lease: Lease, signal?: AbortSignal): Promise<RenewResult>;
}

export interface LeaseTimers {
  setTimeout(fn: () => void, ms: number): unknown;
  clearTimeout(handle: unknown): void;
  now(): number;
}

const defaultTimers: LeaseTimers = {
  setTimeout: (fn, ms) => setTimeout(fn, ms),
  clearTimeout: (handle) => clearTimeout(handle as ReturnType<typeof setTimeout>),
  now: () => Date.now(),
};

export interface LeaseKeeperOptions {
  bridge: RenewingBridge;
  lease: Lease;
  ttlMs: number;
  renewEveryMs?: number;
  timers?: LeaseTimers;
}

export class LeaseKeeper {
  readonly controller = new AbortController();
  readonly lease: Lease;
  private readonly bridge: RenewingBridge;
  private readonly timers: LeaseTimers;
  private readonly renewEveryMs: number;
  private expiresAt: number;
  private handle: unknown;
  private started = false;
  private stopped = false;
  private inFlight = false;

  constructor(options: LeaseKeeperOptions) {
    if (!Number.isFinite(options.ttlMs) || options.ttlMs <= 0) throw new Error("lease ttl must be positive");
    this.bridge = options.bridge;
    this.lease = options.lease;
    this.timers = options.timers ?? defaultTimers;
    this.renewEveryMs = options.renewEveryMs ?? Math.max(10, Math.floor(options.ttlMs / 3));
    if (this.renewEveryMs <= 0) throw new Error("renewEveryMs must be positive");
    this.expiresAt = this.timers.now() + options.ttlMs;
  }

  get signal(): AbortSignal {
    return this.controller.signal;
  }

  get active(): boolean {
    return !this.stopped && !this.controller.signal.aborted;
  }

  start(): void {
    if (this.started || this.stopped) return;
    this.started = true;
    this.schedule(this.renewEveryMs);
  }

  stop(): void {
    if (this.stopped) return;
    this.stopped = true;
    this.clear();
    if (!this.controller.signal.aborted) {
      this.controller.abort(new BridgeError("canceled", "lease released", false));
    }
  }

  private clear(): void {
    if (this.handle !== undefined) {
      this.timers.clearTimeout(this.handle);
      this.handle = undefined;
    }
  }

  private schedule(ms: number): void {
    if (this.stopped || this.controller.signal.aborted) return;
    this.clear();
    this.handle = this.timers.setTimeout(() => {
      this.handle = undefined;
      void this.renewOnce();
    }, Math.max(1, ms));
  }

  private abortWith(error: BridgeError): void {
    this.clear();
    if (!this.controller.signal.aborted) this.controller.abort(error);
  }

  private async renewOnce(): Promise<void> {
    if (this.stopped || this.controller.signal.aborted || this.inFlight) return;
    if (this.timers.now() >= this.expiresAt) {
      this.abortWith(new BridgeError("lease_lost", "lease expired before renewal", false));
      return;
    }
    this.inFlight = true;
    try {
      const result = await this.bridge.renew(this.lease, this.controller.signal);
      if (this.stopped || this.controller.signal.aborted) return;
      const expiry = Date.parse(result.lease_expires_at);
      if (!Number.isFinite(expiry)) {
        this.abortWith(new BridgeError("lease_lost", "renewal returned an invalid expiry", false));
        return;
      }
      this.expiresAt = expiry;
      if (result.cancel_requested) {
        this.abortWith(new BridgeError("canceled", "run canceled by the server", false));
        return;
      }
      this.schedule(this.renewEveryMs);
    } catch (error) {
      if (this.stopped || this.controller.signal.aborted) return;
      const classified =
        error instanceof BridgeError
          ? error
          : new BridgeError("lease_lost", "lease renewal failed", false);
      if (!classified.retryable) {
        this.abortWith(classified);
        return;
      }
      if (this.timers.now() >= this.expiresAt) {
        this.abortWith(new BridgeError("lease_lost", "lease expired after failed renewal", false));
        return;
      }
      const delay = Math.min(
        this.renewEveryMs,
        Math.max(1, classified.retryAfterMs ?? Math.min(this.renewEveryMs, 250)),
      );
      this.schedule(delay);
    } finally {
      this.inFlight = false;
    }
  }
}
