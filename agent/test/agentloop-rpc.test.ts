import { test } from "node:test";
import assert from "node:assert/strict";
import { PassThrough } from "node:stream";
import type { RpcFrame } from "../src/loop/contract/generated.js";
import {
  NdjsonDecoder,
  RpcChannel,
  RpcProtocolError,
  RpcRemoteError,
  decodeRpcFrameLine,
  encodeRpcFrame,
  lineWriterFromWrite,
} from "../src/loop/rpc/index.js";

const capabilities = {
  tool_ordering: "sequential",
  durable_session: "none",
  resume_from_transcript: true,
  compaction: "external",
  parallel_tool_calls: false,
} as const;
const hello: RpcFrame = { type: "hello", rpc_id: "h1", protocol: "agentloop/v1" };
const helloOk: RpcFrame = {
  type: "hello_ok",
  rpc_id: "h1",
  protocol: "agentloop/v1",
  provider_id: "pi",
  capabilities,
};
const modelTurn: RpcFrame = {
  type: "model_turn",
  rpc_id: "m1",
  input: {
    messages: [{ role: "user", parts: [{ type: "text", text: "你好" }] }],
    tools: [],
  },
};
const tick = () => new Promise<void>((resolve) => setImmediate(resolve));

test("NDJSON codec handles sticky and half packets with byte-split UTF-8 and strict line endings", () => {
  const text = encodeRpcFrame(hello) + encodeRpcFrame(modelTurn);
  const bytes = Buffer.from(text, "utf8");
  const decoder = new NdjsonDecoder({ maxLineBytes: 4096 });
  const frames: RpcFrame[] = [];
  for (let offset = 0; offset < bytes.length; offset += 3) {
    frames.push(...decoder.push(bytes.subarray(offset, offset + 3)));
  }
  decoder.finish();
  assert.deepEqual(frames, [hello, modelTurn]);
  assert.deepEqual(decodeRpcFrameLine(JSON.stringify(hello)), hello);
  const crlf = new NdjsonDecoder();
  assert.deepEqual(crlf.push(`${JSON.stringify(hello)}\r\n`), [hello]);
});

test("NDJSON codec rejects oversized, incomplete, empty and malformed frames", () => {
  assert.throws(() => {
    const decoder = new NdjsonDecoder({ maxLineBytes: 16 });
    decoder.push("x".repeat(17));
  }, RpcProtocolError);
  assert.throws(() => {
    const decoder = new NdjsonDecoder({ maxLineBytes: 16 });
    decoder.push(`${"x".repeat(17)}\n`);
  }, RpcProtocolError);
  assert.throws(() => {
    const decoder = new NdjsonDecoder();
    decoder.push('{"type":"hello"');
    decoder.finish();
  }, /incomplete frame/);
  assert.throws(() => new NdjsonDecoder().push("\n"), /empty NDJSON/);
  assert.throws(() => decodeRpcFrameLine("{bad json"), /not valid JSON/);
  assert.throws(() => decodeRpcFrameLine("[]"), /JSON object/);
  assert.throws(() => decodeRpcFrameLine(JSON.stringify({ type: "hello", protocol: "agentloop/v1" })), /rpc_id/);
  assert.throws(
    () => decodeRpcFrameLine(JSON.stringify({ ...hello, extra: "no" })),
    /unknown_field|invalid RPC frame/,
  );
  assert.throws(() => encodeRpcFrame({ ...hello, protocol: "wrong" } as never), RpcProtocolError);
});

function harness(
  onRequest: (frame: any, channel: RpcChannel) => void | Promise<void> = () => {},
  incomingTypes: readonly RpcFrame["type"][] = [
    "hello_ok",
    "run_outcome",
    "rpc_result",
    "rpc_error",
    "model_turn",
    "execute_tool",
    "compact",
  ],
) {
  const input = new PassThrough();
  const written: RpcFrame[] = [];
  let fatal: RpcProtocolError | undefined;
  const channel = new RpcChannel({
    input,
    writeLine: async (line) => {
      written.push(decodeRpcFrameLine(line.trimEnd()));
    },
    incomingTypes,
    onRequest,
    onFatal: (error) => {
      fatal = error;
    },
    idPrefix: "host",
  });
  return { input, written, channel, fatal: () => fatal };
}

