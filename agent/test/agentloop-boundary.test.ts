import assert from "node:assert/strict";
import { readFileSync, readdirSync } from "node:fs";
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

test("agentloop contract types and closed enum tables are not hand-written outside src/loop", () => {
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
  for (const file of walk(srcRoot)) {
    const rel = relative(srcRoot, file).split(sep).join("/");
    if (rel.startsWith("loop/")) continue;
    if (rel.startsWith("loop\\")) continue;
    const text = readFileSync(file, "utf8");
    for (const match of text.matchAll(declaration)) {
      const line = text.slice(0, match.index).split("\n").length;
      violations.push(`${rel}:${line}: hand-written agentloop declaration ${match[1]}`);
    }
  }
  assert.deepEqual(violations, []);
});
