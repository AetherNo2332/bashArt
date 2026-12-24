import assert from "node:assert/strict";
import { mkdtempSync, mkdirSync, readFileSync, readdirSync, rmSync, writeFileSync } from "node:fs";
import { dirname, join, relative, sep } from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";
import {
  LOOP_ENUM_CONSTANTS,
  LOOP_SCHEMA,
  LOOP_TYPES,
} from "../src/loop/contract/generated.js";

const srcRoot = join(dirname(fileURLToPath(import.meta.url)), "..", "..", "src");

function walk(dir: string, out: string[] = []): string[] {
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    const full = join(dir, entry.name);
    if (entry.isDirectory()) walk(full, out);
    else if (entry.isFile() && entry.name.endsWith(".ts")) out.push(full);
  }
  return out;
}

function enumConstName(typeName: string): string {
  return `${typeName
    .replace(/([a-z0-9])([A-Z])/g, "$1_$2")
    .replace(/([A-Z]+)([A-Z][a-z])/g, "$1_$2")
    .toUpperCase()}S`;
}

function scanHandwrittenContract(rootDir: string): string[] {
  const defs = (LOOP_SCHEMA as unknown as { $defs: Record<string, unknown> }).$defs;
  const enumTypes = Object.keys(LOOP_ENUM_CONSTANTS);
  assert.deepEqual(
    enumTypes.slice().sort(),
    Object.keys(defs)
      .filter((name) => {
        const def = defs[name] as { enum?: unknown };
        return Array.isArray(def.enum);
      })
      .sort(),
  );
  // These four names predate agentloop/v1 as host/protocol projections owned by
  // frames.ts / protocol.ts. They are not a hand-written copy of agentloop DTOs.
  const sharedProtocolNames = new Set(["ErrorCode", "ToolCall", "ToolResult", "Usage"]);
  const forbiddenTypes = LOOP_TYPES.filter((name) => !sharedProtocolNames.has(name));
  const names = [...forbiddenTypes, ...enumTypes.map(enumConstName)].sort();
  const declaration = new RegExp(
    `(?:^|\\n)(?:export\\s+)?(?:declare\\s+)?(?:interface|type|enum|const|class)\\s+(${names.join("|")})\\b`,
    "g",
  );
  const violations: string[] = [];
  for (const file of walk(rootDir)) {
    const rel = relative(rootDir, file).split(sep).join("/");
    if (rel === "loop/contract/generated.ts") continue;
    const text = readFileSync(file, "utf8");
    for (const match of text.matchAll(declaration)) {
      const line = text.slice(0, match.index).split("\n").length;
      violations.push(`${rel}:${line}: hand-written agentloop declaration ${match[1]}`);
    }
  }
  return violations;
}

test("agentloop contract types and closed enum tables are not hand-written outside the generated artifact", () => {
  assert.deepEqual(scanHandwrittenContract(srcRoot), []);
});

test("agentloop boundary guard catches hand-written DTO and enum fixtures inside src/loop", () => {
  const fixture = mkdtempSync(join(dirname(fileURLToPath(import.meta.url)), "loop-boundary-fixture-"));
  try {
    mkdirSync(join(fixture, "loop", "host"), { recursive: true });
    mkdirSync(join(fixture, "loop", "pi"), { recursive: true });
    writeFileSync(
      join(fixture, "loop", "host", "handwritten-dto.ts"),
      "export interface LoopOutcome { status: string }\n",
      "utf8",
    );
    writeFileSync(
      join(fixture, "loop", "pi", "handwritten-enum.ts"),
      "export const REASONING_LEVELS = ['low', 'high'] as const;\n",
      "utf8",
    );
    const violations = scanHandwrittenContract(fixture);
    assert.ok(violations.some((item) => item.includes("loop/host/handwritten-dto.ts") && item.includes("LoopOutcome")));
    assert.ok(violations.some((item) => item.includes("loop/pi/handwritten-enum.ts") && item.includes("REASONING_LEVELS")));
  } finally {
    rmSync(fixture, { recursive: true, force: true });
  }
});

test("Pi imports and Pi SDK type names stay inside loop/pi", () => {
  const guardedDirs = ["worker", "loop/host", "scheduler", "agentcore"];
  const piTypeNames = [
    "AssistantMessage",
    "SessionEntry",
    "SessionMessageEntry",
    "CompactionEntry",
    "FileEntry",
    "ToolResultMessage",
    "ThinkingLevel",
    "AgentSession",
    "ModelRuntime",
    "SessionManager",
    "SettingsManager",
    "DefaultResourceLoader",
    "ToolDefinition",
    "StreamFn",
  ];
  const piImport = /from\s+["']@earendil-works\//;
  const piType = new RegExp(`\\b(${piTypeNames.join("|")})\\b`);
  const violations: string[] = [];
  for (const dir of guardedDirs) {
    for (const file of walk(join(srcRoot, ...dir.split("/")))) {
      const rel = relative(srcRoot, file).split(sep).join("/");
      const text = readFileSync(file, "utf8");
      for (const [label, pattern] of [
        ["Pi import", piImport],
        ["Pi SDK type", piType],
      ] as const) {
        for (const match of text.matchAll(new RegExp(pattern.source, "g"))) {
          const line = text.slice(0, match.index).split("\n").length;
          violations.push(`${rel}:${line}: ${label} ${match[0]}`);
        }
      }
    }
  }
  // typebox is allowed only in the Pi tool-definition adapter.
  for (const file of walk(srcRoot)) {
    const rel = relative(srcRoot, file).split(sep).join("/");
    if (rel === "loop/pi/pi-tools.ts") continue;
    const text = readFileSync(file, "utf8");
    if (/from\s+["']typebox["']/.test(text)) violations.push(`${rel}: typebox import outside loop/pi/pi-tools.ts`);
  }
  assert.deepEqual(violations, []);
});

test("agentloop ports do not expose steering or permission policy", () => {
  const ports = readFileSync(join(srcRoot, "loop", "contract", "ports.ts"), "utf8");
  assert.equal(/\b(steer|steering|permission_mode|approval)\b/.test(ports), false);
});

test("agentloop host/provider boundary has no hidden symbol hook or host context escape", () => {
  const forbidden = ["LOOP_HOST_INTERNAL", "runModelContext", "bashart.agentloop.host.internal"];
  const violations: string[] = [];
  for (const file of walk(srcRoot)) {
    const rel = relative(srcRoot, file).split(sep).join("/");
    const text = readFileSync(file, "utf8");
    for (const token of forbidden) {
      if (text.includes(token)) violations.push(`${rel}: ${token}`);
    }
  }
  assert.deepEqual(violations, []);
});

test("Pi LoopProvider production class reaches host authority only through LoopHost ports", () => {
  const source = readFileSync(join(srcRoot, "loop", "pi", "pi-provider.ts"), "utf8");
  const start = source.indexOf("export class PiLoopProvider");
  const end = source.indexOf("export function createPiLoopProvider");
  assert.ok(start >= 0 && end > start);
  const providerClass = source.slice(start, end);
  assert.equal(/\bLOOP_HOST_INTERNAL\b|\brunModelContext\b/.test(providerClass), false);
  assert.equal(/\.(bridge|lease|snapshot)\b|\b(bridge|lease|snapshot)\s*:\s*/.test(providerClass), false);
});
