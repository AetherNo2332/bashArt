// T16 recovery contracts. Pure helpers only: the production Pi session
// rebuild is deferred until the Task lease/billing dependency (A) is real.

export interface RecoveryBranchEntry {
  runId: string;
  entry: Record<string, unknown>;
}

/**
 * Recovery follows the persisted active leaf's parent chain. Retried runs can
 * leave older trees as siblings; they stay persisted but never decide whether
 * this run already has entries or may replay a failure.
 *
 * Semantics match Pi: an explicit null leaf yields an empty branch; an absent,
 * empty or unknown leaf falls back to the last persisted entry.
 */
export function activeBranch(
  entries: readonly RecoveryBranchEntry[],
  leafId?: string | null,
): RecoveryBranchEntry[] {
  if (leafId === null) return [];
  const byId = new Map<string, RecoveryBranchEntry>();
  for (const item of entries) {
    const id = String(item.entry.id ?? "");
    if (id) byId.set(id, item);
  }
  const last = entries.at(-1);
  let current: RecoveryBranchEntry | undefined =
    (leafId ? byId.get(leafId) : undefined) ?? last;
  const branch: RecoveryBranchEntry[] = [];
  const seen = new Set<string>();
  while (current) {
    const id = String(current.entry.id ?? "");
    if (!id || seen.has(id)) break;
    branch.push(current);
    seen.add(id);
    const parentId = String(current.entry.parentId ?? "");
    current = parentId ? byId.get(parentId) : undefined;
  }
  branch.reverse();
  return branch;
}

export class FrozenVersionMismatchError extends Error {
  readonly code = "definition_mismatch";
  constructor(message: string) {
    super(message);
    this.name = "FrozenVersionMismatchError";
  }
}

export interface FrozenVersion {
  definitionId: string;
  definitionVersion: number;
}

/**
 * A restored run must match the definition version it was frozen with. A
 * mismatch stops execution; it never silently switches to the current catalog.
 */
export function assertFrozenVersion(actual: FrozenVersion, expected: FrozenVersion): void {
  if (actual.definitionId !== expected.definitionId || actual.definitionVersion !== expected.definitionVersion) {
    throw new FrozenVersionMismatchError(
      `frozen definition mismatch: want ${expected.definitionId}@v${expected.definitionVersion}, have ${actual.definitionId}@v${actual.definitionVersion}`,
    );
  }
}
