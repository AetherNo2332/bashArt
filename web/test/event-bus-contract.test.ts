import { readdirSync, readFileSync } from "node:fs";
import { dirname, extname, join, relative, resolve, sep } from "node:path";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "bun:test";
import {
    EVENT_BUS_BACKOFF_BASE_MS,
    EVENT_BUS_BACKOFF_MAX_MS,
    EVENT_BUS_CONNECT_TIMEOUT_MS,
    EVENT_BUS_HEARTBEAT_FRAME,
    EVENT_BUS_JITTER,
    EVENT_BUS_RETRY_AFTER_CAP_MS,
    EVENT_BUS_SSE_HEARTBEAT_TIMEOUT_MS,
    EVENT_BUS_WS_HEARTBEAT_TIMEOUT_MS,
} from "@/services/event-bus/constants";
import * as facade from "@/services/event-bus";
import { createSSEParser } from "@/services/event-bus/sse-parser";

describe("event-bus 跨端常量契约", () => {
    it("默认值与 golden 快照一致（§5.3，任一侧改默认值必须同步改本测试）", () => {
        expect(EVENT_BUS_SSE_HEARTBEAT_TIMEOUT_MS).toBe(45_000);
        expect(EVENT_BUS_WS_HEARTBEAT_TIMEOUT_MS).toBe(45_000);
        expect(EVENT_BUS_CONNECT_TIMEOUT_MS).toBe(45_000);
        expect(EVENT_BUS_BACKOFF_BASE_MS).toBe(500);
        expect(EVENT_BUS_BACKOFF_MAX_MS).toBe(30_000);
        expect(EVENT_BUS_JITTER).toBe(0.2);
        expect(EVENT_BUS_RETRY_AFTER_CAP_MS).toBe(300_000);
        expect(EVENT_BUS_HEARTBEAT_FRAME).toBe(": heartbeat");
    });

    it("建连超时与 watchdog 同源", () => {
        expect(EVENT_BUS_CONNECT_TIMEOUT_MS).toBe(EVENT_BUS_SSE_HEARTBEAT_TIMEOUT_MS);
        expect(EVENT_BUS_CONNECT_TIMEOUT_MS).toBe(EVENT_BUS_WS_HEARTBEAT_TIMEOUT_MS);
    });

    it("门面 re-export 全部消费者入口", () => {
        expect(typeof facade.createSSETransport).toBe("function");
        expect(typeof facade.createWSTransport).toBe("function");
        expect(typeof facade.createEventBusClient).toBe("function");
    });

    it("门面 re-export 全部契约常量", () => {
        expect(facade.EVENT_BUS_SSE_HEARTBEAT_TIMEOUT_MS).toBe(EVENT_BUS_SSE_HEARTBEAT_TIMEOUT_MS);
        expect(facade.EVENT_BUS_WS_HEARTBEAT_TIMEOUT_MS).toBe(EVENT_BUS_WS_HEARTBEAT_TIMEOUT_MS);
        expect(facade.EVENT_BUS_CONNECT_TIMEOUT_MS).toBe(EVENT_BUS_CONNECT_TIMEOUT_MS);
        expect(facade.EVENT_BUS_BACKOFF_BASE_MS).toBe(EVENT_BUS_BACKOFF_BASE_MS);
        expect(facade.EVENT_BUS_BACKOFF_MAX_MS).toBe(EVENT_BUS_BACKOFF_MAX_MS);
        expect(facade.EVENT_BUS_JITTER).toBe(EVENT_BUS_JITTER);
        expect(facade.EVENT_BUS_RETRY_AFTER_CAP_MS).toBe(EVENT_BUS_RETRY_AFTER_CAP_MS);
        expect(facade.EVENT_BUS_HEARTBEAT_FRAME).toBe(EVENT_BUS_HEARTBEAT_FRAME);
    });

    it("心跳帧只作注释识别，不投递为业务事件", () => {
        expect(createSSEParser().push(`${EVENT_BUS_HEARTBEAT_FRAME}\n\n`)).toEqual([]);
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
