/**
 * Framework-free wire parsing for the private management API.
 *
 * The legacy Go handler decodes with `encoding/json`:
 *  - a syntactically invalid first JSON value (or a non-object where a struct
 *    is expected) is `invalid_json` (HTTP 400);
 *  - unknown object keys are ignored; missing or `null` scalar fields take the
 *    Go zero value; a wrong concrete type is a decode error;
 *  - trailing bytes after the first JSON value are ignored;
 *  - bodies are bounded (1 MiB for send/edit, 64 KiB elsewhere).
 *
 * These helpers keep those semantics so public clients see the same status
 * and error string as before.
 */
import type { IncomingMessage } from 'node:http';

export const MAX_LARGE_BODY_BYTES = 1 << 20;
export const MAX_SMALL_BODY_BYTES = 1 << 16;

/** Thrown for a JSON decode/type mismatch (`invalid_json`). */
export class WireDecodeError extends Error {
  constructor(message: string) {
    super(message);
    this.name = 'WireDecodeError';
  }
}

export interface JsonScope {
  type: string;
  id: string;
}

export interface JsonSelection {
  id: string;
  kind: string;
  ref: string;
}

function isWhitespace(code: number): boolean {
  return code === 0x20 || code === 0x09 || code === 0x0a || code === 0x0d;
}

/**
 * Decode the first JSON value in `text` (leading whitespace allowed, trailing
 * bytes ignored), mirroring `json.NewDecoder(...).Decode(&dst)` for one value.
 */
export function parseFirstJsonValue(text: string): { ok: true; value: unknown } | { ok: false } {
  const len = text.length;
  let i = 0;
  while (i < len && isWhitespace(text.charCodeAt(i))) i += 1;
  if (i >= len) return { ok: false };
  const start = i;
  const first = text[i];
  if (first === '{' || first === '[') {
    let depth = 0;
    let inString = false;
    let escaped = false;
    for (let j = i; j < len; j += 1) {
      const ch = text[j]!;
      if (inString) {
        if (escaped) escaped = false;
        else if (ch === '\\') escaped = true;
        else if (ch === '"') inString = false;
        continue;
      }
      if (ch === '"') inString = true;
      else if (ch === '{' || ch === '[') depth += 1;
      else if (ch === '}' || ch === ']') {
        depth -= 1;
        if (depth === 0) {
          try {
            return { ok: true, value: JSON.parse(text.slice(start, j + 1)) };
          } catch {
            return { ok: false };
          }
        }
        if (depth < 0) return { ok: false };
      }
    }
    return { ok: false };
  }
  if (first === '"') {
    let escaped = false;
    for (let j = i + 1; j < len; j += 1) {
      const ch = text[j]!;
      if (escaped) escaped = false;
      else if (ch === '\\') escaped = true;
      else if (ch === '"') {
        try {
          return { ok: true, value: JSON.parse(text.slice(start, j + 1)) };
        } catch {
          return { ok: false };
        }
      }
    }
    return { ok: false };
  }
  let j = i;
  while (j < len) {
    const ch = text[j]!;
    if (isWhitespace(text.charCodeAt(j)) || ch === ',' || ch === ']' || ch === '}') break;
    j += 1;
  }
  const token = text.slice(start, j);
  if (token === '') return { ok: false };
  try {
    return { ok: true, value: JSON.parse(token) };
  } catch {
    return { ok: false };
  }
}

/**
 * Decode a JSON object request body. `null` decodes to the zero struct in Go;
 * arrays/scalars are decode errors. Throws `WireDecodeError`.
 */
export function parseFirstJsonObject(text: string): Record<string, unknown> {
  const parsed = parseFirstJsonValue(text);
  if (!parsed.ok) throw new WireDecodeError('request body is not valid JSON');
  const value = parsed.value;
  if (value === null) return {};
  if (typeof value !== 'object' || Array.isArray(value)) {
    throw new WireDecodeError('request body must be a JSON object');
  }
  return value as Record<string, unknown>;
}

export type BodyReadResult = { ok: true; text: string } | { ok: false; tooLarge: boolean };

/**
 * Read a request body, refusing to buffer more than `limitBytes`. Oversized
 * bodies resolve `{ok:false, tooLarge:true}` and the remainder is drained.
 */
