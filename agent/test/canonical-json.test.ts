import { test } from "node:test";
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { readFileSync } from "node:fs";
import { argsDigest, canonicalJson, goJsonString, sha256Hex } from "../src/canonical-json.js";
import { sendFingerprint, sendFingerprintBody } from "../src/management/fingerprint.js";

interface ArgsDigestVector {
  name: string;
  args: Record<string, unknown>;
  canonical: string;
  sha256: string;
}

function sharedVectors(): ArgsDigestVector[] {
  const doc = JSON.parse(
    readFileSync(new URL("../../../contracts/agentworker/v1/cases.json", import.meta.url), "utf8"),
  ) as { args_digest_vectors: ArgsDigestVector[] };
  return doc.args_digest_vectors;
}

test("canonical JSON matches every shared Go/TS args digest vector", () => {
  const vectors = sharedVectors();
  assert.ok(vectors.length >= 2);
  const names = vectors.map((vector) => vector.name);
  assert.ok(names.includes("html_and_line_separator_escaping"));
  assert.ok(names.includes("lone_surrogate_replaced_with_ufffd"));
  for (const vector of vectors) {
    assert.equal(canonicalJson(vector.args), vector.canonical, `${vector.name}: canonical JSON`);
    assert.equal(argsDigest(vector.args), vector.sha256, `${vector.name}: sha256`);
  }
});

test("canonical JSON sorts keys recursively and preserves array order", () => {
  const args = { b: 1, a: { d: [2, { z: 1, y: 2 }], c: "x" } };
  const canonical = '{"a":{"c":"x","d":[2,{"y":2,"z":1}]},"b":1}';
  assert.equal(canonicalJson(args), canonical);
  assert.equal(canonicalJson({ a: 1, b: 1 }), canonicalJson({ b: 1, a: 1 }));
  assert.equal(argsDigest(args), createHash("sha256").update(canonical).digest("hex"));
  assert.equal(sha256Hex("abc"), "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad");
});

test("Go string escaping covers HTML, line separators and lone surrogates", () => {
  assert.equal(goJsonString("<>&"), '"\\u003c\\u003e\\u0026"');
  assert.equal(goJsonString("x\u2028y\u2029z"), '"x\\u2028y\\u2029z"');
  assert.equal(goJsonString("\b\f\n\r\t"), '"\\b\\f\\n\\r\\t"');
  assert.equal(goJsonString("\u0000\u001f"), '"\\u0000\\u001f"');
  assert.equal(goJsonString('"'), '"\\""');
  assert.equal(goJsonString("\\"), '"\\\\"');
  assert.equal(goJsonString("A\ud800B\udfffC"), '"A\ufffdB\ufffdC"');
  // A well-formed surrogate pair stays an emoji, not two replacement chars.
  assert.equal(goJsonString("\ud83d\ude00"), '"\ud83d\ude00"');
  assert.equal(canonicalJson({ b: "\ud800", a: "<&>" }), '{"a":"\\u003c\\u0026\\u003e","b":"\ufffd"}');
});

test("send fingerprint reuses the shared Go encoder for lone surrogates and stays sha256-consistent", () => {
  const input = {
    scope: { type: "agent", id: "s1" },
    sessionId: "sess-1",
    text: "before\ud800after",
    selections: [{ id: "r1", kind: "asset", ref: "a\udfff" }],
    modelId: "agent-text",
    skillIds: ["skill\ud800"],
    budgetMicrocredits: 1234,
    queueMode: "queue",
  };
  const body = sendFingerprintBody(input);
  assert.ok(body.includes('"text":"before\ufffdafter"'));
  assert.ok(body.includes('"ref":"a\ufffd"'));
  assert.ok(body.includes('"skill_ids":["skill\ufffd"]'));
  assert.equal(body.includes("\\ud800"), false);
  assert.equal(body.includes("\\udfff"), false);
  assert.equal(sendFingerprint(input), sha256Hex(body));
  assert.equal(sendFingerprint(input), createHash("sha256").update(body, "utf8").digest("hex"));
});
