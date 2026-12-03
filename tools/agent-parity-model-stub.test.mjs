
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import test from "node:test";

const root = new URL("..", import.meta.url).pathname.replace(/^\/([A-Za-z]:)/, "$1");
const port = 18080;
const base = `http://127.0.0.1:${port}`;
const stub = spawn(process.execPath, [new URL("./agent-parity-model-stub.mjs", import.meta.url).pathname.replace(/^\/([A-Za-z]:)/, "$1")], {
  env: { ...process.env, PARITY_STUB_PORT: String(port) }, stdio: "ignore",
});
test.after(() => stub.kill());

async function waitReady() {
  for (let attempt = 0; attempt < 100; attempt++) {
    try { const response = await fetch(base + "/stats"); if (response.ok) return; } catch {}
    await new Promise(resolve => setTimeout(resolve, 100));
  }
  throw new Error("stub did not become ready");
}

async function control(setup) {
  const response = await fetch(base + "/control", { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify(setup) });
  assert.equal(response.ok, true);
}

function completion(scenario, receipt) {
  return fetch(base + "/v1/chat/completions", {
    method: "POST", headers: { "content-type": "application/json" },
    body: JSON.stringify({ model: "agent-parity-model", messages: [
      { role: "user", content: `AGENT_PARITY_SCENARIO:${scenario}` },
      { role: "assistant", content: null, tool_calls: [{ id: `parity_${scenario}_0`, type: "function", function: { name: "model_list", arguments: "{}" } }] },
      { role: "tool", tool_call_id: `parity_${scenario}_0`, content: JSON.stringify(receipt) },
    ] }),
  });
}

test("model_list receipt expands selectionId and merges effectiveSpecs", async () => {
  await waitReady();
  const scenario = "dynamic_args_ok";
  await control({ scenario, steps: [
    { tool: "model_list" },
    { tool: "generate_media", args: { mode: "image", selectionId: "$selectionId", "$mergeEffectiveSpecs": true, prompt: "x" } },
  ] });
  const response = await completion(scenario, { snapshotHash: "hash", models: [{ selectionId: "sel-1", quote: { status: "available" }, effectiveSpecs: { size: "1024x1024" } }] });
  assert.equal(response.status, 200);
  const call = (await response.json()).choices[0].message.tool_calls[0];
  const args = JSON.parse(call.function.arguments);
  assert.equal(args.selectionId, "sel-1");
  assert.equal(args.size, "1024x1024");
  assert.equal("$mergeEffectiveSpecs" in args, false);
});

test("missing or unusable model_list candidate fails explicitly", async () => {
  await waitReady();
  for (const [name, models] of [["dynamic_args_empty", []], ["dynamic_args_no_quote", [{ selectionId: "sel-2", effectiveSpecs: {} }]]]) {
    await control({ scenario: name, steps: [{ tool: "model_list" }, { tool: "generate_media", args: { selectionId: "$selectionId" } }] });
    const response = await completion(name, { snapshotHash: "hash", models });
    assert.equal(response.status, 500);
    assert.match((await response.json()).error.message, /no available candidate/);
  }
});

test("streaming emits tool calls, terminal usage and text as SSE", async () => {
  await waitReady();
  const scenario = "streaming_contract";
  await control({ scenario, steps: [{ tool: "finish_run", args: { summary: "streamed" } }] });
  for (const terminal of [false, true]) {
    const messages = [{ role: "user", content: `AGENT_PARITY_SCENARIO:${scenario}` }];
    if (terminal) messages.push(
      { role: "assistant", tool_calls: [{ id: `parity_${scenario}_0`, function: { name: "finish_run", arguments: "{}" } }] },
      { role: "tool", tool_call_id: `parity_${scenario}_0`, content: "{}" },
    );
    const response = await fetch(base + "/v1/chat/completions", {
      method: "POST", headers: { "content-type": "application/json" },
      body: JSON.stringify({ model: "agent-parity-model", stream: true, messages }),
    });
    assert.equal(response.status, 200);
    assert.equal(response.headers.get("content-type"), "text/event-stream");
    const frames = (await response.text()).trim().split("\n\n");
    assert.equal(frames.pop(), "data: [DONE]");
    const chunks = frames.map(frame => JSON.parse(frame.slice(6)));
    assert.equal(chunks[1].choices[0].finish_reason, terminal ? "stop" : "tool_calls");
    assert.equal(chunks[1].usage.total_tokens, 130);
    if (terminal) assert.equal(chunks[0].choices[0].delta.content, "Acceptance scenario completed.");
    else {
      const call = chunks[0].choices[0].delta.tool_calls[0];
      assert.equal(call.index, 0);
      assert.equal(call.function.name, "finish_run");
      assert.deepEqual(JSON.parse(call.function.arguments), { summary: "streamed" });
    }
  }
});
