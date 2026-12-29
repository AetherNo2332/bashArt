import { test } from "node:test";
import assert from "node:assert/strict";
import type { AgentBridge } from "../src/bridge.js";
import type { RunnerBridge } from "../src/worker/runner-contract.js";
import { FrozenVersionMismatchError, activeBranch, assertFrozenVersion } from "../src/worker/history.js";
import { TextDeltaAccumulator, stepIdFor } from "../src/loop/host/model-stream.js";

type BridgeConforms = AgentBridge extends RunnerBridge ? true : false;
const bridgeConforms: BridgeConforms = true;

test("AgentBridge structurally satisfies the frozen runner bridge contract", () => {
  assert.equal(bridgeConforms, true);
});

test("activeBranch follows the persisted leaf chain, not sibling branches", () => {
  const entries = [
    { runId: "r1", entry: { id: "e1", parentId: null } },
    { runId: "r1", entry: { id: "e2", parentId: "e1" } },
    { runId: "r2", entry: { id: "e3", parentId: "e1" } },
    { runId: "r2", entry: { id: "e4", parentId: "e3" } },
  ];
  assert.deepEqual(
    activeBranch(entries, "e2").map((item) => item.entry.id),
    ["e1", "e2"],
  );
  assert.deepEqual(
    activeBranch(entries, "e4").map((item) => item.entry.id),
    ["e1", "e3", "e4"],
  );
  // Absent / unknown leaf falls back to the last persisted entry.
  assert.deepEqual(
    activeBranch(entries).map((item) => item.entry.id),
    ["e1", "e3", "e4"],
  );
  assert.deepEqual(
    activeBranch(entries, "does-not-exist").map((item) => item.entry.id),
    ["e1", "e3", "e4"],
  );
  // Explicit null leaf is the only empty branch.
  assert.deepEqual(activeBranch(entries, null), []);
});

test("activeBranch stops on a parent cycle and ignores entries without an id", () => {
  const cyclic = [
    { runId: "r1", entry: { id: "a", parentId: "b" } },
    { runId: "r1", entry: { id: "b", parentId: "a" } },
    { runId: "r1", entry: { parentId: "b" } },
  ];
  assert.deepEqual(
    activeBranch(cyclic, "a").map((item) => item.entry.id),
    ["b", "a"],
  );
});

test("frozen definition version mismatch stops recovery and never rebinds", () => {
  assert.doesNotThrow(() =>
    assertFrozenVersion({ definitionId: "def_canvas", definitionVersion: 2 }, { definitionId: "def_canvas", definitionVersion: 2 }),
  );
  assert.throws(
    () => assertFrozenVersion({ definitionId: "def_canvas", definitionVersion: 3 }, { definitionId: "def_canvas", definitionVersion: 2 }),
    (err: unknown) => err instanceof FrozenVersionMismatchError && err.code === "definition_mismatch",
  );
  assert.throws(
    () => assertFrozenVersion({ definitionId: "def_other", definitionVersion: 2 }, { definitionId: "def_canvas", definitionVersion: 2 }),
    FrozenVersionMismatchError,
  );
});

test("step ids are stable per (run, index), valid protocol ids and distinct per index", () => {
  const a = stepIdFor("run_01", 0);
  const b = stepIdFor("run_01", 0);
  const c = stepIdFor("run_01", 1);
  const d = stepIdFor("another-run", 0);
  assert.equal(a, b);
  assert.notEqual(a, c);
  assert.notEqual(a, d);
  assert.match(a, /^[A-Za-z0-9][A-Za-z0-9._:-]{0,95}$/);
  assert.ok(stepIdFor("x".repeat(300), 9).length <= 96);
  assert.throws(() => stepIdFor("run_01", -1), RangeError);
});

test("text deltas reassemble in order and only the missing tail is emitted", () => {
  const acc = new TextDeltaAccumulator();
  acc.append("你");
  acc.append("好");
  assert.equal(acc.partial, "你好");
  const completed = acc.complete("你好，世界");
  assert.equal(completed.text, "你好，世界");
  assert.equal(completed.remaining, "，世界");
  assert.equal(acc.complete("你好").remaining, "");
  assert.equal(acc.complete("被上游重写").text, "被上游重写");
  assert.equal(acc.complete("被上游重写").remaining, "");
  acc.reset();
  assert.equal(acc.partial, "");
});

test("empty delta chunks never change the accumulated text", () => {
  const acc = new TextDeltaAccumulator();
  acc.append("");
  acc.append("a");
  acc.append("");
  assert.equal(acc.partial, "a");
  assert.equal(acc.length, 1);
  assert.deepEqual(acc.complete("a"), { text: "a", remaining: "" });
});