test("RPC channel matches concurrent responses by rpc_id 1:1 and rejects mismatched/duplicate/unknown ids", async () => {
  const h = harness();
  try {
    const pendingHello = h.channel.requestHello();
    await tick();
    const helloFrame = h.written[0];
    assert.equal(helloFrame?.type, "hello");
    h.input.write(encodeRpcFrame({ ...helloOk, rpc_id: helloFrame?.rpc_id ?? "" } as RpcFrame));
    const helloResponse = await pendingHello;
    assert.equal(helloResponse.provider_id, "pi");

    const first = h.channel.requestModelTurn({
      messages: [{ role: "user", parts: [{ type: "text", text: "hi" }] }],
      tools: [],
    });
    const second = h.channel.requestExecuteTool({ call_id: "c1", name: "tool.a", args: {} });
    await tick();
    const frames = h.written.filter((frame) => frame.type === "model_turn" || frame.type === "execute_tool");
    const modelRequest = frames.find((frame) => frame.type === "model_turn");
    const toolRequest = frames.find((frame) => frame.type === "execute_tool");
    assert.ok(modelRequest && toolRequest);
    assert.notEqual(modelRequest.rpc_id, toolRequest.rpc_id);
    h.input.write(encodeRpcFrame({
      type: "rpc_result",
      rpc_id: toolRequest.rpc_id,
      result: { kind: "execute_tool", value: { content: [{ type: "text", text: "tool result" }], is_error: false } },
    }));
    h.input.write(encodeRpcFrame({
      type: "rpc_result",
      rpc_id: modelRequest.rpc_id,
      result: {
        kind: "model_turn",
        value: {
          text: "ok",
          parts: [{ type: "text", text: "ok" }],
          tool_calls: [],
          stop_reason: "stop",
          usage: { input_tokens: 1, output_tokens: 1 },
        },
      },
    }));
    assert.equal((await second).is_error, false);
    assert.equal((await first).text, "ok");
    assert.equal(h.fatal(), undefined);

    const failing = h.channel.requestExecuteTool({ call_id: "c2", name: "tool.a", args: {} });
    await tick();
    const failingFrame = h.written.at(-1);
    assert.equal(failingFrame?.type, "execute_tool");
    h.input.write(encodeRpcFrame({
      type: "rpc_error",
      rpc_id: failingFrame?.rpc_id ?? "",
      error: { code: "invalid_value", message: "denied by test", retryable: false },
    }));
    await assert.rejects(failing, (error: unknown) => error instanceof RpcRemoteError && error.code === "invalid_value");
    assert.equal(h.fatal(), undefined);
  } finally {
    h.channel.dispose();
  }
});

test("RPC channel rejects wrong result kind, unknown or duplicate rpc_id responses", async () => {
  const wrong = harness();
  try {
    const pending = wrong.channel.requestModelTurn({ messages: [], tools: [] });
    await tick();
    const request = wrong.written[0];
    assert.equal(request?.type, "model_turn");
    wrong.input.write(encodeRpcFrame({
      type: "rpc_result",
      rpc_id: request?.rpc_id ?? "",
      result: { kind: "execute_tool", value: { content: [], is_error: false } },
    }));
    await assert.rejects(pending, /wrong result kind|does not match/);
    await tick();
    assert.equal(wrong.fatal()?.code, "invalid_frame");
  } finally {
    wrong.channel.dispose();
  }

  const duplicate = harness();
  try {
    const pending = duplicate.channel.requestModelTurn({ messages: [], tools: [] });
    await tick();
    const id = duplicate.written[0]?.rpc_id ?? "";
    const result = {
      type: "rpc_result" as const,
      rpc_id: id,
      result: {
        kind: "model_turn" as const,
        value: {
          text: "ok",
          parts: [{ type: "text" as const, text: "ok" }],
          tool_calls: [],
          stop_reason: "stop" as const,
          usage: { input_tokens: 1, output_tokens: 1 },
        },
      },
    };
    duplicate.input.write(encodeRpcFrame(result));
    await pending;
    duplicate.input.write(encodeRpcFrame(result));
    await tick();
    assert.equal(duplicate.fatal()?.code, "invalid_frame");
  } finally {
    duplicate.channel.dispose();
  }
});

test("RPC channel rejects duplicate incoming ids and direction violations", async () => {
  const h = harness((frame) => {
    // Handler deliberately does not respond yet: duplicate id must still fail.
    void frame;
  }, ["model_turn", "execute_tool"]);
  try {
    const frame: RpcFrame = {
      type: "model_turn",
      rpc_id: "dup",
      input: { messages: [], tools: [] },
    };
    h.input.write(encodeRpcFrame(frame));
    h.input.write(encodeRpcFrame(frame));
    await tick();
    assert.equal(h.fatal()?.code, "invalid_frame");
  } finally {
    h.channel.dispose();
  }

  const wrongDirection = harness(() => {}, ["model_turn"]);
  try {
    wrongDirection.input.write(encodeRpcFrame(hello));
    await tick();
    assert.equal(wrongDirection.fatal()?.code, "invalid_frame");
  } finally {
    wrongDirection.channel.dispose();
  }
});

test("RPC broken pipe and input close reject pending requests without claiming success", async () => {
  await assert.rejects(
    lineWriterFromWrite((_line, callback) => callback(new Error("EPIPE")))("x\n"),
    (error: unknown) => error instanceof RpcProtocolError && error.code === "unavailable",
  );

  const input = new PassThrough();
  const channel = new RpcChannel({
    input,
    writeLine: async () => {
      throw new RpcProtocolError("unavailable", "write EPIPE");
    },
    incomingTypes: ["hello_ok"],
    onRequest: () => {},
    idPrefix: "host",
  });
  const pending = channel.requestHello(1000);
  await assert.rejects(pending, (error: unknown) => error instanceof RpcProtocolError && /EPIPE|closed/.test(error.message));
  assert.equal(channel.error?.code, "unavailable");
  channel.dispose();

  const closed = harness();
  try {
    const p = closed.channel.requestRunStart(
      {
        run_id: "run_01",
        work_dir: "/tmp/run",
        transcript: [],
        input: "hi",
        continue: false,
        tools: [],
        max_steps: 1,
        max_output_tokens: 1,
        context_window: 1,
        model: { id: "m" },
      },
      true,
    );
    await tick();
    closed.input.destroy();
    await assert.rejects(p, (error: unknown) => error instanceof RpcProtocolError && error.code === "unavailable");
  } finally {
    closed.channel.dispose();
  }
});
