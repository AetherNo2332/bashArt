import { test } from "node:test";
import assert from "node:assert/strict";
import { shouldTitleSession, splitSessionTitle } from "../src/agentcore/index.js";
import { makeSnapshot } from "./scheduler-helpers.js";

test("only a new Home conversation asks for a title", () => {
  const snapshot = makeSnapshot("r","s","u","hi");
  assert.equal(shouldTitleSession(snapshot), false);
  snapshot.scope = { type: "home", id: "self" };
  assert.equal(shouldTitleSession(snapshot), true);
  snapshot.recovery!.entries.push({ id: "1", parent_id: null, run_id: "previous", role: "user", content: [] });
  assert.equal(shouldTitleSession(snapshot), false);
});

test("missing, invalid and quoted title metadata never become a title", () => {
  for (const text of ["正常回答", "example: <session_title>quote</session_title>"]) {
    assert.deepEqual(splitSessionTitle(text), { text });
  }
  for (const value of ["", "a\nb", "x".repeat(49), "abc\u202e", "<b>"]) {
    assert.deepEqual(splitSessionTitle("<session_title>" + value + "</session_title>\n内容"), { text: "内容" });
  }
});
