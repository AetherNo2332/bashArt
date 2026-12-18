import { AgentStoreError } from './errors.js';

/**
 * Fixed-width UTC timestamp used for every stored time. The old Go store wrote
 * `2006-01-02T15:04:05.000000000Z`; using the same 9-fractional-digit shape
 * keeps lexicographic comparisons valid for mixed legacy/new rows.
 */
export function stamp(date: Date): string {
  const iso = new Date(date.getTime()).toISOString();
  return iso.replace(/\.(\d{3})Z$/, '.$1000000Z');
}

export function parseStamp(value: string | Date | null | undefined): Date | null {
  if (value === null || value === undefined) return null;
  if (value instanceof Date) return Number.isNaN(value.getTime()) ? null : value;
  const raw = value.trim();
  if (raw === '') return null;
  const parsed = new Date(raw);
  return Number.isNaN(parsed.getTime()) ? null : parsed;
}

/** Normalize a caller-provided time (`Date` or RFC3339 string) to the stored format. */
export function normalizeStamp(value: string | Date): string {
  const parsed = parseStamp(value);
  if (!parsed) throw new AgentStoreError('invalid', 'invalid timestamp value');
  return stamp(parsed);
}

/** Parse a required stored timestamp; throws `internal` for corrupt rows. */
export function requiredStamp(value: unknown, field: string): string {
  const raw = value === null || value === undefined ? '' : String(value);
  if (parseStamp(raw) === null) {
    throw new AgentStoreError('internal', `corrupt stored timestamp in ${field}`);
  }
  return raw;
}

/** Compare a clock against a stored deadline: true strictly before. */
export function isBefore(now: Date, deadline: string | null | undefined): boolean {
  if (!deadline) return false;
  const at = parseStamp(deadline);
  return at !== null && now.getTime() < at.getTime();
}

export function addMs(now: Date, ms: number): Date {
  return new Date(now.getTime() + ms);
}