export function readRequestBody(req: IncomingMessage, limitBytes: number): Promise<BodyReadResult> {
  return new Promise((resolve) => {
    if (req.readableEnded) {
      resolve({ ok: true, text: '' });
      return;
    }
    const chunks: Buffer[] = [];
    let size = 0;
    let settled = false;
    const cleanup = (): void => {
      req.removeListener('data', onData);
      req.removeListener('end', onEnd);
      req.removeListener('error', onError);
      req.removeListener('aborted', onAborted);
    };
    const finish = (result: BodyReadResult): void => {
      if (settled) return;
      settled = true;
      cleanup();
      resolve(result);
    };
    const onData = (chunk: Buffer | string): void => {
      const buffer = typeof chunk === 'string' ? Buffer.from(chunk, 'utf8') : chunk;
      size += buffer.length;
      if (size > limitBytes) {
        req.removeListener('data', onData);
        finish({ ok: false, tooLarge: true });
        // Discard the remainder instead of buffering it for an unread body.
        req.resume();
        return;
      }
      chunks.push(buffer);
    };
    const onEnd = (): void => finish({ ok: true, text: Buffer.concat(chunks).toString('utf8') });
    const onError = (): void => finish({ ok: false, tooLarge: false });
    const onAborted = (): void => finish({ ok: false, tooLarge: false });
    req.on('data', onData);
    req.on('end', onEnd);
    req.on('error', onError);
    req.on('aborted', onAborted);
  });
}

export function readStringField(obj: Record<string, unknown>, key: string): string {
  const value = obj[key];
  if (value === undefined || value === null) return '';
  if (typeof value !== 'string') throw new WireDecodeError(`${key} must be a string`);
  return value;
}

/** Go `*int64`: absent/null -> undefined; integer literal -> number; else decode error. */
export function readOptionalInt64Field(obj: Record<string, unknown>, key: string): number | undefined {
  const value = obj[key];
  if (value === undefined || value === null) return undefined;
  if (typeof value !== 'number' || !Number.isSafeInteger(value)) {
    throw new WireDecodeError(`${key} must be an integer`);
  }
  return value;
}

/** Go `*bool`: absent/null -> undefined; boolean -> value; else decode error. */
export function readOptionalBoolField(obj: Record<string, unknown>, key: string): boolean | undefined {
  const value = obj[key];
  if (value === undefined || value === null) return undefined;
  if (typeof value !== 'boolean') throw new WireDecodeError(`${key} must be a boolean`);
  return value;
}

/** Go `[]string`: absent/null -> []; each element null -> ''; else decode error. */
export function readStringArrayField(obj: Record<string, unknown>, key: string): string[] {
  const value = obj[key];
  if (value === undefined || value === null) return [];
  if (!Array.isArray(value)) throw new WireDecodeError(`${key} must be an array`);
  return value.map((item) => {
    if (item === null) return '';
    if (typeof item !== 'string') throw new WireDecodeError(`${key} must contain strings`);
    return item;
  });
}

/** Go `dto.ScopeRef` field: absent/null -> zero struct; object -> strings; else decode error. */
export function readScopeField(obj: Record<string, unknown>, key: string): JsonScope {
  const value = obj[key];
  if (value === undefined || value === null) return { type: '', id: '' };
  if (typeof value !== 'object' || Array.isArray(value)) throw new WireDecodeError(`${key} must be an object`);
  const scope = value as Record<string, unknown>;
  return { type: readStringField(scope, 'type'), id: readStringField(scope, 'id') };
}

/** Go `[]dto.Selection`: absent/null -> []; null element -> zero struct; else decode error. */
export function readSelectionsField(obj: Record<string, unknown>, key: string): JsonSelection[] {
  const value = obj[key];
  if (value === undefined || value === null) return [];
  if (!Array.isArray(value)) throw new WireDecodeError(`${key} must be an array`);
  return value.map((item) => {
    if (item === null) return { id: '', kind: '', ref: '' };
    if (typeof item !== 'object' || Array.isArray(item)) {
      throw new WireDecodeError(`${key} must contain objects`);
    }
    const selection = item as Record<string, unknown>;
    return {
      id: readStringField(selection, 'id'),
      kind: readStringField(selection, 'kind'),
      ref: readStringField(selection, 'ref'),
    };
  });
}

/** Decode an integer query/header cursor exactly like `strconv.ParseInt(raw, 10, 64)`. */
export function parseNonNegativeInt64(raw: string): number | null {
  if (!/^[+-]?\d+$/.test(raw)) return null;
  const value = Number(raw);
  if (!Number.isSafeInteger(value) || value < 0) return null;
  return value;
}
