import { describe, expect, test } from "bun:test";
import { createSSEParser } from "@/services/event-bus/sse-parser";

describe("event-bus SSE parser", () => {
    test("跨 chunk 的 CRLF 边界与 event/id 字段", () => {
        const parser = createSSEParser();
        expect(parser.push("id: 1\r")).toEqual([]);
        expect(parser.push("\nevent: delta\r")).toEqual([]);
        expect(parser.push("\ndata: hello\r")).toEqual([]);
        expect(parser.push("\n\r")).toEqual([]);
        expect(parser.push("\n")).toEqual([{ id: "1", event: "delta", data: "hello" }]);
        expect(parser.flush()).toEqual([]);
    });

    test("多行 data 用换行连接，注释行忽略", () => {
        const parser = createSSEParser();
        const messages = parser.push(": keepalive\nevent: note\ndata: line1\ndata: line2\n\n");
        expect(messages).toEqual([{ event: "note", data: "line1\nline2" }]);
    });

    test("retry 字段被识别但不进入消息，默认 event 为 message", () => {
        const parser = createSSEParser();
        expect(parser.push("retry: 1200\ndata: payload\n\n")).toEqual([{ event: "message", data: "payload" }]);
    });

    test("id 仅非空时设置，空 event 回落为 message", () => {
        const parser = createSSEParser();
        expect(parser.push("id:\nevent:\ndata: x\n\n")).toEqual([{ event: "message", data: "x" }]);
    });

    test("纯心跳和空 data 不产生消息", () => {
        const parser = createSSEParser();
        expect(parser.push(": ping\n\n")).toEqual([]);
        expect(parser.push("data: \n\n")).toEqual([]);
        expect(parser.flush()).toEqual([]);
    });

    test("flush 输出完整帧，不输出半帧", () => {
        const parser = createSSEParser();
        expect(parser.push("data: tail\n")).toEqual([]);
        expect(parser.flush()).toEqual([{ event: "message", data: "tail" }]);
        expect(parser.flush()).toEqual([]);

        const partial = createSSEParser();
        expect(partial.push("data: half")).toEqual([]);
        expect(partial.flush()).toEqual([]);
    });

    test("支持 lone CR 行结束符", () => {
        const parser = createSSEParser();
        expect(parser.push("id: 9\rdata: a\r\r")).toEqual([]);
        expect(parser.flush()).toEqual([{ id: "9", event: "message", data: "a" }]);
    });

    test("reset 丢弃缓冲和半帧", () => {
        const parser = createSSEParser();
        parser.push("data: stale\n");
        parser.reset();
        expect(parser.push("data: fresh\n\n")).toEqual([{ event: "message", data: "fresh" }]);
        expect(parser.flush()).toEqual([]);
    });

    test("多个帧按到达顺序输出", () => {
        const parser = createSSEParser();
        expect(parser.push("event: a\ndata: 1\n\nevent: b\ndata: 2\n\n")).toEqual([
            { event: "a", data: "1" },
            { event: "b", data: "2" },
        ]);
    });
});
