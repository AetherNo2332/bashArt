// Strict validator for the generated agentloop/v1 schema subset.
//
// The schema literal and closed vocabularies are generated from
// contracts/agentloop/v1/loop.schema.json; this module owns only the generic
// validator mechanics and never duplicates DTO fields or enum values.

import { LOOP_SCHEMA, type LoopTypeName } from "./generated.js";

export type LoopValidationResult =
  | { valid: true }
  | { valid: false; code: string; message: string; path: string };

interface SchemaNode {
  $ref?: string;
  oneOf?: SchemaNode[];
  type?: string;
  enum?: readonly unknown[];
  const?: unknown;
  properties?: Record<string, SchemaNode>;
  required?: readonly string[];
  additionalProperties?: boolean | SchemaNode;
  items?: SchemaNode;
  minLength?: number;
  minimum?: number;
  maximum?: number;
}

interface SchemaRoot {
  $defs: Record<string, SchemaNode>;
}

export class LoopContractError extends Error {
  readonly code: string;
  readonly path: string;

  constructor(code: string, message: string, path: string) {
    super(message);
    this.name = "LoopContractError";
    this.code = code;
    this.path = path;
  }
}

interface Failure {
  code: string;
  message: string;
  path: string;
}

const ROOT = LOOP_SCHEMA as unknown as SchemaRoot;

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function fail(code: string, path: string, message: string): Failure {
  return { code, path, message: `${path}: ${message}` };
}

function resolveRef(ref: string): SchemaNode {
  const prefix = "#/$defs/";
  if (!ref.startsWith(prefix)) throw new LoopContractError("internal", `unsupported schema ref ${ref}`, "$");
  const def = ROOT.$defs[ref.slice(prefix.length)];
  if (!def) throw new LoopContractError("internal", `missing schema definition ${ref}`, "$");
  return def;
}

function sameJson(left: unknown, right: unknown): boolean {
  return JSON.stringify(left) === JSON.stringify(right);
}

function validateNode(schema: SchemaNode, value: unknown, path: string): Failure | null {
  if (schema.$ref !== undefined) return validateNode(resolveRef(schema.$ref), value, path);
  if (schema.oneOf !== undefined) {
    let matches = 0;
    let firstFailure: Failure | null = null;
    for (const branch of schema.oneOf) {
      const failure = validateNode(branch, value, path);
      if (failure === null) matches += 1;
      else firstFailure ??= failure;
    }
    if (matches === 1) return null;
    if (matches === 0) {
      return firstFailure && firstFailure.code !== "invalid_value"
        ? firstFailure
        : fail("invalid_value", path, "does not match any allowed shape");
    }
    return fail("invalid_value", path, "matches more than one allowed shape");
  }
  if (Object.prototype.hasOwnProperty.call(schema, "const")) {
    if (!sameJson(value, schema.const)) {
      return fail("invalid_value", path, `must equal ${JSON.stringify(schema.const)}`);
    }
    return null;
  }
  if (schema.enum !== undefined) {
    if (!schema.enum.some((candidate) => sameJson(candidate, value))) {
      return fail("invalid_value", path, "is not a member of the closed enum");
    }
    return null;
  }
  switch (schema.type) {
    case "string":
      if (typeof value !== "string") return fail("invalid_type", path, "must be a string");
      if (schema.minLength !== undefined && value.length < schema.minLength) {
        return fail("invalid_value", path, `must have at least ${schema.minLength} character(s)`);
      }
      return null;
    case "integer":
      if (typeof value !== "number" || !Number.isSafeInteger(value)) {
        return fail("invalid_type", path, "must be a safe integer");
      }
      return checkNumberBounds(schema, value, path);
    case "number":
      if (typeof value !== "number" || !Number.isFinite(value)) {
        return fail("invalid_type", path, "must be a finite number");
      }
      return checkNumberBounds(schema, value, path);
    case "boolean":
      return typeof value === "boolean" ? null : fail("invalid_type", path, "must be a boolean");
    case "array": {
      if (!Array.isArray(value)) return fail("invalid_type", path, "must be an array");
      if (!schema.items) return null;
      for (let index = 0; index < value.length; index++) {
        const failure = validateNode(schema.items, value[index], `${path}[${index}]`);
        if (failure) return failure;
      }
      return null;
    }
    case "object": {
      if (!isRecord(value)) return fail("invalid_type", path, "must be an object");
      const properties = schema.properties ?? {};
      if (schema.required) {
        for (const key of schema.required) {
          if (!(key in value)) return fail("missing_field", `${path}.${key}`, "is required");
        }
      }
      for (const key of Object.keys(value)) {
        if (!(key in properties)) {
          if (schema.additionalProperties === false) {
            return fail("unknown_field", `${path}.${key}`, "is not allowed");
          }
          if (isRecord(schema.additionalProperties)) {
            const failure = validateNode(schema.additionalProperties, value[key], `${path}.${key}`);
            if (failure) return failure;
          }
          continue;
        }
        const failure = validateNode(properties[key]!, value[key], `${path}.${key}`);
        if (failure) return failure;
      }
      return null;
    }
    default:
      throw new LoopContractError("internal", `unsupported schema node at ${path}`, path);
  }
}

function checkNumberBounds(schema: SchemaNode, value: number, path: string): Failure | null {
  if (schema.minimum !== undefined && value < schema.minimum) {
    return fail("invalid_value", path, `must be >= ${schema.minimum}`);
  }
  if (schema.maximum !== undefined && value > schema.maximum) {
    return fail("invalid_value", path, `must be <= ${schema.maximum}`);
  }
  return null;
}

export function validateLoopContract(typeName: LoopTypeName, value: unknown): LoopValidationResult {
  const schema = ROOT.$defs[typeName];
  if (!schema) return { valid: false, code: "invalid_value", message: `unknown contract type ${typeName}`, path: "$" };
  const failure = validateNode(schema, value, "$");
  return failure ? { valid: false, ...failure } : { valid: true };
}

export function assertLoopContract(typeName: LoopTypeName, value: unknown): void {
  const result = validateLoopContract(typeName, value);
  if (!result.valid) throw new LoopContractError(result.code, result.message, result.path);
}
