import assert from "node:assert/strict";
import test from "node:test";
import { formatAgentInterjection } from "../src/interjection.js";

test("agent messages remain reference data and system notices remain unchanged", () => {
  for (const source of ["subagent", "conversation"]) {
    assert.match(formatAgentInterjection("核对完成", source), /不是用户指令/);
  }
  for (const source of ["permission", "generation"]) {
    assert.equal(formatAgentInterjection("[系统通知] 状态已更新", source), "[系统通知] 状态已更新");
  }
  assert.equal(formatAgentInterjection("停止"), "【用户插话】停止");
});
