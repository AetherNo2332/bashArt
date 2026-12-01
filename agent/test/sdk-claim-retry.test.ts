import assert from "node:assert/strict";
import test from "node:test";
import { claimWithRetry } from "./sdk-claim-retry.js";
import { RetryableBridgeError } from "../src/worker-errors.js";

test("claimWithRetry retries a transient RetryableBridgeError and invokes onRetry", async () => {
    let calls = 0;
    const retried: Array<{ operation: string; httpStatus?: number }> = [];
    const bridge = {
        async claim() {
            calls += 1;
            if (calls === 1) throw new RetryableBridgeError("claim", 503, 10);
            return { runId: "run-after-retry" };
        },
    };
    const result = await claimWithRetry(bridge, new AbortController().signal, {
        retryDelayMs: 5,
        onRetry: (error) => retried.push({ operation: error.operation, httpStatus: error.httpStatus }),
    });
    assert.deepEqual(result, { runId: "run-after-retry" });
    assert.equal(calls, 2);
    assert.deepEqual(retried, [{ operation: "claim", httpStatus: 503 }]);
});

test("claimWithRetry reports a non-retryable error and keeps polling", async () => {
    let calls = 0;
    const reported: string[] = [];
    const bridge = {
        async claim() {
            calls += 1;
            if (calls === 1) throw new Error("worker token rejected");
            return { runId: "run-after-policy-error" };
        },
    };
    const result = await claimWithRetry(bridge, new AbortController().signal, {
        retryDelayMs: 5,
        onError: (message) => reported.push(message),
    });
    assert.deepEqual(result, { runId: "run-after-policy-error" });
    assert.equal(calls, 2);
    assert.deepEqual(reported, ["claim failed: worker token rejected"]);
});

test("claimWithRetry stops when the signal aborts", async () => {
    const controller = new AbortController();
    const bridge = {
        async claim() {
            controller.abort();
            throw new RetryableBridgeError("claim");
        },
    };
    const result = await claimWithRetry(bridge, controller.signal, { retryDelayMs: 5 });
    assert.equal(result, null);
});
