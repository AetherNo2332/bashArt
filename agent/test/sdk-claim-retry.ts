import { setTimeout as delay } from "node:timers/promises";
import { RetryableBridgeError } from "../src/worker-errors.js";

export type ClaimRetryOptions = {
    retryDelayMs?: number;
    onError?: (message: string) => void;
    onRetry?: (error: RetryableBridgeError) => void;
};

// The SDK driver mirrors the production worker's claim resilience: a transient
// retryable bridge error backs off and retries instead of terminating the
// process. Non-retryable errors are reported and retried slowly so an
// ownership/configuration fault stays visible without killing the worker.
export async function claimWithRetry<Run>(
    bridge: { claim(signal: AbortSignal): Promise<Run | null> },
    signal: AbortSignal,
    options: ClaimRetryOptions = {},
): Promise<Run | null> {
    const retryDelayMs = options.retryDelayMs ?? 250;
    for (;;) {
        try {
            return await bridge.claim(signal);
        } catch (error) {
            if (signal.aborted) return null;
            if (error instanceof RetryableBridgeError) {
                options.onRetry?.(error);
                await delay(retryDelayMs, undefined, { signal }).catch(() => undefined);
                continue;
            }
            const message = error instanceof Error ? error.message : String(error);
            options.onError?.(`claim failed: ${message}`);
            await delay(1000, undefined, { signal }).catch(() => undefined);
            if (signal.aborted) return null;
        }
    }
}
