import { readdirSync, readFileSync } from "node:fs";
import { dirname, extname, join, relative, resolve, sep } from "node:path";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "bun:test";
import { SSE_MEDIA_TYPE, SSE_PROTOCOL } from "@/services/event-bus/frame";
import * as facade from "@/services/event-bus";
import { createSSEParser } from "@/services/event-bus/sse-parser";

describe("event-bus 跨端常量契约", () => {
    it("frame 协议默认值与 golden 快照一致（§5.3，任一侧改默认值必须同步改本测试）", () => {
        expect(SSE_MEDIA_TYPE).toBe("text/event-stream");
        expect(SSE_PROTOCOL.heartbeatIntervalMs).toBe(15_000);
        expect(SSE_PROTOCOL.heartbeatFrame).toBe(": heartbeat\n\n");
        expect(SSE_PROTOCOL.writeTimeoutMs).toBe(10_000);
        expect(SSE_PROTOCOL.watchdogMs).toBe(45_000);
        expect(SSE_PROTOCOL.retryBaseMs).toBe(500);
        expect(SSE_PROTOCOL.retryMaxMs).toBe(30_000);
        expect(SSE_PROTOCOL.retryJitter).toBe(0.2);
        expect(SSE_PROTOCOL.cursorQuery).toBe("after");
        expect(SSE_PROTOCOL.cursorHeader).toBe("Last-Event-ID");
    });

    it("watchdog 至少是心跳间隔的三倍，避免心跳误触发重连", () => {
        expect(SSE_PROTOCOL.watchdogMs).toBeGreaterThanOrEqual(3 * SSE_PROTOCOL.heartbeatIntervalMs);
    });

    it("门面 re-export 全部消费者入口与协议常量", () => {
        expect(typeof facade.createSSETransport).toBe("function");
        expect(typeof facade.createWSTransport).toBe("function");
        expect(typeof facade.createEventBusClient).toBe("function");
        expect(facade.SSE_MEDIA_TYPE).toBe(SSE_MEDIA_TYPE);
        expect(facade.SSE_PROTOCOL).toBe(SSE_PROTOCOL);
    });

    it("心跳帧只作注释识别，不投递为业务事件", () => {
        expect(createSSEParser().push(SSE_PROTOCOL.heartbeatFrame)).toEqual([]);
    });
});

const srcRoot = resolve(dirname(fileURLToPath(import.meta.url)), "../src");
const sourceExtensions = new Set([".ts", ".tsx", ".js", ".jsx"]);

function collectSourceFiles(dir: string): string[] {
    return readdirSync(dir, { withFileTypes: true }).flatMap((entry) => {
        const fullPath = join(dir, entry.name);
        if (entry.isDirectory()) return collectSourceFiles(fullPath);
        return entry.isFile() && sourceExtensions.has(extname(fullPath)) ? [fullPath] : [];
    });
}

describe("event-bus 源码边界契约", () => {
    it("生产源码不裸建连，也不越层 import event-bus 内部模块", () => {
        const directConnection = /\bnew\s+(?:WebSocket|EventSource)\s*\(/;
        const internalImport = /(?:from\s*|import\s*\()\s*["'][^"']*services\/event-bus\/[^"']*["']/;
        const violations: string[] = [];

        for (const file of collectSourceFiles(srcRoot)) {
            const rel = relative(srcRoot, file).split(sep).join("/");
            if (rel.startsWith("services/event-bus/")) continue;

            readFileSync(file, "utf8")
                .split(/\r?\n/)
                .forEach((line, index) => {
                    if (directConnection.test(line)) violations.push(`${rel}:${index + 1} 裸建连`);
                    if (internalImport.test(line)) violations.push(`${rel}:${index + 1} 越层 import`);
                });
        }

        expect(violations).toEqual([]);
    });
});
